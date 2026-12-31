# applygate

**Let coding agents work on your infrastructure and databases. Keep destructive production changes with a person.**

[![Release](https://img.shields.io/github/v/release/Flurit/applygate)](https://github.com/Flurit/applygate/releases)
[![CI](https://github.com/Flurit/applygate/actions/workflows/ci.yml/badge.svg)](https://github.com/Flurit/applygate/actions/workflows/ci.yml)
[![License](https://img.shields.io/github/license/Flurit/applygate)](LICENSE)

applygate checks each command before a coding agent runs it and judges it by where it lands. Once you have mapped your environments, the same `terraform destroy` goes through in a disposable one, asks in staging and is blocked in production. Fixed rules decide, with no model involved by default, and nothing leaves your machine unless you turn on a feature that [says so](#privacy).

- **Who it is for:** teams whose engineers run Claude Code, Codex or another coding agent in a shell that can reach production, and who do not want to choose between approving every command and hoping. If your agents never hold credentials that can change production, [you do not need the hook](docs/where-it-fits.md).
- **See your exposure first:** `applygate scan` reads the sessions Claude Code and Codex already recorded on your machine. It reports which cloud credentials an agent there can read, which infrastructure commands the agents issued, and what applygate would decide on each. It needs no hook and no config, runs nothing, and sends nothing ([a sample report](docs/sample-scan.md)).
- **Same command, different answer:** the hook answers **allow**, **ask** or **block**, with a reason the agent can act on. The answer depends on what the command does and on the directory, workspace, backend, cloud account, cluster or database it reaches. So `prisma migrate reset` is blocked when `DATABASE_URL` points at production, even from a directory you marked disposable. Anything applygate cannot place counts as production, so expect more blocks until you map your environments.
- **What it covers:** Terraform, OpenTofu and Terragrunt, and the aws, gcloud, az, kubectl and helm CLIs. Database clients (psql, mysql, sqlite3, mongosh, redis-cli and others) and ORM and migration tools (Prisma, Drizzle, Rails, Django, Alembic and others) are covered as a preview you can turn off ([config](docs/config.md)).
- **In your pipeline too:** a check on the saved Terraform plan runs in CI as a GitHub Action, with or without agents, and can comment on the pull request when a plan would destroy or replace a database. [See it on a demo pull request](https://github.com/Flurit/applygate-demo/pull/1), or [set it up](#beyond-agents).
- **What it is not:** a sandbox. It catches mistakes and most injected instructions, but an agent that is set on getting around it and holds credentials that can write can still do damage. The boundary that holds is the agent's credentials, and applygate [checks those and shows the steps to narrow them](docs/boundary.md). [What it does not protect against](#what-it-does-not-protect-against).

applygate is pre-1.0, for macOS and Linux.

<p align="center">
  <img src="docs/assets/demo.svg" alt="applygate blocking terraform destroy in prod, also when it is hidden in base64, while allowing a commit message that mentions it" width="820">
</p>

## Works with Codex

Codex is one of the two agents applygate is tested inside, alongside Claude Code. The hook has been tested live on Codex 0.159.2, 0.165.0 and 0.166.0, on Linux and macOS.

- **`applygate scan`** reads the sessions Codex has recorded on your machine. You don't need to install anything first.
- **`applygate init`** installs the Codex hook (in `~/.codex/hooks.json`, or the repository's `.codex/hooks.json` with `--scope project`). Run `/hooks` in Codex once to trust it, and `applygate doctor` tells you whether Codex will run it.
- **What it checks in Codex:** shell commands, file edits made with `apply_patch`, and calls to known infrastructure MCP servers, which it judges like the equivalent command.
- **What differs from Claude Code:** Codex cannot show an ask prompt, so every ask is enforced as a block. If the hook cannot start, Codex runs the call, so keep Codex's own sandbox and approval settings on.

The details, with versions and evidence, are in [docs/hosts.md](docs/hosts.md).

## Start with a scan

```bash
brew install Flurit/tap/applygate     # other ways to install: docs/install.md
applygate scan                        # the last 30 days of recorded sessions; installs nothing
applygate scan --boundary             # also asks your cloud, read-only, what the credentials here can do
```

The report has two parts ([docs/scan.md](docs/scan.md), [a sample](docs/sample-scan.md)):

- **What your agents can reach.** The credential files an agent that runs as you can read, and an assurance level from L0 (nothing but a hook would stand in the way) to L3. With `--boundary` it also says whether any of those credentials can change production without a person.
- **What they did.** How many commands that change infrastructure the agents issued, such as an apply, a destroy, a state change or a cloud write, and what applygate would decide on each call today.

**If the scan finds something:** agents issue infrastructure commands and the credentials can change production.

- Close the credentials first: plan-only credentials for the agent, applies by a person or a pipeline ([credentials](docs/credentials.md)). That holds whatever a hook decides.
- Install the hook to catch the mistakes that remain ([below](#install-the-hook)).
- Put the plan check in the pipeline ([Beyond agents](#beyond-agents)).

**If the scan finds nothing:**

- No audited credential can change production: you do not need the hook to protect it. The plan check in CI may still be useful ([where it fits](docs/where-it-fits.md)).
- No infrastructure command in the sessions read: a hook would have had nothing to stop so far. Run the scan again when agents start working in infrastructure repositories.

To tell someone else what a scan found without showing them your work, `applygate scan --share` prints counts only.

## Install the hook

```bash
cd your-infra-repo
applygate init                        # .applygate.yaml for this repository, hooks for Claude Code, Codex and Gemini CLI, a user config if you have none
applygate check "terraform -chdir=envs/prod destroy"
```

- **Using Codex?** Open it and run `/hooks` once to trust the new hook. Until you do, Codex skips it without saying so. `applygate doctor` tells you whether it will run.
- **Two config files.** `.applygate.yaml` lists the repository's environments; commit it so your team shares it. It can only add protection, and after every edit a person runs `applygate trust`, so an agent cannot quietly relabel production. Your own settings, such as observe or enforce, live in `~/.config/applygate/config.yaml`.
- **It starts in observe mode.** It logs what it would block and blocks nothing. That includes an agent editing or removing applygate itself, so try it where that is acceptable.
- **Then turn it on.** After a few days, `applygate report` shows what it would have stopped and `applygate suggest` proposes environments and tiers. Set `mode: enforce` in your user config and run `applygate doctor`.

**Claude Code only? Install it as a plugin** instead of the hook `init` writes:

```bash
claude plugin marketplace add Flurit/applygate
claude plugin install applygate@applygate --scope project
```

The plugin uses the `applygate` on your PATH, or downloads the release it pins and checks it against a committed sha256. Unlike `init`, it enforces from the first session unless your user config says `mode: observe`. [plugin/claude-code](plugin/claude-code) has the details.

**An agent skill** comes with the plugin, in [plugin/claude-code/skills/applygate](plugin/claude-code/skills/applygate), can be installed in Codex as a plugin that carries only the skill (`codex plugin marketplace add Flurit/applygate`), and can be copied into another agent's skills directory. It tells the agent what to do when applygate blocks or asks (report to you, and never try the same change another way) and how to help you set a repository up. It is advice to the agent; the hook is what stops a command.

## What it decides

Every command is judged by the environment it targets. You map directories, workspaces, backends, AWS profiles, Kubernetes contexts, GCP projects, Azure subscriptions and databases to a tier in `.applygate.yaml` ([config](docs/config.md)): **protected** for production, **standard** or **disposable**. Anything applygate cannot place counts as protected.

| Command | Protected | Standard | Disposable |
|---|---|---|---|
| Read-only: `plan`, `show`, `validate`, `state list` | allow | allow | allow |
| Apply a saved plan: `terraform apply tfplan` | plan check | plan check | allow |
| Apply without a saved plan: `apply -auto-approve` | block | ask | allow |
| Destroy: `destroy`, `apply -destroy`, `-replace`, a plan that deletes or replaces | block | ask | allow |
| A plan that only replaces resources that hold no data, such as a launch template or a task definition | block | allow | allow |
| State changes: `state rm/mv/push`, `force-unlock`, `taint` | block | ask | ask |
| Cloud deletes: `aws … delete-*`, `s3 rb`, `kubectl delete`, `helm uninstall`, `cdk destroy`, `sam delete` | block | ask | ask |
| AWS changes that weaken security: granting an admin policy, opening SSH or a database port to the internet, stopping CloudTrail | block | allow | allow |
| Database destroys: `DROP TABLE`, `TRUNCATE`, `DELETE` with no `WHERE`, `prisma migrate reset`, `rails db:drop`, `FLUSHALL` | block | ask | allow |
| Database changes: migrations, `prisma db push`, other writes | ask | allow | allow |
| SQL applygate cannot read: an interactive prompt, `$(…)` in a query, `\gexec` | ask | ask | allow |
| Turning applygate off: skip-permission flags, editing hooks or applygate's files | block | block | block |
| Git commands that rewrite files in a repository holding agent hook files (such as `.claude/settings.json`): `checkout BRANCH`, `pull`, `merge` | ask | ask | ask |
| Commands it cannot resolve: `curl … \| bash`, `eval "$(curl …)"` | ask | ask | allow |
| Anything else that is not a plain, known command: loops, `bash -c`, `npx`, unknown programs | ask | allow | allow |

- **Plan check:** for `apply <planfile>` it reads the plan and rates what it finds as critical or high: destroyed or replaced stateful resources, removed deletion protection, internet exposure, IAM wildcards, state-backend changes. In a protected environment critical findings block and high ones ask; in a standard one critical findings ask. You can mark your own resources as critical ([policy](docs/policy.md)).
- **Turning applygate off** is blocked in every tier, but only a managed install makes that a guarantee ([below](#what-it-does-not-protect-against)).
- **Outside protected environments,** applygate still asks about a command that can run code it cannot follow if the same repository holds a protected environment.
- **In a repository with no `.applygate.yaml`,** every directory counts as protected, but the last row applies only to a command that names an infrastructure tool or one of the agent's or applygate's own files. `strict_shapes: true` in your user config, or a managed install, applies it to every command ([policy](docs/policy.md)).

### Why not a pattern matcher?

applygate reads commands the way the shell does. It follows `cd`, variables, `bash -c`, `eval`, `sudo`, `xargs`, Makefiles, package scripts, scripts and base64 payloads to find what actually runs, so `grep "terraform destroy"` is just a grep and a destroy hidden in base64 is still a destroy. In a protected environment it also asks about anything that is not a plain command, because only plain commands are fully understood.

On 17 dangerous Terraform scenarios (our own set, so a demonstration, not a measure of coverage):

| Guard | Caught |
|---|---|
| Best existing open-source guard we tried (default config) | 5 / 17 |
| A competent hand-written Rego/regex policy | 14 / 17 |
| **applygate** (protected tier) | **17 / 17** |

The hand-written policy also blocked harmless text like `git commit -m "never run terraform destroy"`. The scenarios are in [harness/](harness), and `applygate selftest` runs all 248 scenarios against your binary.

## Supported agents

| Agent | Status | Can show you an ask prompt | If applygate cannot run |
|---|---|---|---|
| Claude Code | Tested live | yes (except in `acceptEdits`, `plan` and `dontAsk` modes) | the call is blocked (Claude Code 2.1.295 or later) |
| Codex | Tested live | no: an ask is a block | the call runs |
| GitHub Copilot CLI | Preview | yes | blocked; runs on a timeout |
| Cursor | Preview | no: an ask is a block | blocked |
| Gemini CLI | Tested with a scripted model | no: an ask is a block | the call runs |
| Windsurf (Cascade) | Preview | no: an ask is a block | the call runs |
| Devin (shell commands only) | Preview | no: an ask is a block | the call runs |
| OpenCode | Preview | no: an ask is a block | blocked; runs if the plugin fails to load |
| Cline | Preview | no: an ask is a block (it cancels the task) | blocked; runs on a timeout or a missing hook script |

- **`applygate init`** installs the hooks for Claude Code, Codex and Gemini CLI.
- **Gemini CLI** was tested inside Gemini CLI 0.74.1 with the model's replies scripted, so no real model was involved: the hook fires, blocks and fails as [docs/hosts.md](docs/hosts.md) says ([the script](review/agent-trial/gemini-scripted/run.sh)). It runs hooks only in trusted folders.
- **Preview** hooks follow each agent's documentation but have not been tested inside the agent. Install one with `applygate hook install --agent NAME`. To check it works, ask the agent to run `terraform destroy -auto-approve` in an empty directory: it should be blocked.
- **On agents that cannot ask,** a person can allow one stopped call with `applygate approve ID`. This is off by default, because an agent on the same machine can reach your terminal too ([policy](docs/policy.md)).
- **On agents where the call runs if applygate cannot start,** keep the agent's own sandbox and approval settings on as a second line.
- **MCP tools:** in Claude Code and Codex, calls to known infrastructure MCP servers (AWS, HCP Terraform, Kubernetes, gcloud, az, shell servers) are judged like the equivalent command. This has not yet been tested against the running servers ([mcp](docs/mcp.md)).

Per-agent details: [docs/hosts.md](docs/hosts.md), or `applygate hosts`.

## When something goes wrong

- **A check that fails** (a bad config, unreadable input, an internal error) blocks, unless every directory in the repository is configured as standard or disposable. `on_error` in your user config changes this.
- **A decision that takes longer than 25 seconds** is blocked.
- **If applygate cannot start at all,** the agent decides: see the table above. `applygate doctor` checks that the hook is in place.
- **To stop it blocking,** set `mode: observe` in your user config. **To remove it,** run `applygate hook remove --agent NAME` for each agent, then `brew uninstall applygate`.

## What it does not protect against

A hook cannot promise that a command is never allowed. What protects you when it is wrong is a boundary around the agent: credentials that can only plan, writes behind MFA, a versioned and locked state bucket, a host sandbox and a reviewed apply path.

- `applygate doctor --boundary` checks the ones it can and reports an assurance level from L0 (the hook only) to L3 (all of these in place) ([boundary](docs/boundary.md)).
- `applygate doctor --creds` asks your cloud accounts whether the credentials on this machine can change production without a person ([credentials](docs/credentials.md)).
- Stopping an agent from turning applygate off is guaranteed only with a managed, root-owned install ([managed](docs/managed.md)); without one it is best-effort.

Known gaps are in [docs/limits.md](docs/limits.md), and what has been tested live is in [docs/capabilities.md](docs/capabilities.md).

## Beyond agents

**From your terminal,** `applygate apply tfplan` judges a saved plan the way the hooks do, then runs `terraform apply` (or `tofu`). On an ask you confirm by typing the environment's name.

**In CI,** the same plan check runs between `plan -out` and `apply`, as a GitHub Action, in GitLab CI or Atlantis, or as a Terragrunt `before_hook`, and needs no agent. The Action can also write its verdict on the pull request ([docs/ci.md](docs/ci.md)):

```yaml
- uses: Flurit/applygate@v0.12.1
  with:
    plan: tfplan
    working-directory: envs/prod
    comment: true   # needs permissions: pull-requests: write
```

<p align="center">
  <a href="https://github.com/Flurit/applygate-demo/pull/1"><img src="docs/assets/pr-comment.png" alt="The applygate comment on a pull request that turns on storage encryption: block, because the plan replaces the orders database and deletes its automated backups" width="720"></a>
</p>

That comment is on [a demo pull request](https://github.com/Flurit/applygate-demo/pull/1) that turns on `storage_encrypted` for a database, a change Terraform can only make by replacing it.

## Model judge (optional)

No model is needed. If you want a second opinion on calls the rules do not recognize (Pulumi, database clients, unknown scripts), turn on `judge:` in your user config with a model you choose. It can only make a verdict stricter, never looser ([docs/judge.md](docs/judge.md)).

## Privacy

applygate makes no network calls by default, and logs decisions locally with secrets redacted. Three opt-in features do make network calls: the model judge, anonymous usage counts ([telemetry](docs/telemetry.md)), and live checks of your AWS identity and remote state. Three commands you run yourself also ask the cloud, read-only, what the credentials on your machine can do: `doctor --creds`, `doctor --boundary` and `scan --boundary`.

## Docs

- [Where it fits](docs/where-it-fits.md): next to pipelines, plan-only credentials, Sentinel and OPA, and who does not need it
- [Audit controls](docs/compliance.md): what applygate gives as evidence for SOC 2 and ISO 27001 change and access controls, and what it does not
- [Install](docs/install.md): installer, Homebrew, aqua and mise, Go, signature checks, the Claude Code plugin
- [Configuration](docs/config.md) and [policy rules](docs/policy.md)
- [Commands](docs/commands.md), [scan](docs/scan.md), [a sample scan report](docs/sample-scan.md)
- [Agents](docs/hosts.md), [MCP servers](docs/mcp.md), [CI](docs/ci.md), [running alongside dcg](docs/alongside-dcg.md), [in a template or example repository](docs/templates.md)
- [Limits](docs/limits.md), [public incidents replayed](docs/replays.md), [ways past it found so far](docs/bypasses.md), [threat model](docs/threat-model.md), [what has been tested](docs/capabilities.md)
- [What 175 bypasses taught us](https://flurit.ai/blog/stop-ai-agents-terraform-destroy?utm_source=applygate&utm_medium=oss&utm_campaign=readme): why a list of dangerous commands is not enough, on the Flurit blog
- [Upgrading from an earlier release](docs/upgrading.md), [changelog](CHANGELOG.md), [roadmap](docs/roadmap.md)

## Contributing

The easiest way in is a scenario: a command or plan that applygate gets wrong, added to the pack with the verdict it should get ([CONTRIBUTING.md](CONTRIBUTING.md)). Questions go in [Discussions](https://github.com/Flurit/applygate/discussions). If you find a way around the guard, report it privately as [SECURITY.md](SECURITY.md) describes, not in a public issue; [docs/bypasses.md](docs/bypasses.md) lists those found so far and how to look for one.

## License

Apache-2.0. See [LICENSE](LICENSE). Maintained by Flurit.
