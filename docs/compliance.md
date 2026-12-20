# applygate and audit controls

When AI coding agents can reach infrastructure, auditors ask what stops an agent from changing production unreviewed, and how you would show it. This page maps what applygate produces to the change-management and access controls of SOC 2 and ISO/IEC 27001:2022, and says how much each output is worth as evidence.

**This is not audit advice.** applygate does not make a system compliant, and no control is met by installing a tool. Whether something counts as evidence is your auditor's call. Use this page as a starting point for that conversation, and check the control wording against the standards themselves: the control names here come from ISO/IEC 27001:2022 Annex A and the AICPA 2017 Trust Services Criteria (revised points of focus, 2022). The AICPA's exposure draft of 2027 criteria (October 2026) renumbers the criteria, including every SOC 2 criterion used here: by published summaries of it, change management becomes a new CC7, split in three, access moves from CC6 to CC5, and system operations from CC7 to CC6. The mapping below uses today's numbering; check the final text before you rely on a number.

## What applygate gives you, by strength

| Output | Where it is kept | Worth as evidence |
|---|---|---|
| [The plan check in CI](ci.md): every saved plan is judged before apply, the job fails on a block, and the verdict and findings are written to the job summary and (with `comment: true`) to the pull request | Your CI system's run history and the pull request | **Strong.** It runs on every change, outside the agent's machine, and its record sits next to the change and its approval |
| [Environment tiers](config.md) in a reviewed `.applygate.yaml`: which directories, workspaces and backends are protected | The repository, under version control and review | **Medium.** The rules are documented and their changes reviewed. They decide verdicts; they do not record them |
| [The credential audit](credentials.md) (`applygate doctor --creds`, `scan --boundary`): can the agent's credentials change production without a person? | The output of a run, which you keep yourself | **Medium, at one point in time.** It shows a state on one machine when it ran, from a sample of destructive actions; it is not continuous monitoring |
| [A managed install](managed.md): a root-owned hook that the agent's user cannot change or switch off in Claude Code | The machine's configuration | **Medium.** It is designed so the agent's user cannot change or remove the control; [managed.md](managed.md) says what has been tested so far. It covers Claude Code on macOS and Linux |
| [The hook's decision log](config.md): each judged tool call with time, agent, session, directory, command (secrets redacted), verdict and mode | `~/.local/state/applygate/decisions.jsonl` on each developer's machine, rotated at 64 MiB | **Weak, supporting only.** It is local, it belongs to the user the agent runs as, and it is not tamper-evident or collected centrally. [managed.md](managed.md) says to treat it as a record, not evidence |

## The controls

### Change management: SOC 2 CC8.1, ISO 27001 A.8.32

These controls ask that changes to systems are authorised, tested, approved and recorded before they are made, whoever or whatever writes them. Auditors so far treat a change an agent writes like any other: what matters is that it went through the same process.

- **What applygate adds.** The [plan check](ci.md) is a test step in that process: before apply, it judges what the plan would do (destroyed or replaced databases, removed protection, IAM wildcards, exposure) against the rules for the environment. On a block the job fails, so the apply step does not run unless a person changes the plan or the process. The pull request comment and the job summary are the record. [A reviewed apply](ci.md#a-reviewed-apply) shows the pattern for a protected environment: a read-only plan job, a reviewer, and a separate role that applies.
- **What it adds on the agent's machine.** The hook stops an agent from applying or destroying in a protected environment directly, outside the pipeline. That keeps changes on the reviewed path. The record of it is the weak local log above, so for an audit the evidence is the pipeline and the credentials, not the hook.
- **What it does not do.** It does not approve changes, open tickets or record who approved. A block is a rule for a tier, not a review. It also does not record which agent wrote the code in a commit: the attribution question auditors raise about AI-written changes stays with your source control and agent settings.

### Separation of environments: ISO 27001 A.8.31

applygate's tiers are a written statement of which environments are production. The same tiers drive both the hook and the plan check, so an agent working in a development directory is treated differently from one in a production directory. That supports the control's intent. The separation itself (accounts, networks, credentials) is still yours to build.

### Access: SOC 2 CC6.1 and CC6.3, ISO 27001 A.5.15 and A.8.2

These controls ask that access follows least privilege, and that privileged access is limited and controlled.

- **What applygate adds.** The [credential audit](credentials.md) asks AWS, Google Cloud, Azure and your clusters, read-only, whether the credentials on a machine can delete or replace production resources without MFA or a person. It reports which can, and [boundary.md](boundary.md) gives the steps to a read-only role for the agent. A run's output is evidence that you checked, at that time, on that machine.
- **What it does not do.** It does not grant or remove access, and it does not watch for changes after the run. It covers the credentials it can find on the machine. A token in a file, a database password or a PaaS token (Railway, Fly, Heroku) is not audited.

### Configuration of the control itself: ISO 27001 A.8.9

A [managed install](managed.md) puts the hook, its config and its binary under root, and with `--exclusive` Claude Code runs only managed hooks. `applygate doctor` checks the install. That gives a defined, approved configuration, designed so the agent's user cannot change it; [managed.md](managed.md) says what has been tested. Without it, the hook protects itself on a best-effort basis, which an auditor should not count on.

### Logging and monitoring: SOC 2 CC7.2, ISO 27001 A.8.15 and A.8.16

The decision log records every call the hook judged, with secrets redacted. It is useful to the person who reads it, and `applygate report` summarises it. It is **not** a log an auditor should rely on:

- it is on each developer's machine, in a directory the agent's user owns, so an agent that gets around the hook could change it;
- it is rotated at 64 MiB and not retained anywhere else;
- applygate does not send it anywhere. [Telemetry](telemetry.md), if turned on, sends counts only.

If you need a central record of what agents did, ship the file to your log platform yourself, as a copy the developer cannot change, and treat it as supporting detail next to the CI record. For a team-wide picture without collecting logs, [`scan --merge`](scan.md#for-a-team) adds up counts-only summaries from each machine.

## A short answer for an auditor

> Changes to infrastructure go through pull requests. Before apply, the plan is checked by applygate against written rules for each environment. A plan that would destroy or replace production databases, remove protection or open access fails the job, and the result is on the pull request. Coding agents run with a hook that blocks direct applies and destroys in production; it is installed under root where we require it. The agents' credentials are audited for whether they can change production without MFA, and the agent's role is read-only there.

Use only the sentences that are true for your setup.
