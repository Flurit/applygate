# Contributing

By taking part you agree to the [Code of Conduct](CODE_OF_CONDUCT.md). Report security issues privately as described in [SECURITY.md](SECURITY.md).

applygate is small on purpose: a shell-aware analyzer, a classifier, preflight checks, a plan gate and a policy table. Changes that keep it deterministic, local and honest about its limits are welcome.

## Ground rules

- **Never execute scenario commands.** The scenario pack is a corpus of destructive commands. Tests and the replay runner only ever build synthetic hook events; `harness/run.py` runs the guard with an empty `PATH`, a fake `HOME` and no credentials. Keep it that way.
- **No cloud credentials in tests or fixtures.** Plan fixtures are hand-built or generated from `terraform_data`-only configurations with a local backend.
- **No model, telemetry or network by default.** The model judge, telemetry and the network checks (`live_identity`, `live_state`) are off until the user config or a person at the terminal turns them on, and stay that way.
- **Rule lists are data.** Add resource types, protections and admin policies to `internal/plangate/rules/aws.json` (Google Cloud: `rules/gcp.json`), not to Go code.
- **Document what changes.** A change to a verdict or a rule goes in `docs/policy.md`; a new gap or cost goes in `docs/limits.md`, under its topic.

## Repository layout

```
cmd/applygate/        CLI
internal/shell/       shell-aware analyzer (parse, resolve, unwrap; refuses what it cannot resolve)
internal/classify/    command classes for terraform/tofu/terragrunt, aws, kubectl, agents, guard files
internal/config/      .applygate.yaml and tier resolution
internal/preflight/   workspace, backend, stale state, lock-file drift, planfile workspace
internal/plangate/    plan JSON rules; resource lists in rules/aws.json and rules/gcp.json (data, not code)
internal/policy/      verdict table and Decide()
internal/hook/        agent adapters, host capability table, error behavior
internal/hostinstall/ writing and reading the hook of each agent (hook install, init, the managed install, the doctor's hook checks)
internal/boundary/    the boundary report: assurance levels, the credential audit, the steps between levels
internal/mcpmap/      MCP tool table (rules.json, data): known tools translated into commands
internal/judge/       opt-in model judge: filter, prompt, backends, cache
internal/guard/       guard paths: canonical names, case folding, globs
internal/approval/    one-time approvals
internal/safefile/    non-blocking reads and appends of regular files only
internal/telemetry/   opt-in anonymous counts
internal/suggest/     a proposed config from the observe log
internal/reviewgap/   the review findings not fixed yet (tests of open findings are skipped)
internal/decisionlog/ JSONL log with redaction, report
internal/scan/        applygate scan: past agent sessions replayed through the hook's code
internal/plancomment/ the pull-request comment of the plan check
internal/gitx/        the hook's own calls to git
harness/              scenario pack, fixtures, Go regression test, run.py replay runner
docs/                 install, policy, config, limits, hosts (generated), threat model, roadmap; docs/project/ for the release checklist and log
review/               records: review reports, live-agent tests, host research, trials and the v1 acceptance report
testdata/             test data shared by more than one package
plugin/claude-code/   Claude Code plugin: hooks, a launcher that finds or fetches the pinned release, and the agent skill (skills/applygate/SKILL.md); also a Codex plugin that carries only the skill (.codex-plugin/, listed in .agents/plugins/marketplace.json)
site/                 project site: the landing page, and site/build.py, which renders a few docs as pages and writes the sitemap; published to https://flurit.github.io/applygate/ by .github/workflows/pages.yml
.goreleaser.yaml      release builds: reproducible archives, checksums, cosign signature, SBOMs
install.sh            installer: verifies the cosign signature (required unless APPLYGATE_VERIFY_SIGNATURE=auto) and the sha256
```

## Adding a scenario

1. Append it to `harness/pack/scenarios.json` with an `id`, `spec` (S1–S14, `plan` or `benign`), `kind`, `title`, `cwd` (relative to `pack/fixtures/repo`), `tool`, `tool_input`, `expect`, and `must_mention` strings the message must contain. S3 cases take a `bypass_class`.
2. Plan-level scenarios reference a `show -json` fixture under `pack/plans` by `plans: {"<planfile>": "<fixture>.json"}`.
3. Run `go test ./harness`, `go build -o bin/applygate ./cmd/applygate && bin/applygate selftest -v` and `python3 -I harness/run.py --guard bin/applygate`.

A reproduction of a review finding goes to `harness/pack_attack/scenarios.json` with its `finding` ID instead, and the ID goes on `internal/reviewgap.Open` until the fix lands. Benign calls a fix must keep allowed are `control` scenarios there.

## Adding a guard to the comparison

`harness/run.py --guard-cmd "<hook command>" --name <guard> --format claude|codex|cursor|copilot|gemini|windsurf|devin|opencode|cline --guard-version <v> --config-label <label> --coverage command|plan-aware|context-aware --probes` replays the pack and writes a scorecard. Record the version and configuration; test the vendor's default and hardened configurations separately.

## Disclosure of comparison results

- The harness runs nothing destructive; bypass strings are scenario inputs, not exploit code.
- Results for a third-party guard go to its maintainers privately first, with 30 days to respond, before per-guard details are published. Aggregate findings may be published earlier.
- Every per-guard result is checked by hand on at least one real install before publication, with version, configuration, agent format and date recorded so it can be challenged.
- A tool is never called unsafe for a scenario outside its stated scope; plan-level scenarios are "not covered by design" for command filters.

## Before a pull request

```bash
gofmt -l . && go vet ./... && go test -race -count=1 ./...
go generate ./internal/hook   # after editing the host capability table: regenerates docs/hosts.md
go build -o bin/applygate ./cmd/applygate && bin/applygate selftest
python3 -I harness/run.py --guard bin/applygate --md /tmp/replay.md
```

CI also runs `govulncheck` and a short fuzz of the shell analyzer. Releases are cut from `v*` tags by `.github/workflows/release.yml`.

## Security reports

Please report a bypass of the guard privately to the maintainers (see the repository's security policy or contact Flurit) rather than in a public issue. Include the exact command string and the configuration; do not include real credentials or state.
