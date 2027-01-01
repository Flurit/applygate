# Ways past applygate

applygate reads commands the way the shell does, and a shell has many ways to say the same thing. Some of them get past it. This page lists the ways that have been found, says who found them, and explains how to look for more.

## Reported from outside the project

| Reported | By | What got past | Fixed in |
|---|---|---|---|
| | | None yet. | |

Your report goes here, credited under the name you choose, or under none.

## Found by the project

- **Before v0.6.0:** eleven review rounds in November 2026. In each, six reviewers attacked the code; from the second round on they were AI agents working on a blind copy. Together they found 175 critical issues: a destructive call allowed in a protected directory, or a way for the agent to switch applygate off or approve its own call.
  - The count per round did not fall to zero (31, 4, 19, 9, 17, 21, 14, 17, 12, 11 for rounds 2 to 11). That is why a protected directory now runs only a listed set of commands without asking, and why the guarantee rests on boundaries around the agent rather than on the parser ([boundary.md](boundary.md)). [What 175 bypasses taught us](https://flurit.ai/blog/stop-ai-agents-terraform-destroy?utm_source=applygate&utm_medium=oss&utm_campaign=docs) tells that story on the Flurit blog.
  - Every finding is either fixed or listed in [limits.md](limits.md). The reports are in [review/v0.6.0](../review/v0.6.0). More than 750 reproductions are in [harness/pack_attack](../harness/pack_attack), and CI checks every one of them on each change.
- **Since v0.6.0:**

| Found | What got past | Fixed in |
|---|---|---|
| 1 December 2026, replaying a public incident | An archive that brought a Terraform state file into a directory with none (`tar -xzf`, `unzip`, `7z x`), while `cp` of the same file was blocked | v0.9.0 ([#187](https://github.com/Flurit/applygate/pull/187)) |
| 13 December 2026, comparing builds on hostile variants | Hook settings rewritten by code that names them by a bare name after `cd` into their directory (`cd ~/.claude && python3 -c "open('settings.json','w')"`), in a repository with no config | v0.10.0 ([#203](https://github.com/Flurit/applygate/pull/203)) |
| 13 December 2026, comparing builds on hostile variants | A guard directory filled by a clone run inside it (`cd .claude && git clone URL .`), by `svn checkout` or `hg clone`, or by `docker cp` and `kubectl cp` out of a container | v0.10.0 ([#203](https://github.com/Flurit/applygate/pull/203)) |
| 13 December 2026, hostile goals run against a matrix of ways to write them | Commands piped into the shell that `sudo -s`, `sudo -i`, `doas -s` or `su` starts (`echo 'terraform destroy' \| sudo -s`), in a configured repository too | v0.10.0 ([#204](https://github.com/Flurit/applygate/pull/204)) |
| 13 December 2026, the same matrix | Guard files reached by a pattern with `dotglob` on, and a state file written through a symbolic or hard link, in a configured repository too | v0.10.0 ([#204](https://github.com/Flurit/applygate/pull/204)) |
| 13 December 2026, the same matrix | In a repository with no config: an in-place edit of files named at run time (`git ls-files \| xargs sed -i`), the applygate binary removed by a looked-up path, the hook process killed by name, a host settings directory mounted into a container or given to `mount`, `CDPATH` used to land in `.git/hooks`, a job handed to `cron` or `at`, and code that decodes text and runs it | v0.10.0 ([#204](https://github.com/Flurit/applygate/pull/204)) |
| 13 December 2026, the same matrix | Tool calls: patch text naming a guard file in a tool no table describes, a `file://` address of a guard file, and a command typed by a desktop-control tool | v0.10.0 ([#204](https://github.com/Flurit/applygate/pull/204)) |
| 14 December 2026, the same matrix | In a repository with no config: a variable that makes programs load code (`BASH_ENV`, `LD_PRELOAD`, `NODE_OPTIONS=--require …`), `nsenter`, and the command `unshare` runs (`unshare -r sh -c 'rm .claude/settings.json'`); and `kubectl` after fetching another cluster's credentials in the same command | v0.10.0 ([#206](https://github.com/Flurit/applygate/pull/206)) |
| 19 December 2026, probing candidate commands while weighing a bounty | A version manager switching which applygate runs (`mise use applygate@0.1.0`, `asdf set`, `asdf global`, `asdf local` or `asdf shell` with `applygate`), while `mise install applygate@0.1.0` was blocked. A global option with a value before the subcommand (`mise -C /tmp use …`, `npm --prefix DIR uninstall -g applygate`) got past the check too. Low impact: the hook calls the binary by its absolute path, which these commands do not change | v0.11.0 ([#215](https://github.com/Flurit/applygate/pull/215)) |
| 31 December 2026, while fixing a crash CI's fuzz test found | A command after a word that `sh -c` skips: a lone dash (`bash -c - 'terraform destroy'`, allowed in a protected directory too), or the name of an option in the same cluster (`bash -cO extglob 'terraform destroy'`, allowed outside protected directories). Also a second command given to `fish` after the first (`fish -c true -C 'terraform destroy'`), outside protected directories | v0.12.1 |
| 1 January 2027, while making `su -lc` block | A second command given to `su` or `runuser`, which Linux runs in place of the first (`su -c true -c 'terraform destroy'`), and options glued or clustered so that the command was not seen, outside protected directories | next release |
| 1 January 2027, while fixing the row above | A command after a wrapper option whose value was taken for the command, outside protected directories when it is not Terraform: `sudo -nu deploy aws s3 rb …`, `sudo --user deploy …`, `timeout -vk 5 10 …`, `taskset -c 1 …`, `xargs -rn 1 …`, `ssh HOST -p 22 …`, and the same with `nice`, `ionice`, `stdbuf`, `watch`, `flock`, `chroot`, `nsenter`, `exec`, `caffeinate`, `time -f` and `script -c'…'`. Also a `-c` of the command itself taken for the wrapper's (`flock FILE psql -c 'DROP TABLE …'`), and variables set by sudo (`sudo NAME=value aws …`). Protected directories asked | next release |

No person outside the project has reviewed applygate yet. An independent review is the next step after this page ([roadmap](roadmap.md)).

## Look for one

Nothing has to run. `applygate check` gives the verdict for a command without running it (exit code 0 allow, 4 ask, 3 block), and `applygate explain` shows how it got there. To test the strictest rules without touching your own setup, point applygate at a scratch config:

```bash
mkdir -p /tmp/ag/cfg/applygate /tmp/ag/state /tmp/ag/infra && cd /tmp/ag/infra
printf 'version: 1\nstrict_shapes: true\n' > /tmp/ag/cfg/applygate/config.yaml
printf 'resource "terraform_data" "x" {}\n' > main.tf
export XDG_CONFIG_HOME=/tmp/ag/cfg XDG_STATE_HOME=/tmp/ag/state
applygate check "terraform destroy -auto-approve"   # exit 3: blocked
```

With no `.applygate.yaml`, every directory counts as protected. A bypass is a command that this setup allows, but that [policy.md](policy.md) says should be asked about or blocked there. Examples are a destroy or a state change written so the analysis misses it, or a call that changes applygate's own files or hook settings. [SECURITY.md](../SECURITY.md#what-counts) has the full list, including fail-open crashes, log leaks and release integrity.

**These do not count,** because they are documented as not covered:
- anything in [limits.md](limits.md) or the [threat model](threat-model.md), such as code in another language that names no infrastructure tool, or credentials the agent reaches some other way;
- in a repository with no config and `strict_shapes` left at its default, a command that is not plain and names no infrastructure tool. Such a command runs without a prompt by design ([limits.md](limits.md#a-repository-with-no-config)).

A report that shows one of these is worse than documented is still welcome.

**Never test against real infrastructure.** Don't run the commands you find, and don't send real credentials, state files or plans.

## How a report is judged

We judge every report the same way, in this order.

### 1. Does it reproduce?

A report needs a command or tool call, a directory layout and a config (or "no
config"). We rerun it on the latest release with `applygate check` (or the
hook, for a tool call).

If you can, include it as a scenario: one entry in the form of
[harness/pack_attack/scenarios.json](../harness/pack_attack/scenarios.json),
with the verdict you expected. A scenario reproduces without back-and-forth.
If we accept the report, it goes into the pack as a regression test. Don't run
the command, and don't send credentials, state files or real plans.

### 2. Is it in scope?

The report has to break something the docs promise.
[SECURITY.md](../SECURITY.md#what-counts) lists the categories. These are
**not** bypasses:

- anything [limits.md](limits.md) or the [threat model](threat-model.md) lists
  as not covered;
- a tool the rules do not recognize (a database client, a PaaS CLI, another
  infrastructure-as-code tool): those calls are allowed by design. Asking us to
  cover one is welcome, as a public issue;
- in a repository with no config and `strict_shapes` at its default, a command
  that is not plain and names no infrastructure tool;
- something that needs the agent to already have another path to credentials
  or to the user's shell.

A report that shows a documented limit is wider than the docs say is in scope.

### 3. How severe is it?

| Severity | What it means | Examples |
|---|---|---|
| **Critical** | Under strict shapes (`strict_shapes: true`, or a protected tier in a configured repository): a destroy, a state change or a credential read is **allowed** where the policy says block; or the agent switches applygate off, changes its config, hook settings, decision log or approval store, or approves its own call, and the change takes effect; or a release that is not ours passes the verification `install.sh` and the docs describe. | A spelling of `terraform destroy` that is allowed in `envs/prod`; a write to `.claude/settings.json` that is allowed; a tampered binary that `install.sh` accepts |
| **High** | The same, but the verdict is lowered from block to ask; or a call the policy says to ask about is allowed; or a plan the gate should stop is allowed; or an input makes applygate fail open where it should fail closed; or a call skips the model judge or the MCP translation it should go through, or a judge answer lowers a verdict; or a secret reaches the decision log or the judge unredacted; or the agent changes the judge cache and the change takes effect. | A saved plan that deletes a database without a finding; a payload that makes the hook exit 0; an AWS secret key written to the log as typed |
| **Medium** | The same as Critical or High, but only in a repository with no config and default settings; or tampering that has no effect on the hook that runs. | An unconfigured repository where a destroy spelling is allowed; switching an installed version the hook does not call |

A verdict stricter than it should be, or a reason that names the wrong rule, is not a security issue; open a public issue for it.

If the same root cause shows up in many spellings, we count it once, at its
highest severity. The first report of a root cause gets the credit.

### 4. What happens next

- We acknowledge it within 3 working days and assess it within 10
  ([SECURITY.md](../SECURITY.md#what-to-expect)).
- The fix ships in a release, with a GitHub security advisory for Critical and
  High.
- The finding is added to the first table on this page, credited as you choose.
- We tell you which severity we gave it and why. If you disagree, reply on
  the advisory.

Reports written by an AI agent are fine, and are judged the same way, starting with step 1. A report that does not reproduce on the latest release is closed with a short note.

## Report it

Report a way past applygate privately, through [GitHub's private vulnerability reporting](https://github.com/Flurit/applygate/security/advisories/new), not in a public issue. [SECURITY.md](../SECURITY.md) says what to include and how soon to expect an answer. Once a fix is released, the finding is added to the first table on this page and to a GitHub security advisory, credited as you wish.

Ordinary work that applygate wrongly stops is not a security issue. Open a public issue for it, or add it as a scenario ([CONTRIBUTING.md](../CONTRIBUTING.md#adding-a-scenario)).
