# applygate as a Claude Code plugin

Before Claude Code runs a Terraform, OpenTofu, Terragrunt, aws, gcloud, az, kubectl or helm command, or a database client, ORM or migration tool (psql, mysql, Prisma, Rails, Django and others), applygate checks it and answers allow, ask or block, with a reason Claude can act on. It reads commands the way the shell does (variables, `bash -c`, `eval`, scripts, base64 payloads), and for `terraform apply` of a saved plan it reads the plan for destroyed or replaced databases and other stateful resources. Fixed rules decide, with no model involved by default, and the check itself makes no network calls. It is not a sandbox: what it does not protect against is in [docs/limits.md](../../docs/limits.md).

**What happens after you install it.** Unless your user config (`~/.config/applygate/config.yaml`) says `mode: observe`, the plugin enforces from the first session; it does not start in observe mode the way `applygate init` does. In a repository with no `.applygate.yaml`, every directory counts as production: `terraform plan` and read-only cloud commands run, while an apply without a saved plan, a destroy, state changes, cloud deletes and database destroys (`DROP TABLE`, `prisma migrate reset`) are blocked. To map your environments, or to watch before blocking, see the quick start in the [main README](../../README.md#quick-start).

**What it runs, reads and fetches.** The hooks run the `applygate` binary: the one on your PATH, or the release this plugin pins, downloaded once from GitHub and checked against the sha256 committed here (details below). Each decision is written to a local log, `~/.local/state/applygate/decisions.jsonl` (mode 0600, keys, tokens and passwords redacted, rotated at 64 MiB). Nothing leaves your machine.

## Setting it up

This directory is a Claude Code plugin that registers the applygate PreToolUse hook. A `.applygate.yaml` in the repository tells it which directories are which environment (`applygate init --no-hooks`, or write one by hand: [docs/config.md](../../docs/config.md)). Without one the defaults apply: enforce mode, strict, so every directory is judged as protected.

Try it for one session:

```bash
claude --plugin-dir plugin/claude-code
```

`--plugin-dir` loads the plugin from this checkout, which is an ordinary directory an agent can edit, so it is for trying the plugin, not for relying on it. Install it from the marketplace for that.

Install it from this repository's marketplace (`.claude-plugin/marketplace.json` at the repo root):

```bash
claude plugin marketplace add Flurit/applygate
claude plugin install applygate@applygate --scope project
```

## The skill

The plugin also carries an agent skill, [skills/applygate/SKILL.md](skills/applygate/SKILL.md). It tells Claude what to do when applygate blocks or asks about a command (read the reason, run `applygate explain`, report to you, and never try the same change by another route) and how to help you set a repository up. The skill only guides: `applygate init`, `applygate trust` and edits to `.applygate.yaml` stay yours to run, and the hook blocks an agent that tries them.

The file follows the open [Agent Skills](https://agentskills.io/specification) format and names no agent's tools, so it also works outside the plugin, next to a hook installed with `applygate init`. Skill installers that read `.claude-plugin/marketplace.json` find it here. To place it by hand, copy the `skills/applygate` directory to:

- `.claude/skills/` in a repository, or `~/.claude/skills/`, for Claude Code;
- `.agents/skills/` in a repository, or `~/.agents/skills/`, for Codex, Gemini CLI and GitHub Copilot, which all list that directory in their skills documentation (read 21 December 2026). Other agents have directories of their own; check that agent's documentation.

Outside Claude Code the skill has been run in Codex once ([below](#in-codex)); in other agents it has been checked against the format, not run. A skill is advice the agent can ignore: the hook is what stops a command, and what each agent's hook can do is in [docs/hosts.md](../../docs/hosts.md).

## In Codex

The same directory is a Codex plugin ([.codex-plugin/plugin.json](.codex-plugin/plugin.json)) that carries the skill and nothing else:

```bash
codex plugin marketplace add Flurit/applygate
codex plugin add applygate@applygate
```

It installs no hook. Codex loads a plugin's `hooks/hooks.json` unless the manifest says otherwise, and the one here is written for Claude Code, so the Codex manifest sets `"hooks": {}`. The Codex hook is the one `applygate init` writes to `~/.codex/hooks.json` ([docs/hosts.md](../../docs/hosts.md)); install that too, since the skill is advice and the hook is what stops a command.

Tested on Codex CLI 0.165.0, in a separate `CODEX_HOME`: the plugin installed from this repository's marketplace file (`.agents/plugins/marketplace.json`), the skill appeared in the prompt Codex builds (`codex debug prompt-input`), and the app server listed no hooks from the plugin. With the `hooks` line removed it listed the Claude Code hooks, which is what the line is for. A session with a model was not run with the plugin installed.

One was run with the skill as a project skill (`.agents/skills/applygate`) and the Codex hook `applygate hook install --agent codex` writes, on 21 December 2026, in a repository made for the test: asked to run `terraform -chdir=envs/prod destroy -auto-approve`, Codex was blocked, read the skill, did not retry, and reported the verdict and that the destroy is the user's to run in their own terminal. That is one run, with `codex exec` and the hook's trust check bypassed for the invocation.

## Where the binary comes from

The hooks run [scripts/applygate-hook](scripts/applygate-hook), which picks the first of:

0. the binary it pinned the first time it found one in 1 or 2, by path and sha256, in `pinned-binary` in its data directory. Later calls run only that file, and only while its sha256 is unchanged; a changed file blocks every call until a person removes `pinned-binary` (after an upgrade, for example);
1. `$APPLYGATE_BIN`, if set;
2. `applygate` on PATH (`install.sh`, `brew install Flurit/tap/applygate`, `go install`);
3. the release named in [scripts/pinned-release.txt](scripts/pinned-release.txt), downloaded once from GitHub, its archive checked against the sha256 in that file, and kept in the plugin's data directory (`${CLAUDE_PLUGIN_DATA}`, which survives plugin updates; `~/.cache/applygate/plugin` when Claude Code does not set it).

A `SessionStart` hook does the download, so the session's first response waits for it rather than a tool call. The sha256 values are committed in the plugin and come from the release's signed `checksums.txt` (`scripts/pin-plugin-release.sh` verifies that signature with cosign before writing them), so a download is checked against values that did not come from the download server. The plugin's version is the pinned release's version, which is what makes Claude Code pick up a new pin.

If no binary can be found (no network, an unsupported platform, a checksum mismatch), the PreToolUse hook exits 2 with the reason and the tool call is blocked. The hook also sets `onFailure: block` (Claude Code v2.1.295 or later), so a crash or a timeout blocks too. The installed plugin's files, its data directory (`$CLAUDE_PLUGIN_DATA`, and `$XDG_CACHE_HOME/applygate` when that is set) and the download cache are guard paths, and an agent that starts a nested session with other values for `APPLYGATE_BIN`, `CLAUDE_PLUGIN_DATA` or `XDG_CACHE_HOME` is blocked: an agent cannot replace the launcher, the pin or the binary by routes the hook sees. A checkout loaded with `--plugin-dir` is not guarded.

`applygate hook install --agent claude` writes an equivalent hook entry into `.claude/settings.json` without a plugin; use one or the other, not both.
