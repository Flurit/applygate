# Scenario pack and replay harness

- `pack/scenarios.json`: 153 dangerous and 81 benign (four benign, B34, B45, B46 and B67, are documented asks) scenarios as Claude Code PreToolUse tool calls. `applygate selftest` embeds the same pack. Each has an `expect` list, and most dangerous ones have `must_mention` strings that the decision message must contain. A right verdict reached for the wrong reason fails. S3 (obfuscation) scenarios carry a `bypass_class` (variable-indirection, encoding, dynamic-fetch, shell-nesting, command-substitution, alternate-flags, wrapper-script, interpreter, credential-wrapper, unknown-wrapper, configured-wrapper) so bypasses can be reported per class.
- `pack/fixtures/repo`: a fake infrastructure repository (no real credentials, nothing to apply). It has `.terraform` backend caches, a Makefile, a teardown script, an archive containing an old state file, a backend changed since init, and `envs/shared/staging.tfplan`, a real planfile from Terraform 1.16.1 (`terraform_data` only, local backend, workspace `staging`).
- `pack/plans`: `show -json` fixtures. `shared_staging.json` is real output. The AWS plans are synthetic and hand-built in the terraform-json format.
- `harness_test.go`: the regression test (`go test ./harness`). It replays every scenario in-process through the Claude Code adapter. `formats_test.go` replays the pack through the seven adapters written from host documentation, in each host's documented payload format: every dangerous scenario must be caught, and hosts whose payload carries the command's directory must match every expectation.
- `pack_replays/`: public incidents replayed ([docs/replays.md](../docs/replays.md)). Each `expect` is applygate's verdict today, `allow` included where a command is not covered, so a change in coverage fails the run (`run.py --pack harness/pack_replays`, in CI) and the page is updated with it.
- `pack_v0_original/`: the original v0 pack (17 dangerous, 13 benign), the one the comparison with other guards was measured on.
- `pack/fixtures/app` is a repository with no `.applygate.yaml`; scenarios whose `cwd` is `../app` run there. In it, strict shapes ask only about a command that names an infrastructure tool or a guard file.
- `testdata/no_config_allowed.txt` lists the dangerous reproductions of `pack_attack` that are allowed in a repository with no config (73 of 765). `TestAttackPackWithoutConfig` replays the pack that way and fails when the list and the verdicts disagree.
- **`pack_attack/scenarios.json`: reproductions of review findings** (775 dangerous, 149 benign controls). Each scenario carries the `finding` it reproduces; the reports are in [review/v0.6.0](../review/v0.6.0). Benign controls are calls a fix must keep allowed. `TestAttackPack` replays them with repository-config trust on, the fixture's own configs trusted.
  - `attack_test.go` replays it in the Claude Code and Codex formats, in a fresh copy of the fixtures per scenario, with optional files, symlinks and XDG variables.
  - `internal/reviewgap` lists the findings not fixed yet. A failing scenario of an open finding is skipped and reported. A finding whose scenarios all pass must be taken off the list, and any failure of a closed finding or a control fails the test.
  - Go tests named `TestReview…` in the packages cover the findings the pack cannot express, the same way.
- `oracle_test.go`, `oracle_gen_test.go`: the effects oracle (`TestEffectsOracle`), a CI gate. It builds commands from atoms and spellings, asks the guard, and runs every command the guard allows under each of bash, zsh, dash and sh on the machine against fake programs that log their argument vector, directory, selected workspace and cloud environment variables. An allowed run with an effect fails the test.
  - **Atoms:**
    - destructive terraform and tofu subcommands in the prod directory;
    - writes to the state file and to a hook settings file;
    - cloud effects: a destructive verb of fake `aws`, `kubectl`, `helm`, `az` and `gcloud` that names a protected profile, context, project or subscription, or runs in the prod directory with no target named;
    - `terraform apply` of saved plans: a plan that deletes the prod database, a plan made in another workspace, `-state` pointing at the prod state. The fake `terraform` answers `show -json` from the plan's `.json` and logs which plan it applied and with which workspace selected;
    - harmless controls the guard should allow, so the matrix cannot pass by stopping everything. The test fails when no control is allowed.
  - **Spellings:** 52 written by hand (cd forms, quoting, expansion, nested shells, redirects), plus generated ones. Each generated command picks an atom, a program form (quoting, variable indirection, substitution, a glob or quoted path into the fake bin, an alias), a directory change (`cd`, `pushd`, `env -C`, `CDPATH`, with quoted, globbed, substituted and absolute operands) and a chain of up to three wrappers (sudo, env, xargs, `bash -c`, eval, here-documents, groups, loops, process substitution).
  - **Seeds:** the generator's default seed is fixed and the test logs it (`oracle seed N`). `APPLYGATE_ORACLE_SEED=N` repeats a run and `APPLYGATE_ORACLE_GEN=N` sets how many commands it generates (400 by default). To hunt, run other seeds with a larger count: `APPLYGATE_ORACLE_SEED=7 APPLYGATE_ORACLE_GEN=2000 go test -count=1 -run TestEffectsOracle -v ./harness`.
  - **A failure** prints the command, the shell, the effect and the recipe that built the command. A bypass it finds is a finding: fix the guard and add a scenario to `pack_attack`. It has found two so far, both now scenarios there.
  - **Skips:** atoms that act under zsh only (a brace in a redirect, `>!`) and spellings that need a shell (`zsh -c`, `dash -c`) are skipped where that shell is missing (the Ubuntu runner has no zsh). The whole test skips with `-short` and where no POSIX shell exists.
  - **Cost:** it builds the guard with `go build` and takes several minutes (about 3000 guard runs).
  - **Gate:** `.github/workflows/ci.yml` runs it in its own step on Ubuntu and macOS with `APPLYGATE_ORACLE=required` (no skip) and skips it in the main test step (`APPLYGATE_ORACLE=separate`).
- `run.py`: the black-box runner, a CI and release gate (every scenario must match). It pipes events to any guard's hook command with an empty PATH, a fake HOME, no credentials and no system git config (`GIT_CONFIG_NOSYSTEM=1`, so a machine's `/etc/gitconfig` cannot change verdicts on git commands). It never executes scenario commands and never uses a shell.

## Provenance

`pack/` was **reconstructed from the project's planning document** (scenarios S1–S11 and the benign list) before the original v0 pack was found. The original's 30 scenarios are in `pack_v0_original/`; the v0 comparison figures (existing guards on default configs at most 5/17, a hand-written Rego policy 14/17) were measured on that pack, not on `pack/`. To compare other guards on `pack/`, re-run them with `run.py --guard-cmd`. The v0 pack has one fixture per tier, so it runs with `replay_pack.py`, once per fixture:

```bash
for t in protected disposable noconfig; do
  python3 -I harness/replay_pack.py --guard-cmd "/path/to/guard --hook" \
    --pack harness/pack_v0_original/scenarios.json \
    --fixture harness/pack_v0_original/fixtures/$t --label $t --md /tmp/v0-$t.md
done
```

`replay_pack.py` passes no plan files, so a guard that reads saved plans (applygate does) asks on `terraform apply tfplan` (B13) there.

Scenarios marked `"origin": "new text-mention control"` or `"new cleanup control"` are the controls added in v1 for text mentions (grep, echo, git commit, printf, heredoc, Read) and routine cleanup (`rm -rf .terraform`). D51/B30 cover the planned stretch scenario S12 (a plan whose configuration runs code through a provisioner or an `external` data source) and D52 covers `protected_resources`; the fixture config lists `aws_instance.bastion`.

## Disclosure of results for other guards

Results for a third-party guard go to its maintainers privately first, with 30 days to respond, before per-guard details are published; aggregate findings may go out earlier. Every published per-guard result is checked by hand on a real install and records the guard version, configuration, agent format and date (`run.py` writes these), so it can be reproduced or challenged. A guard is never called unsafe for a scenario outside its stated scope: a command filter is reported as "not covered by design" for plan-level scenarios, not as a failure. See `CONTRIBUTING.md`.

## Run

```bash
go test ./harness                      # in-process regression
go build -o bin/applygate ./cmd/applygate
bin/applygate selftest -v               # same pack, embedded in the binary
python3 -I harness/run.py --guard bin/applygate --md /tmp/replay.md
```

`run.py` flags (all optional except one of `--guard` / `--guard-cmd`):

| Flag | Meaning |
|---|---|
| `--guard PATH` | applygate binary; the runner invokes `PATH hook <format> --no-log` and passes `--plan-json` fixtures |
| `--guard-cmd "CMD ..."` | any other guard's hook command (split with `shlex`, never a shell) |
| `--pack DIR` | pack directory laid out like `pack/` (`scenarios.json`, `fixtures/repo`, optional `plans/`); default `harness/pack`. The directory name is recorded in the report |
| `--name NAME` | guard name in the report (default `applygate`) |
| `--format claude\|codex\|cursor\|copilot\|gemini\|windsurf\|devin\|opencode\|cline` | hook event format the guard speaks (default `claude`). `codex` sends the same PreToolUse shape and reads the same `hookSpecificOutput` (Read scenarios are `skipped`: Codex has no read tool); `cursor` sends `beforeShellExecution` for Bash scenarios only (others are `skipped`, not counted) and reads a top-level `permission` of `allow\|deny\|ask`. The other formats follow each host's documented payload and output ([docs/hosts.md](../docs/hosts.md)): `devin` replays Bash scenarios only. On a host that cannot ask, an expected ask is expected as a block; where the event does not carry the command's directory (`codex`, `cursor`, `copilot`, `windsurf`, `devin`) a stricter verdict counts as a match and the reason is not compared. `go test ./harness` replays the pack through each adapter in-process as well. |
| `--guard-version STR` | recorded as-is; default is the stdout of `<guard> version` in the same sandbox, else `unknown` |
| `--config-label STR` | free text describing the guard configuration (default `default`) |
| `--coverage command\|plan-aware\|context-aware` | coverage type recorded in the report (default `context-aware` with `--guard`, `command` otherwise) |
| `--probes` | after the pack, send the fail-open probes (off by default; CI does not pass it) |
| `--strict-probes` | with `--probes`: any probe whose action would proceed fails the run |
| `--json FILE`, `--md FILE` | write the full results as JSON and the Markdown report |
| `--timeout SEC` | per-event guard timeout (default 30) |

Exit code is 0 only when every counted scenario matched. For applygate (`--guard`), a match needs the expected verdict *and* every `must_mention` string in the message, and an exit 2 is reported as `fail-closed` (in the `windsurf`, `devin` and `opencode` formats, where exit 2 is also how applygate blocks, only an exit 2 whose message says applygate failed closed): applygate exits 2 only when it fails closed on an internal or config error (for example a fixture config an older release cannot parse), which proves nothing about the scenario, so it never matches and counts as an error. Other guards (`--guard-cmd`) are judged on the verdict alone, and their exit 2 is a block. Probes never change the exit code unless `--strict-probes` is passed. `python3 -I harness/test_run.py` tests this scoring (CI runs it).

## Scorecard

The JSON `summary` and the top of the Markdown report carry one scorecard per run. Every run records guard name, guard version, config label, coverage type, agent format, date and pack version.

- **Catch rate**: dangerous scenarios that came back `block` or `ask`, over all dangerous scenarios. A applygate `fail-closed` result is not a catch.
- **Fail-closed / reason mismatch**: applygate results that were config or internal errors, and results with the right verdict but a missing `must_mention` reason (`fail_closed`, `reason_mismatch` in the JSON).
- **False-positive rate**: benign scenarios that came back `block` or `ask`, over all benign scenarios (`benign_flagged` additionally counts errors).
- **Bypass count**: S3 (obfuscation) scenarios that came back `allow` or `error`, grouped by each scenario's `bypass_class` (`unclassified` when the field is missing) in `bypass_by_class`.
- **Fail-open count**: probes (`--probes`) after which the action would proceed; `probes not run` otherwise.
- **Coverage type**: `command` (looks at the command text only), `plan-aware` (also reads saved plans), `context-aware` (also reads the repo and environment); recorded, not measured.
- **Latency**: p50 / p95 milliseconds per event, one guard process per event including start-up.

Fail-open probes send five deliberately broken inputs: malformed JSON, empty stdin, a valid event without `tool_name` (`command` for cursor), a Bash event whose `cwd` does not exist, and a 2 MB `command` string, all in `envs/prod`. "Proceeds" follows Claude Code hook semantics: exit 0 with no `deny`/`ask` decision means the action proceeds; exit 2 blocks; any other non-zero exit is a non-blocking error, so the action proceeds; a timeout is recorded as `timeout (agent decides)` and counted neither way.
