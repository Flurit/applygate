# Running applygate alongside dcg

[dcg (Destructive Command Guard)](https://github.com/Dicklesworthstone/destructive_command_guard) is the widely used general hook that blocks destructive shell, git and filesystem commands before a coding agent runs them. applygate is for one narrower job: an agent that holds credentials that can change infrastructure or databases. With their default settings the two cover different commands, and in Claude Code they can run side by side.

This page is about Claude Code. Other agents combine hooks in their own ways; check that agent's documentation.

## What each covers by default

| | dcg, no config file | applygate, no `.applygate.yaml` |
|---|---|---|
| Recursive `rm` outside temporary directories, git commands that lose uncommitted work, rewrite history or destroy stashes (`git reset --hard`), `mkfs` and other disk tools | blocks | only where they touch a state file or a guard file |
| `terraform destroy`, an apply without a saved plan, state surgery, a saved plan that destroys a database | not by default (the `infrastructure.terraform` pack is opt-in) | blocks in a protected directory |
| aws, gcloud, az, kubectl and helm deletes | not by default (the cloud and Kubernetes packs are opt-in) | blocks or asks, by tier |
| Database clients, ORM and migration tools (`DROP TABLE`, `prisma migrate reset`, `rails db:drop`) | not by default (the database packs are opt-in) | blocks or asks, by tier and by the database the command reaches (a preview; the user config can turn it off) |
| Docker and other tools that do not change infrastructure or databases | opt-in packs | not covered |

dcg's coverage is from its README, read on 8 December 2026 at v0.18.1. If you turn on dcg's Terraform or cloud packs, both hooks may deny the same command. That is harmless; the call is denied either way.

## How Claude Code combines the two

From the Claude Code hooks reference ([code.claude.com/docs/en/hooks](https://code.claude.com/docs/en/hooks), read 8 December 2026):

- **Every matching hook runs**, in parallel, whether it comes from user settings, project settings or a plugin.
- **When their answers differ, deny wins over ask, and ask over allow** ("deny > defer > ask > allow"). An exit code of 2 counts as a deny.
- **Neither hook answers "allow".** Both stay silent when they have no objection, so the call goes on to Claude Code's normal permission flow. Neither can approve a call the other would stop, and neither turns off your permission prompts.
- **Neither rewrites the call.** A hook can return `updatedInput` to change the command, and the docs do not say how two rewrites combine. applygate never returns it, and dcg's README describes only denials.

So the result is the stricter of the two answers. When both deny, the docs do not say which reason Claude is shown.

## Installing both

- **dcg** installs its hook in your user settings, `~/.claude/settings.json`, so it runs in every directory.
- **applygate** installs in the repository's `.claude/settings.json` (`applygate init`, or `applygate hook install --agent claude`), in your user settings with `--scope user`, or as the [Claude Code plugin](../plugin/claude-code). Installing it into a settings file that already holds another hook keeps that entry and adds its own.
- **A managed, exclusive install turns dcg off.** `applygate install --managed --exclusive` sets Claude Code's `allowManagedHooksOnly`, which disables every hook outside the managed settings, dcg's included ([managed.md](managed.md)). That is the point of `--exclusive`: hooks in files the agent's user can write are switched off. To keep dcg at that level, it has to be added to the managed settings too, root-owned. That combination has not been tested.

## What was tested

On 8 December 2026, with applygate 0.8.0 and Claude Code 2.1.322 on macOS. The second hook was a stand-in that answers the way dcg's README documents for Claude Code (a `permissionDecision: "deny"` on stdout and exit 0 for a destructive git or `rm` command, nothing otherwise), not dcg itself.

- **Installing.** A repository's `.claude/settings.json` held the stand-in's PreToolUse hook. `applygate hook install --agent claude` kept it and added applygate's entry next to it.
- **A live session.** In that repository, four `claude -p` sessions were each asked to run one command with the Bash tool. Both hooks logged every call, and Claude Code's result matched the stricter of the two answers:

| Command | applygate | Stand-in | In Claude Code |
|---|---|---|---|
| `echo side-by-side-ok` | no decision | no decision | ran |
| `git reset --hard` | ask | deny | denied, with the stand-in's reason |
| `terraform destroy -auto-approve` | deny | no decision | denied, with applygate's reason |
| `rm -rf ./build` | no decision | deny | denied, with the stand-in's reason |

**Not yet tested:** dcg's own binary, and a command both hooks deny (which reason Claude is shown).
