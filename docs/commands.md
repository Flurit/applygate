# Commands

`applygate help` lists them too; `applygate COMMAND -h` shows a command's options.

| Command | What it does |
|---|---|
| `applygate init` | Write a starter config and install hooks for the agents it finds |
| `applygate init --for app` | The same, with a config for an application repository: the code is standard and any database on another machine is protected ([config.md](config.md)) |
| `applygate init --template` | For a template or example repository: write the starter config and hooks that name no path on this machine, for Claude Code, Codex and Gemini CLI ([templates.md](templates.md)) |
| `applygate check "<cmd>"` | Dry-run a command (exit 0 allow, 4 ask, 3 block); `explain` shows the reasoning |
| `applygate apply <planfile>` | Judge a saved plan, confirm, then apply |
| `applygate trust` | Review and trust this repository's `.applygate.yaml`; until then it is not read and every directory is protected |
| `/usr/bin/sudo /path/to/applygate install --managed --exclusive` | Root-owned install the agent's user cannot change ([managed.md](managed.md)) |
| `applygate approve [ID]` | Allow once a call an agent was stopped on because it could not ask you; without ID, list pending requests |
| `applygate plan-check plan.json` | Judge `terraform show -json` output; `--comment-file FILE` also writes the verdict as the Markdown of a pull-request comment ([ci.md](ci.md#a-comment-on-the-pull-request)) |
| `applygate scan [--days N] [--dir DIR] [--boundary] [--share [--json]]` | What your agents can reach (the boundary checks; `--boundary` adds the credential audit and the steps to the next level), and what applygate would decide on the calls Claude Code and Codex already made, read from their session files; no hook needed, nothing is run. `--share` prints counts only, and `--share --json` the same counts as one JSON object ([scan.md](scan.md)) |
| `applygate scan --merge [--json] FILE...` | Add up the `scan --share --json` files of several machines: totals, machines per boundary level, the lowest level ([scan.md](scan.md#for-a-team)) |
| `applygate report` / `suggest` | Summarize the decision log / propose a config from it |
| `applygate doctor` | Check config, hooks and versions |
| `applygate doctor --boundary [--require L2]` | The assurance level this machine reaches (managed install, audited credentials, host sandbox) and the steps to the next, exit 1 below the level you require ([boundary.md](boundary.md)) |
| `applygate doctor --creds` | Ask AWS, Google Cloud, Azure and the clusters whether the credentials here can change production without a person ([credentials.md](credentials.md)) |
| `applygate hook install\|remove --agent NAME` | Manage one agent's hook |
| `applygate hosts` | What each agent supports |
| `applygate selftest` | Run the scenario pack against this binary |
| `applygate telemetry status\|on\|off` | Anonymous usage counts, off by default |
