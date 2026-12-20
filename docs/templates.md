# applygate in a template or example repository

A starter template, an example repository or a team's project skeleton can ship applygate, so that every repository made from it is guarded from its first commit. Running `applygate init --template` in it writes the files to commit:

- `.applygate.yaml`, the starter config, unless the repository already has one;
- the template hook for Claude Code (`.claude/settings.json`), Codex (`.codex/hooks.json`) and Gemini CLI (`.gemini/settings.json`).

It writes nothing outside the repository: no user config, no user-scope hook and no trust entry. For an application starter, run `applygate init --template --for app`: its config keeps builds, tests and dev servers quiet and protects any database on another machine ([config.md](config.md), "An application repository").

## Why a template needs its own hook

The hook `applygate init` and `applygate hook install` write names this machine's applygate binary by its full path, and in Claude Code it blocks the call when that binary cannot run (`onFailure: "block"`). Committed to a template, that path does not exist on anyone else's machine, so every tool call is blocked, reading a file included (Claude Code 2.1.353, tested 2026-12-20).

The template hook names no path:

```sh
if command -v applygate >/dev/null 2>&1; then APPLYGATE_TEMPLATE=1 exec applygate hook claude; fi
mkdir "${TMPDIR:-/tmp}/applygate-notice-$PPID" 2>/dev/null && echo '{"systemMessage":"applygate is not installed, so this call was not checked. See …"}'; exit 0
```

| Where the repository is used | What the template hook does |
|---|---|
| applygate is installed and on the agent's `PATH` | Runs it, so every call is judged. In Claude Code, `onFailure: "block"` still blocks a call when applygate crashes or times out |
| applygate is installed and a user-scope applygate hook is too | Leaves each call to the user-scope hook, so applygate runs once per call, not twice |
| applygate is not installed | Lets the call run. Claude Code and Gemini CLI show the person, once per agent session, that calls are not checked. Codex runs the call with no notice, as it does for any missing hook binary |

Tested live with Claude Code 2.1.353. Gemini CLI runs hook commands through `bash -c` and shows a hook's `systemMessage` (0.74.1, from its source); not tested live with the template hook. Codex runs hooks only after the person trusts them with `/hooks`. The template hook is a POSIX shell line, so it needs a POSIX shell where the agent runs hooks; it has not been tried on Windows.

## What it gives up

A missing applygate lets calls run. The hook `applygate hook install` writes blocks them instead. The cost is small where it matters:

- **An agent cannot make applygate go missing.** Deleting, moving, replacing or un-executing the applygate binary is blocked as guard tampering, and so is writing a program named `applygate` into a directory on `PATH` or into the repository. The settings files that hold the hook are guard files too.
- **`APPLYGATE_TEMPLATE` only defers to a hook that runs.** The template hook leaves a call to the user-scope hook only when the user settings hold the entry `applygate hook install` writes there: the same event and matcher, applygate run by its absolute path, hooks not turned off with `disableAllHooks`, and for Codex an entry trusted with `/hooks`. Starting an agent that leaves user settings out (`claude --setting-sources`) is blocked as tampering.
- **The variable alone defers nothing.** A repository's settings or `.env` can set `APPLYGATE_TEMPLATE` for the agent, and so for every hook it starts. applygate defers only when it was also started by the bare name `applygate`, as the template hook starts it; the user-scope hook and the Claude Code plugin start it by its absolute path, so they always judge the call.
- **`applygate doctor` says which case applies:** ok when a user-scope hook covers the repository, a warning when only the template hook runs applygate from `PATH`, and a failure when applygate is not on `PATH`.

For a hook that never lets a call through unchecked, the person runs `applygate hook install --agent claude --scope user` (or `codex`, `gemini`), or `applygate init`. A project-scope `applygate hook install` replaces the template hook with the full one; do not commit that file back to the template.

## What to tell the people who use the template

`applygate init --template` prints a paragraph for the template's README. The steps it gives are:

1. Install applygate ([install.md](install.md)).
2. Read `.applygate.yaml`, then run `applygate trust` in the repository. A repository config is not read until it is trusted on that machine, and until then every directory is protected, so changes to infrastructure and databases ask or are blocked.
3. Optionally, install a user-scope hook, which covers their other repositories too and blocks calls if applygate goes missing.

## Writing the config for a template

For an application, start from `--for app` and add the production hosts the template's README tells people to use. For infrastructure, name the template's environments as the people who use it will lay them out: `envs/prod/**` and `envs/dev/**`, workspaces, the AWS profiles or the databases its README tells them to create. A directory no environment names is protected. Keep the config short: the person trusting it has to read it.
