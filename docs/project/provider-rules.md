# Design: provider rules as data

Status: proposed 2026-12-29. Steps 1 and 2 of the [order of work](#order-of-work) are done: the AWS rules are in a data file. The rest is not built.

## The problem

applygate has to judge the command-line tools of every cloud a team uses. Listing dangerous commands one by one does not scale: AWS alone has about 19,500 labelled operations, `az` about 5,700 commands and `gcloud` about 7,700. Each provider's rules are also Go code today, so a new provider means new code.

**The proposal:** know each provider's verbs, not its commands. Keep the verbs and a short list of exceptions in one data file per provider, read by one shared engine. Use the provider's own published lists to check the rules, not as the rules.

## What the measurements say

Most of this already works by verb. The classifier at `044bb84`, before step 1, was run over every command or operation each provider publishes:

| | Commands checked | Provider's label | Agreement |
|---|---|---|---|
| AWS | 19,545 operations | read or write, on all of them | 98.6% |
| Google Cloud | 7,667 `gcloud` commands | read-only or not, on 2,870 | 92.0% |
| Azure | 5,739 `az` commands | none per command | not measurable this way |

Most disagreements only cost a prompt: applygate asks about 193 AWS operations and 156 `gcloud` commands that their provider calls reads. The other direction is the one that matters:

- **AWS:** 73 operations are treated as reads and labelled as changes. Many are harmless, such as `validate-*`. Some start something (`elasticache test-failover`) or hand out a credential.
- **Google Cloud:** 75 commands, but 61 of them are `describe`, `list`, `get` or `wait` commands that look mislabelled. Labels need a person's review.
- **Azure:** 25 commands that change something were treated as reads, because the first known word decided and some group names are read words: `az search service create`, `az policy definition version create`. In a protected directory strict shapes still asked about some of them. `az policy definition version create` was allowed.
- **Credentials, on all three:** a read verb hides what is printed. `aws redshift get-cluster-credentials`, `az storage account keys list`, `az cosmosdb keys list` and `gcloud services api-keys get-key-string` were allowed in a protected directory.

## Design

### 1. How a command is judged

In this order; the first match decides:

1. **An exception** for this command.
2. **A read verb with a credential noun** (`password`, `credentials`, `connection-string`): `credential-access`, which asks in every tier. Each provider has its own nouns: `az storage account keys list` prints keys, `aws kms list-keys` only their IDs.
3. **A delete verb** anywhere in the command path: `cloud-destructive`.
4. **A read verb:** `read-only`.
5. **Anything else,** known or not: `cloud-write`, which asks in a protected tier.

The last rule is what makes short lists safe: a verb nobody listed costs a prompt, not a hole.

### 2. Where the verb is

This is the real difference between the providers, so the data file names one of three styles:

| Style | Provider | Rule |
|---|---|---|
| `operation` | AWS | The start of the operation name: `delete-` in `aws rds delete-db-instance`. |
| `path` | Google Cloud | Resource names follow the verb, so the strictest verb in the path wins. |
| `last` | Azure | Arguments are flags, so the last word is the verb. |

A trial of the last two rules on the full command lists corrected all 25 Azure commands above and removed 17 needless prompts (`az lock list`, `az tag list`). No `gcloud` verdict changed.

### 3. The data file

One file per provider, `internal/classify/rules/<provider>.json`, embedded in the binary as the plan rules are. [`aws.json`](../../internal/classify/rules/aws.json) is the first; `provider.go` reads it. Shortened:

```json
{
  "flags": {"value": ["--region", "--output"], "bool": ["--debug", "--no-cli-pager"]},
  "removes_safeguard": ["--skip-final-snapshot", "--no-deletion-protection"],
  "exceptions": [
    {"commands": ["cloudtrail stop-logging"], "class": "security-weakening", "why": "stops the audit log"},
    {"commands": ["iam get-account-password-policy"], "class": "read-only", "why": "prints the rules a password must meet, not a password"},
    {"commands": ["s3 sync"], "flag": "--delete", "shortest": "--del", "class": "cloud-destructive", "why": "--delete removes objects"},
    {"commands": ["ec2 authorize-security-group-ingress"], "check": "open-port", "class": "security-weakening"}
  ],
  "credentials": ["get-*password*", "get-*-token"],
  "harmless_services": ["configure", "sts"],
  "delete": ["*delete*", "terminate*", "purge*"],
  "read": ["describe*", "list*", "get*", "head*"],
  "tools": [{"program": "sam", "delete": "delete", "why": "deletes stacks and the resources in them", "profile": ["--profile"]}]
}
```

- **Verbs** are patterns of an operation's name, where `*` stands for any text.
- **`exceptions`** are for commands whose verb hides what they do, or whose message should say more than the verb can. They are tried in order. `flag` (with the shortest abbreviation the CLI accepts) and `text` limit one to calls that carry them. An entry needs a `why` and a test.
- **`check`** names a Go function, for the few cases that need the arguments read: open ports, admin policies, `az rest --method`, the direction of `aws s3 cp`. It also gives the message.
- **`removes_safeguard`** are flags that turn a protection off. They decide before anything else.
- **`harmless_services`** change nothing in the account, whatever the verb.
- **`tools`** are the provider's smaller programs, which share its target and tiers.

A file with an unknown key, class or check, or an entry with no `why`, fails the tests and stops the program at start.

Still in Go for AWS: which option names the account, and Terraform state objects in S3. How a target is found moves to the file with step 3, when a second provider shows what the two share, and so does the `verb` style of section 2.

Shell parsing, wrappers, tiers and verdicts stay in Go and do not change. These files are part of the release: a repository cannot edit them.

### 4. Per provider

| | AWS | Google Cloud | Azure |
|---|---|---|---|
| Programs | `aws` | `gcloud`, `gsutil` | `az` |
| Target | profile | project, configuration | subscription |
| Smaller tools | `sam`, `cdk`, `eksctl` | `bq`, `firebase` | `azd`; the `Az` PowerShell module later |
| First exceptions | CloudTrail stop, admin grants, open ports (done) | owner and editor grants, open firewall rules, deletion protection off | Owner grants, open network rules, resource locks removed |
| Terraform plan rules | done | stateful types done; exposure missing | none |
| Published list | [Service Authorization Reference](https://docs.aws.amazon.com/service-authorization/latest/reference/service-reference.html): a label per action | `read_only` hints inside the Google Cloud SDK, on 37% of commands | [permissions reference](https://learn.microsoft.com/en-us/azure/role-based-access-control/resource-provider-operations): 18,088 actions ending in `read`, `write`, `delete` or `action`, by API name, not by `az` command |

### 5. Checking against the published lists

A scheduled job, separate from the test suite, runs the classifier over each provider's list. It fails when a command is treated as a read and either the provider labels it as a change or its name holds a credential noun. A reviewed file lists the accepted disagreements, each with a reason, so only new ones fail.

For Azure the job checks the list of `az` commands for read verdicts whose path also holds a write verb, since there is no label to compare with.

The lists are not shipped. They would add thousands of entries that go stale between releases, and they do not say how bad a change is: AWS labels stopping CloudTrail and creating a bucket the same way.

### 6. Plans

Commands say what a tool was asked to do; a Terraform plan says what will happen. Deletes and replaces look the same in every provider's plan, so only the resource types that hold data, protection settings and exposure rules are specific to a provider. They already live in `internal/plangate/rules/`. Azure needs its first file and Google Cloud needs exposure rules.

## Order of work

Each step is a pull request of its own.

1. **Fix the wrong verdicts (done):** the Azure verb rule and credential reads on all three. This changes verdicts.
2. **Move AWS to the data file, with no verdict change (done).** The old and new code gave the same verdict on all 19,545 operations, on 2.5 million generated commands (made-up operations, options, abbreviations, `sam`, `cdk` and `eksctl` calls) and on every scenario. Seven messages changed their wording.
3. **Move Google Cloud and Azure** the same way.
4. **Add the scheduled check.**
5. **Add the missing exceptions, smaller tools and plan rules,** Google Cloud first, then Azure.

The design has worked if step 5 needs no new Go code for verbs or tools, only for a new `check`.

## Limits

- A verb can mislead, and only an exception fixes that. The scheduled check finds these only where the provider publishes a label.
- What a command does through a file or a template (`cdk deploy`, `file://policy.json`) is still not seen.
- The Azure rule assumes arguments are flags. Commands that take a bare value (`az config set`) will ask.
- These rules are a check before the call. Credentials that cannot change production remain the stronger control ([boundary.md](../boundary.md)).

## Open question

**Should a team be able to add a tool of its own in the same format?** Proposed: not in the first version. If it is added, a repository's file should only be able to make verdicts stricter.
