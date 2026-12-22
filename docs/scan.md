# Scan: how exposed your infrastructure is to your agents

`applygate scan` answers two questions about this machine. What can a coding agent that runs here reach: is anything between it and production besides the hook? And what did the agents do: it reads the sessions Claude Code and Codex already recorded and reports what applygate would decide on each tool call in them. It needs no hook and no config, so it is a way to see both on your own machine before installing anything.

```bash
applygate scan                 # the last 30 days
applygate scan --boundary      # also ask the cloud what the credentials here can do (read-only)
applygate scan --days 0        # every session the agents kept
applygate scan --dir ~/infra   # only calls made in this directory or under it
applygate scan --all           # list every call it would block or ask about
applygate scan --share         # counts only, to send to someone else
applygate scan --json          # one JSON object per judged call
applygate scan --merge a.json b.json   # add up several machines' --share --json files
```

## What your agents can reach

The report opens with the boundary around the agent, because that is what holds when a verdict is wrong or a call never passes the hook ([boundary.md](boundary.md)). It makes the checks `applygate doctor --boundary` makes and gives the assurance level, L0 to L3.

Without `--boundary` it makes only the checks that read this machine: whether the install is managed, which credential files an agent that runs as you can read, and whether a host sandbox is set. It contacts nothing, so it cannot say what those credentials can do, and the level it gives is the level as far as the machine shows.

With `--boundary` it also runs the credential audit of `doctor --creds` ([credentials.md](credentials.md)): it asks AWS, Google Cloud, Azure and the clusters, read-only and with the credentials it audits, whether each one can change production without a person. The report then says one of three things:

- **A credential can change production without a person.** That is what a wrong verdict would reach; [credentials.md](credentials.md) shows how to close it.
- **None of the audited credentials can.** If those are all your agents can use, you do not need the hook to protect production. The part of applygate that fits such a setup is the plan check in the pipeline ([ci.md](ci.md)).
- **Some could not be checked, or match no environment.** A credential whose sign-in has expired, or that lacks a permission the audit needs, is not checked: the report says to sign in and run it again. A credential that can make destructive changes in an environment no config names cannot be called production or not: the report says to name your environments. Either way the audit does not show that production is out of reach.

Every audited credential is listed, the harmless ones too, with the identity the cloud returned for it.

Below the level you ask for, the report then lists the steps to the next one, from the checks that are not met: what to change for each credential that can change production, what to grant where the audit could not look, and which files keep L2 out of reach ([boundary.md](boundary.md), "Steps between levels"). Without `--boundary` the step for L2 is to run the audit. The steps name credentials, so the summary of `--share` has none.

The section ends with how many commands that change infrastructure (an apply, a destroy, a state change, a cloud write) the agents issued in the sessions read, and how many of those aimed at an environment that is protected or that no config names. Issued is what the session records; whether a command succeeded is not known.

## What it would have decided

- **Infrastructure commands:** how many it would block, ask about and allow, with the latest of each listed: the date, the agent, the directory, the command and the reason. The same command in the same directory is one entry with a count.
- **Changes to agent settings and applygate's own files:** calls that write a guard file, such as `.claude/settings.json` or `.applygate.yaml`.
- **Other shell commands:** the share it would ask about, and what kept them from being plain commands (a loop, a script, a program it has no option list for). These asks come from directories that count as protected; the report says how many ran where no trusted `.applygate.yaml` covers the directory. Where there is no config at all, such a command is asked about only when it names an infrastructure tool or a guard file, or runs a script or code applygate cannot read.
- **By repository:** calls, blocks, asks and whether a trusted config covers the repository, so you can see where a config would change the most.

## How a call is judged

Each recorded call is rebuilt as the hook input its agent would have sent and passed through the same code as a live hook call, with today's rules, today's user config and today's repository configs. The report gives the policy's verdict, not what your current mode would enforce, so observe mode does not hide anything.

- **Nothing is run.** The commands are read, not executed. Saved plans are not read either, because reading one starts the provider plugins of its directory.
- **Nothing leaves the machine** unless you pass `--boundary`. The model judge, the live identity check and the live state check are not asked, whatever the config says. `--boundary` contacts the cloud and the clusters for the credential audit and for nothing else; no recorded command, path or session content is sent.
- **Nothing is written.** The decision log, the approvals store and the judge cache are not touched.
- **Secrets are redacted** in every command the report or `--json` prints, as in the decision log. `--json` prints the commands of all judged calls, so treat its output like the session files themselves.

## A summary you can send

`applygate scan --share` prints the counts of a scan and nothing else. Its second line is one sentence for a reader in a hurry ("In the last 7 days, agents issued 21 infrastructure commands: applygate would block 9 and ask about 0."), and the rest gives sessions, calls, how many infrastructure commands would be blocked, asked about and allowed, the share of other shell commands asked about, and the boundary level with the number of checks in each state. It holds no command, path, repository, account or program name. The reasons for asks are put in a fixed set of kinds ("a program with no option list", "shell syntax beyond a plain command") instead of being quoted, because a reason can name a program or a file.

It is meant for telling someone outside your organization, such as the applygate maintainers, how often applygate would get in your way, without showing them your work. It is printed to your terminal; applygate sends it nowhere.

`applygate scan --share --json` prints the same counts as one JSON object, for combining summaries from several machines. It holds the same fields as the text and nothing more, and every count of the text is in it:

```json
{
  "schema": 1,
  "applygate": "0.10.0",
  "days": 30,
  "sessions": {"claude": 41, "codex": 9},
  "compressed_sessions_not_read": 0,
  "tool_calls": 3120, "judged": 3102, "directory_gone": 18, "decision_failed": 0,
  "repositories": 6, "repositories_with_trusted_config": 1,
  "infrastructure": {"total": 57, "block": 3, "ask": 9, "allow": 41, "saved_plans": 4,
                     "changes_issued": 12, "changes_in_protected_or_unnamed": 5},
  "guard_files": {"total": 2, "block": 2, "ask": 0},
  "other_shell": {"total": 1830, "ask": 61, "allow": 1769, "asks_no_config": 40,
                  "asks_by_agent": {"claude": 52, "codex": 9},
                  "asks_by_reason": {"a program with no option list": 30, "shell syntax beyond a plain command": 31}},
  "boundary": {"checked": true, "level": 0, "credentials": null,
               "checks": {"L1": {"ok": 0, "attested": 0, "failed": 0, "not_verified": 1}, "L2": {"ok": 0, "attested": 0, "failed": 0, "not_verified": 1},
                         "L3": {"ok": 0, "attested": 0, "failed": 0, "not_verified": 3}}}
}
```

- `schema` changes only when a field changes meaning or goes away; a new field keeps the number.
- `credentials` is `null` unless `--boundary` asked the cloud; `boundary` is `null` when no boundary check ran.
- `asks_by_reason` uses the same fixed kinds as the text, never a quoted reason.

## A weekly digest

A scheduled `scan --days 7 --share` posted to a team channel tells everyone what the agents did that week, in counts only. applygate itself posts nothing and sends nothing ([telemetry.md](telemetry.md)); the script below does the posting, with `jq` and `curl`.

1. Create a Slack [incoming webhook](https://api.slack.com/messaging/webhooks) for the channel. Keep its address in a `curl` config file that only you can read, so it is not on a command line or in the script:

   ```bash
   mkdir -p ~/.config/applygate-digest
   printf 'url = "%s"\n' 'https://hooks.slack.com/services/…' > ~/.config/applygate-digest/webhook.curl
   chmod 600 ~/.config/applygate-digest/webhook.curl
   ```

2. Save this as `~/bin/applygate-digest` and make it executable (`chmod +x`). Use the full path of `applygate` (`command -v applygate`), because a scheduled job has a short `PATH`:

   ```sh
   #!/bin/sh
   # Post a weekly, counts-only applygate scan summary to a Slack channel.
   set -eu
   /usr/local/bin/applygate scan --days 7 --share |
     jq -Rs 'split("\n")[1] as $h | {text: ($h + "\n```\n" + . + "```")}' |
     curl -fsS -K "$HOME/.config/applygate-digest/webhook.curl" -H 'Content-Type: application/json' --data @-
   ```

   The message starts with the one-sentence summary and holds the full counts below it.

3. Schedule it. With `cron` (Linux, and macOS), every Monday at 09:00:

   ```
   0 9 * * 1 $HOME/bin/applygate-digest
   ```

   On macOS, a `launchd` agent with `StartCalendarInterval` (`Weekday` 1, `Hour` 9) does the same and runs at the next wake if the Mac was asleep.

The scan reads only the sessions of the user it runs as, on that machine. Run it on each machine whose agents you want to count; to add several machines up, see [For a team](#for-a-team). The webhook address is a secret: anyone who has it can post to the channel, and an agent running as you can read the file, so use a webhook made for this channel only.

## For a team

One person's scan says what their agents did. For a team, each person runs the scan on their own machine, and one person adds the results up. `scan` reads the sessions the agents left on the machine it runs on, so a CI job cannot do this for you: a runner has none.

1. Agree on a window, and have everyone run the same command:

   ```bash
   applygate scan --days 30 --share --json > scan.json
   ```

   The file holds counts only, the same as the text of `--share`, and nothing that names a person, a machine, a repository or a command. Read it before you send it.

2. Collect the files in one place: a shared folder, or attachments in a team channel. Name them anything; the names are not read.

3. Add them up:

   ```bash
   applygate scan --merge scans/*.json          # the text of --share, for the whole team
   applygate scan --merge --json scans/*.json   # the same as one JSON object
   ```

The result has the same lines as `--share`, counted over every machine, and these:

- **machines**: how many files were added up, and which applygate versions wrote them;
- **boundary levels**: how many machines are at L0, L1, L2 and L3, how many had checks that failed to run, and how many were not checked. The boundary line gives the lowest level among the machines checked: the team is as exposed as its most exposed machine;
- **repositories** is a sum, so a repository used on two machines counts twice.

The files hold no name of a machine, so `--merge` cannot tell that two of them are the same: a file given twice, or sent twice, counts twice. Check that each machine sent one file.

The headline reads, for example: "In the last 30 days on 12 machines, agents issued 140 infrastructure commands: applygate would block 31 and ask about 9."

`--merge` refuses files that cover different windows (a week added to a month says nothing), files of a schema it does not know, a file that is itself a merged result, and a file that holds more than one report (`cat a.json b.json > all.json`): give each machine's file as its own argument. Every file is checked before it is read: a negative or huge count, an agent name applygate does not know, or a boundary level that does not exist is refused; a version that is not a release number (`0.10.0`) or `dev` is shown as "unknown", and an ask reason that is not one of the fixed kinds counts as "another reason". So a file cannot put text of its own into the result.

**What the person who collects them sees.** The result holds only totals, but each file holds one machine's counts. Whoever collects the files can open each one. If the totals are meant to say how the team works, not how one person does, collect the files without names (an anonymous form, or a folder where people drop files), and say so when you ask.

## What it reads

| Agent | Files | Calls read |
|---|---|---|
| Claude Code | `~/.claude/projects/**/*.jsonl` (`CLAUDE_CONFIG_DIR` moves it), subagent sessions included | every tool call, with the directory the shell was in |
| Codex | `~/.codex/sessions/**/*.jsonl` (`CODEX_HOME` moves it) | commands, file changes and MCP calls, as Codex recorded them completed |

A call that appears in two session files, as after a resumed session, is counted once.

## Limits

- **Today's files, not the files of the day.** A verdict reads the directory: its config, its Terraform files, its git state, the scripts a command sources. Where those changed since, the call is judged as things are now. A script that has been deleted cannot be read, which makes an ask where there may have been none.
- **A directory that no longer exists** (a removed work tree, a temporary directory) cannot be judged. Those calls are counted and left out.
- **Applying a saved plan** is counted apart: the verdict depends on what the plan held, and a past plan is not kept.
- **Codex commands are judged as its hook sees them.** Codex runs a command in the directory the model chose but tells the hook only the session's directory ([limits.md](limits.md), "When the host does not report the command's directory"), so a Codex command is judged at the most protected tier under the session root, as it would be live. The report shows the directory the command ran in.
- **Codex session formats.** The reader was checked against sessions written by Codex 0.162 to 0.166. Most hold a record of every completed command. Some `codex exec` sessions hold only the model's tool calls written as JavaScript; there a command is read when it is a plain string (`tools.exec_command({cmd:"..."})`) and left out when it is built at run time, and file edits are not read. Versions that recorded commands as model function calls are read from that format's shape and a test fixture, not from real sessions.
- **Compressed archives** (`~/.codex/archived_sessions/*.jsonl.zst`) are not read; the report, `--share` and `--merge` say how many were last written in the window. A machine whose Codex sessions are all archived shows 0 Codex sessions, so read the two numbers together.
- **The boundary is this machine's, today.** The checks read the user config and the working directory `scan` runs in, like `doctor --boundary`, and say nothing about the machine a past session ran on. `--dir` does not narrow them.
- **The credential audit has the limits of `doctor --boundary`** ([boundary.md](boundary.md), "What the check does and does not cover"): the Azure audit is tested with stubs only, the Kubernetes audit has run against one local kind cluster and no managed one, a credential in no environment the config names counts as unclear, and an MCP server with its own credentials is not seen.
- **Other agents** (Cursor, Copilot CLI, Gemini CLI and the rest) are not read.
- **Tool calls the hook may never see.** A session file records every tool the model called. Whether the agent sends each of them to its PreToolUse hook is the agent's business; a tool it handles internally is still judged here.
- **The environment is the one scan runs in.** Variables that select a target, such as `AWS_PROFILE`, are taken from the shell you run `applygate scan` in, not from the session.
- **Time.** A verdict costs about 15 ms and a month of heavy use holds thousands of calls; they are judged in parallel, and a repeated call is judged once. On a machine with 15,000 calls in the window a scan took about a minute and a half.
