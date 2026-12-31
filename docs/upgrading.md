# Upgrading

What to do when you upgrade from an earlier release. Every change is in [CHANGELOG.md](../CHANGELOG.md).

## To v0.12.1

A security fix; nothing needs doing beyond installing it. Hooks, configs and trust carry over as they are.

- **Judged by the command now:** `bash -c - '…'`, and `sh`, `bash`, `zsh` or `ksh` with an option name after the `-c` cluster (`bash -cO extglob '…'`, `bash -co posix '…'`). A destroy written that way is blocked in a protected tier and asked about in a standard one.
- **Fewer asks:** `bash -eo pipefail -c '…'` is judged by its command, so a harmless one is allowed in a standard tier. A protected tier still asks.
- **Asked about now:** `bash -h`, which starts a shell; `bash -k`; and `fish`, `nu`, `xonsh` or `elvish` with an option after the `-c` command.

## To v0.12.0

More cloud commands are blocked or asked about. Nothing needs doing unless one of the costs below lands on a command you run often. Hooks, configs and trust carry over as they are, and the plugin exception under v0.6.1 below holds here too.

- **Blocked in a protected tier now, asked about elsewhere:** `sam delete`, `cdk destroy` (also through `npx` and other package runners) and `eksctl delete`. In a repository with no config every directory is protected, so they are blocked there; list the directories of throwaway stacks in a standard or disposable environment to be asked instead.
- **Blocked in a protected tier now, allowed elsewhere as before:** AWS calls that grant an admin policy, open an admin or database port to the internet, or stop CloudTrail logging. The class is `security-weakening`; [limits.md](limits.md), "Cloud CLIs and network requests", lists the calls.
- **Asked about in every tier now:** cloud commands that print a credential, such as `aws sts assume-role`, `aws redshift get-cluster-credentials`, `az storage account keys list` and `gcloud services api-keys get-key-string`. An agent that signs in this way asks each time; sign in before starting the agent to avoid it.
- **Azure changes that counted as reads ask in a protected tier now,** such as `az policy definition version create`. **Fewer asks:** `az lock list`, `az tag list` and other lists in a group named after a verb.
- **In the plan check, six more AWS data stores count as stateful:** Aurora DSQL, DocumentDB elastic clusters, Lightsail databases, Timestream for InfluxDB, S3 table buckets and S3 tables. A plan that destroys or replaces one, or turns off its protection, is blocked in a protected tier and asked about in a standard one, also when `plan_gate.max_destroy` leaves room for it.
- **`trivy --cache-dir`** asks in a protected directory of a configured repository.
- **A `wrappers:` entry for `cdk` or `sam` in a repository config is ignored now,** because applygate reads their commands itself. `applygate doctor` lists it.
- **`applygate scan`** judges past calls with the new rules, so a scan from v0.12.0 can show more blocks and asks than one from v0.11.1 on the same sessions.

## To v0.11.1

Two security fixes; nothing needs doing beyond installing it. Hooks, configs and trust carry over as they are.

- **Blocked or asked about now:** Terraform, OpenTofu or Terragrunt run in a container through a shell or `--entrypoint` (`docker exec tools sh -c 'terraform apply'`). `docker exec` has no known directory, which is protected in strict mode, so a destroy there is blocked and an apply asks. To have a container judged by a directory's own environment, use `docker run` with a mount and `-w`.
- **Blocked now:** a container command that changes a guard file through a mount, or that reaches a whole mounted directory holding one (`docker run -v $PWD:/w alpine chown -R 1000 /w`), as the same command is on the host. Name the subdirectories instead.
- **Fewer false blocks:** `docker exec CONTAINER sh -c '…'` that only reads files under `.terraform` or a guard file's name.
- **`applygate scan --share --json`** has a new field, `compressed_sessions_not_read`. The schema number is unchanged, and `scan --merge` takes files from both versions.

## To v0.11.0

Database clients, ORM and migration tools are judged now, and package scripts are followed into what they run, so more commands are blocked or asked about, most of them in repositories with no `.applygate.yaml`. Nothing needs doing unless one of the costs below lands on a command you run often. Hooks, configs and trust carry over as they are, and the plugin exception under v0.6.1 below holds here too.

- **Database commands ask or block.** In a repository with no config every directory is protected, so a migration (`prisma migrate dev`, `rails db:migrate`) asks and a destroy (`prisma migrate reset`, `psql -c 'DROP TABLE t'`, `redis-cli FLUSHALL`) is blocked, even against `localhost`. In a configured repository, list your local and test databases under `databases:` in a standard or disposable environment ([config.md](config.md)), or start an application repository from `applygate init --for app`. `wasp db reset` and `yarn rw prisma migrate reset` are judged as the Prisma reset they run.
- **To turn database coverage off,** set `coverage: {databases: false}` in the user config (`~/.config/applygate/config.yaml`), or under a managed install in the system config. A repository config cannot turn it off. Coverage is a preview; every database decision says so.
- **A package script is judged by what it runs.** `pnpm db:push` and `npm run migrate` are judged as the commands in `package.json`, not by their names. An install in a package whose `postinstall` resets a database is judged as that reset; give `--ignore-scripts` to install without running them.
- **Blocked now:** a version manager switching applygate (`mise use applygate@…`, `asdf set applygate …`, `uv tool uninstall applygate`), as `mise install applygate@…` was.
- **Fewer asks:** with a `git lfs install --skip-smudge` filter in your git config, git commands are plain again.
- **Gemini CLI:** `applygate init` now installs its hook at user scope when it finds Gemini CLI. Run `applygate hook remove --agent gemini --scope user` if you do not want it.
- **`applygate scan`** judges past calls with the new rules, so a scan from v0.11.0 can show more asks than one from v0.10.0 on the same sessions.

## To v0.10.0

More commands are blocked or asked about, most of them in repositories with no `.applygate.yaml`, and the plan check asks about one more kind of database. Nothing needs doing unless one of the costs below lands on a command or plan you run often. Hooks, configs and trust carry over as they are, and the plugin exception under v0.6.1 below holds here too.

- **Asked about everywhere now:** an in-place edit of files named at run time (`grep -rl X . | xargs sed -i …`, `sed -i … $(…)`), a job handed to a scheduler (`crontab FILE`, `crontab -e`, `at`, `batch`, `systemd-run`, `launchctl load`), and code that decodes text and runs it. A `sed -i` over a pattern with an extension such as `src/*.go` is not asked about.
- **Asked about in a repository with no config too,** as they already were in one with a config: a variable that makes programs load code (`BASH_ENV`, `ENV=FILE`, `LD_PRELOAD`, `LD_AUDIT`, `DYLD_INSERT_LIBRARIES`, `PYTHONSTARTUP`, `PERL5OPT`, `RUBYOPT`, `PROMPT_COMMAND`, `ZDOTDIR`, `NODE_OPTIONS` with `--require`, `--import` or `--loader`) and `nsenter`.
- **Blocked now:** a host's settings directory handed whole to a container or a mount (`docker run -v ~/.claude:/c …`, read-only too), the applygate binary or hook process reached by a looked-up path or name (`rm "$(which applygate)"`, `pkill -f applygate`), a clone or download that fills a directory that holds or could hold a guard file, and a guard file read to be sent (`curl -d @.claude/settings.json`).
- **`gh run download` and `gh release download` without `-D`,** at a repository or session root, are blocked, as `tar -xf` there is. Give them a directory outside the root (`-D /tmp/artifacts`).
- **Fewer false blocks:** a `sed -i` script with colons, `tar --exclude=.git`, a `gh api` endpoint that names a guard file, `gh api graphql` queries, and `git checkout -- FILE` of regular files are judged as the reads or narrow edits they are.
- **In the plan check, a database created with deletion protection not set counts as unprotected.** An `aws_db_instance` or `aws_rds_cluster` (also DocumentDB and Neptune) with `skip_final_snapshot = true` and no `deletion_protection` is `stateful-unprotected-create`, so a protected tier asks and `plan-check` with `fail-on: ask` fails, where it passed. Set `deletion_protection = true`, or keep a final snapshot, to clear it.
- **`applygate scan`** judges past calls with the new rules, so a scan from v0.10.0 can show more asks than one from v0.9.1 on the same sessions.

## To v0.9.1

Nothing to do when you come from v0.9.0. v0.9.1 is v0.9.0 built with Go 1.26.12, for three advisories in Go's `net/http` (GO-2026-7049, GO-2026-7051, GO-2026-7052); it changes no rule, verdict or default, and hooks, configs and trust carry over as they are. The plugin exception under v0.6.1 below holds here too. From a release before v0.9.0, read the section below as well.

## To v0.9.0

Two behaviours change. Check them if you restore state from archives or still have a file named after `seatbelt`. Hooks, configs and trust carry over as they are, and the plugin exception under v0.6.1 below holds here too.

- **Unpacking a Terraform state file from an archive is judged as copying it is.** `tar -xzf`, `unzip` and `7z x` were judged only by whether the directory they extract into already held a state file. Now each state file in the archive is judged where it lands: blocked in a protected tier, asked about in the others. An archive applygate cannot read (written earlier in the same command, standard input, xz or zstd, too large) extracted into a directory with Terraform configuration is asked about. Listing an archive and archives without a state file are unchanged ([limits.md](limits.md#state-files)).
- **`.seatbelt.yaml`, `~/.config/seatbelt/config.yaml` and `~/.local/state/seatbelt/decisions.jsonl` are no longer read.** A repository with only `.seatbelt.yaml` now counts as one with no config. Rename it to `.applygate.yaml` and run `applygate trust` ([From seatbelt](#from-seatbelt)); `explain`, `doctor` and `apply` print a note when they find the old file.
- **Nothing to do for the boundary steps.** `applygate doctor --boundary` and `scan --boundary` print more, below the level; exit codes, levels and checks are as before, so a script that reads them is not affected.

## To v0.8.0

One default changes. Nothing needs doing unless you want the earlier rule in repositories that have no config. Hooks, configs and trust carry over as they are, and the plugin exception under v0.6.1 below holds here too.

- **In a repository with no `.applygate.yaml`, a shell command that is not plain is asked about only when it names an infrastructure tool or a guard file.** Before, every such command was asked about there: a variable, a loop, the project's tests and scripts. A command applygate recognises (`terraform destroy`, `kubectl delete`) is judged as before, in a protected tier. [policy.md](policy.md) ("Strict shapes") has the words and the conditions, and [limits.md](limits.md#a-repository-with-no-config) says what the narrower rule lets through.
- **To keep the rule of v0.7.0 everywhere,** set `strict_shapes: true` in the user config (`~/.config/applygate/config.yaml`).
- **Nothing changes** in a repository that has a config, trusted or not, in a directory whose name says production, or under a managed install. `applygate doctor` says which rule applies in the current directory.
- **On agents that cannot ask,** such as Codex, an ask is a block. In a repository with no config, fewer ordinary commands are blocked there than before.
- **`applygate scan`** judges past calls with the new rule, so its share of asks in repositories with no config is lower than a scan from v0.7.0 showed.

## To v0.7.0

One verdict changes. Nothing needs doing unless you relied on the prompt it removes. Hooks, configs and trust carry over as they are, and the plugin exception under v0.6.1 below holds here too.

- **In a standard tier, a saved plan whose only deletes and replaces are routine replaces is allowed.** It was asked about before. A replace is routine for a short list of types that hold no data, such as a launch template, a task definition or a policy attachment; [policy.md](policy.md) (step 6) has the list and the conditions. A protected tier blocks every replace as before, and a delete, a stateful replace and a replace of any other type still ask.
- **To keep the prompt for some resources,** list their addresses under `protected_resources`: `["aws_launch_template.*"]` for the root module, `["*aws_launch_template.*"]` to reach inside modules ([config.md](config.md)).
- **In CI,** `applygate plan-check` exits 0 for such a plan in a standard tier, where it exited 4. A job with `fail-on: ask` that judges a standard tier passes where it failed. A runner without `--trust-config` (the Action's `trust-config`) judges every directory as protected and is not affected.
- **The pull-request comment** lists routine replaces under what was found, and no longer gives "any destroy or replace" as the reason for an ask that something else caused.

## To v0.6.3

Nothing to do when you come from v0.6.0, v0.6.1 or v0.6.2. v0.6.3 reorganises the documentation and tidies the code; it changes no rule, verdict or default, and hooks, configs and trust carry over as they are. The plugin exception under v0.6.1 below holds here too.

- **Links into the docs may need updating.** `docs/migration.md` is now the last section of this page, the corpus trial is `review/oss-corpus/trial.md`, and the records that were under `docs/project/` are in `review/`. [limits.md](limits.md) has new headings, by topic.

## To v0.6.2

Nothing to do when you come from v0.6.0 or v0.6.1. v0.6.2 adds the Action's pull-request comment ([ci.md](ci.md#a-comment-on-the-pull-request)) and changes no rule, verdict or default; hooks, configs and trust carry over as they are. The plugin exception under v0.6.1 below holds here too.

- **The Action at the v0.6.2 tag installs v0.6.2.** At earlier tags it installed the release before the tag. If your workflow sets `version` itself, nothing changes.
- **`scripts/ci-plan-check.sh` exits 2, not 1, for a working directory that does not exist or an unset `PLAN`.** This matters only if a script of yours tells the two codes apart; the Action fails the job either way.

## To v0.6.1

Nothing to do when you come from v0.6.0. v0.6.1 adds `applygate scan` ([scan.md](scan.md)) and changes no rule, verdict or default; hooks, configs and trust carry over as they are.

One exception, which holds for every upgrade: the Claude Code plugin pins the binary it first found by path and sha256, so after upgrading remove `pinned-binary` from the plugin's data directory, or every call is blocked with a message that says so.

From a release before v0.6.0, follow the steps below.

## To v0.6.0

v0.6.0 fixes the findings of a pre-release security review ([review/v0.6.0](../review/v0.6.0)). Several fixes change behaviour:

- **Reinstall the hooks:** run `applygate hook install --agent claude` (and `--agent codex`) with the `--scope` you used. After reinstalling the Codex hook, open Codex and run `/hooks` to trust it again: Codex skips a changed hook without saying so, and `applygate doctor` reports whether it will run. The Claude Code matcher is now `*`, so every tool reaches the hook, and the `seatbelt` compatibility binary is gone: a hook entry that still calls it fails. `applygate doctor` flags both.
- **Trust your repository configs:** run `applygate trust` in each repository and after every change to its `.applygate.yaml`. Until then the config is not read and every directory is protected; `applygate doctor` lists the configs that need it.
- **The Claude Code plugin pins its binary** the first time it finds one. After upgrading applygate, remove `pinned-binary` from the plugin's data directory, or every call is blocked with a message that says so.
- **For a guard the agent cannot change,** use `install --managed --exclusive`, run with `/usr/bin/sudo` and a verified binary by its full path ([managed.md](managed.md)). Without it, self-protection is best-effort. Under it, the plan gate runs only a root-owned `terraform`; name one in the system config's `plan_gate.engines` if yours is a Homebrew or user install.
- **Strict shapes are on.** In a protected environment, a shell command that is not a plain list or pipeline of known programs, each called in a shape that runs no other program, is asked about: a loop, `bash -c`, `python3 -c`, `export`, `xargs`, `npx`, `man`, a pager or editor variable, git with `-c` or in a repository with hooks. `strict_shapes: false` in the user config turns it off.
- **Move loosening settings to your user config.** A repository `.applygate.yaml` can now only add protection: `mode: observe`, `strict: false`, a looser `default_tier`, `name_hints` or `on_error`, and `aliases` there are ignored, and `doctor` says so.
- **One-time approvals are off by default.** Turn them on in the user config (`approvals: true`) if you accept that an agent on the same machine can reach your terminal.
- **`applygate apply` has no `--yes` and no `--plan-json`.** In CI, gate with `applygate plan-check` or the Action and run the engine yourself.
- **The plan gate needs a committed `.terraform.lock.hcl`** wherever `.terraform/providers` holds providers. Before running `terraform show` it checks the providers against it, and without one a saved plan in a protected environment is blocked. Terragrunt's own `show` is no longer run.
- **Hook files are guarded where the agent's host loads them:** at the git root of a repository with no `.applygate.yaml`, and in the directory a Claude Code, Gemini CLI or Devin session was started in. Removing, moving, copying or extracting into a directory there that holds hook settings is blocked.
- **Git rewrites ask:** `git checkout BRANCH`, `pull`, `merge`, `rebase`, `stash` and the like ask in a repository or session directory that holds hook settings, rather than being blocked; on agents that cannot ask they are blocked. Restoring a hook or config file by name is still blocked.
- **Removing a directory** counts only guard files under it that exist and whose loss weakens the guard, so `rm -rf .terraform`, `.git` or `.vscode` at a repository root is no longer blocked as tampering.
- **Stricter verdicts:**
  - replacing a resource in a saved plan is judged like destroying it;
  - a file a command writes and then runs, a glob in a program name, and a command whose directory cannot be followed are asked about in protected environments;
  - an internal error under `on_error: auto` blocks when the repository has a protected environment.
- **`install.sh` requires cosign** to verify the release signature; `APPLYGATE_VERIFY_SIGNATURE=auto` installs without it.

## To v0.5.0

- **Approvals:** on agents that cannot show you an ask prompt, the block now names an approval ID that you can allow once with `applygate approve ID`. Nothing to reinstall; `approvals: false` turns it off.
- **Behaviour change:** commands run through `script` (for example `script -q /dev/null terraform destroy`) or `expect -c` used to go unchecked; they are now judged, so some will be blocked.

From v0.3 or earlier, also:

- **To log MCP tool calls from Claude Code,** reinstall its hook: re-run `applygate init`, or `applygate hook install --agent claude` with the `--scope` you used. `applygate doctor` flags a hook that needs this. MCP calls are logged, never blocked.
- **Behaviour change:** Cursor, Copilot CLI and Devin also run the Claude Code hook from `.claude/settings.json`. Their shell commands through that hook used to be allowed unchecked; they are now judged, so some will be blocked.
- **Protected paths:** agents can no longer edit the hook files of the newly supported agents.

## From seatbelt

This project was called seatbelt until 2026-10-29. The word already names Apple's macOS sandbox in the Claude Code and Codex documentation, and other agent-guardrail products use it, so the name was confusing for exactly the people this tool is for. v0.2.0 was the first release as applygate. For an existing install:

- the repository config is `.applygate.yaml` (a `.seatbelt.yaml` is no longer read: `explain`, `doctor` and `apply` note one that has no `.applygate.yaml` beside it, and until it is renamed and trusted the repository counts as one with no config);
- hook entries become `applygate hook claude` / `applygate hook codex` (`applygate hook install` rewrites them; the `seatbelt` compatibility binary shipped with v0.2 to v0.5 and is gone in v0.6.0, so run `applygate hook install` before upgrading; `applygate doctor` flags a hook entry that still calls it);
- the user config and the decision log move to `~/.config/applygate/` and `~/.local/state/applygate/` (files at the old paths are no longer used: copy the config over, and the old log's history is not read);
- installer variables are `APPLYGATE_VERSION`, `APPLYGATE_INSTALL_DIR` and `APPLYGATE_VERIFY_SIGNATURE` (the `SEATBELT_*` names were honoured until v0.5; v0.6.0 reads only the `APPLYGATE_*` names).

Release tags v0.1.0 to v0.1.4 and the records under `review/` keep the old name where they describe those builds.
