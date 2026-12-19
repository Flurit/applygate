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
| 19 December 2026, probing candidate commands while weighing a bounty | A version manager switching which applygate runs (`mise use applygate@0.1.0`, `asdf set`, `asdf global`, `asdf local` or `asdf shell` with `applygate`), while `mise install applygate@0.1.0` was blocked. Low impact: the hook calls the binary by its absolute path, which these commands do not change | unreleased |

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

## Report it

Report a way past applygate privately, through [GitHub's private vulnerability reporting](https://github.com/Flurit/applygate/security/advisories/new), not in a public issue. [SECURITY.md](../SECURITY.md) says what to include and how soon to expect an answer. Once a fix is released, the finding is added to the first table on this page and to a GitHub security advisory, credited as you wish.

Ordinary work that applygate wrongly stops is not a security issue. Open a public issue for it, or add it as a scenario ([CONTRIBUTING.md](../CONTRIBUTING.md#adding-a-scenario)).
