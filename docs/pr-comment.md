# About the applygate comment on your pull request

The comment you came from was written by the applygate GitHub Action. It read the Terraform or OpenTofu plan of this pull request and judged what applying it would do. It uses fixed rules: no model is involved, and the same plan always gets the same verdict. The comment is updated each time the plan is judged again.

## What the verdict means

| Verdict | Meaning | The job |
|---|---|---|
| **allow** | Nothing in the plan needs a review under the rules for this tier. | passes |
| **ask** | A person should review the plan before it is applied. | passes, unless the workflow sets `fail-on: ask` |
| **block** | Under the rules for this tier, the plan should not be applied as it is. | fails, unless the workflow sets `fail-on: never` |
| **error** | The plan could not be judged: the plan was missing or unreadable, or the config could not be read. The comment says nothing about what the plan does. | fails |

The tier comes from the repository's `.applygate.yaml`, which matches the plan's directory, workspace or backend to an environment, or from the workflow's `tier` input:

- **protected** blocks any destroy or replace, and any critical finding;
- **standard** asks about most of them;
- **disposable** allows them.

Where no config applies, or the workflow does not set `trust-config: true`, the plan is judged as protected. The comment says so when that is why. The full tables are in [policy.md](policy.md#verdict-table).

## What to do about a block or an ask

The comment lists the reasons, with the destroyed or replaced databases and other stateful resources first.

- **The change was not meant to destroy anything.** That is the case the check exists for. A common cause is an attribute that Terraform can only change by replacing the resource, such as turning on encryption for a database. Change the plan: use a change that can be made in place, add `lifecycle { prevent_destroy = true }`, or move the resource in state instead of recreating it. The comment updates on the next push.
- **The change is meant.** A person who understands it applies it, by the path your team uses for reviewed changes. applygate does not approve plans, and its comment is not an approval. A block is the rule for a protected tier, not a statement that the plan is wrong.
- **The tier is wrong.** If a directory is judged protected and should not be, fix the environments in `.applygate.yaml` ([config.md](config.md)), or set `tier` in the workflow.
- **The verdict looks wrong for this plan.** Open an issue with the plan's `terraform show -json` output, with secrets and account IDs removed. If a plan that should be stopped is allowed, report it privately instead ([SECURITY.md](../SECURITY.md)).

## Is it safe to have this comment on the pull request?

The text in the comment that comes from the plan is resource addresses and attribute names. It is shown only as code, on one line, with control characters removed, so a crafted resource name cannot add links, mentions or markup. The comment is written with the workflow's own token, and only the comment that token wrote is updated. [ci.md](ci.md#a-comment-on-the-pull-request) has the details.

## Adding the check to another repository

The Action is set up in [ci.md](ci.md#github-actions). It also runs on GitLab CI, Atlantis and any other CI that can run a binary.

The same rules can judge a coding agent's commands before they run. In Claude Code, Codex, Gemini CLI and other agents, a hook checks commands such as `terraform destroy` or `kubectl delete`, and `terraform apply` of a saved plan, before the agent can run them. See the [README](../README.md).
