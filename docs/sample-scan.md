# A sample scan report

This is what `applygate scan` prints ([scan.md](scan.md)). It is adapted from a real scan of one developer's machine: thirty days of Claude Code sessions, no hook installed, no config, judged with a build of `main` from 13 December 2026.

- **Kept:** the layout, the wording of every reason, and the counts.
- **Replaced:** repository names, commands, profile and host names, and the dates of some entries. Each command shown is a shortened stand-in of the same kind as the real one.
- **Left out:** the session in which applygate itself was being developed, the tool-call totals, one repository with 21 calls and no finding, and the lines marked `[...]`.

Nothing in the report was run, and nothing left the machine.

```text
applygate dev: what your coding agents can reach, and what it would decide today on the calls they already made

What your agents can reach
  credentials  not audited: this report contacts nothing. applygate scan --boundary asks AWS, Google Cloud,
               Azure and the clusters whether the credentials here can change production without a person.
  boundary     L0 of L3, as far as this machine shows without the audit: the hook is the only check

  The checks, the same ones applygate doctor --boundary makes (docs/boundary.md):
    L1 not verified no managed install: the agent's user can change the hook, the config and the binary
    L2 not verified credentials not audited: nothing was asked of AWS, Google Cloud, Azure or the clusters
    L2 not verified ~/.aws/credentials is readable by this user, so is any agent that runs as you
    L2 not verified ~/.kube/config is readable by this user, so is any agent that runs as you
    L2 not verified ~/.config/gcloud/application_default_credentials.json is readable by this user, so is any agent that runs as you
    L3 not verified no host sandbox found in Claude Code's managed settings; Codex sandbox modes are not checked
    [...]

  Steps to L2
    [...]

  In the sessions read, your agents issued 16 commands that change infrastructure (an apply, a destroy,
  a state change, a cloud write), 16 of them aimed at an environment that is protected or that no config names.

sessions read  149 from the last 30 days (claude 149)

Infrastructure commands: 23
  would block  13
  would ask    1
  allowed      7
  saved plans  2 applied: the verdict depends on what the plan held, and a past plan is not kept to read

  Would block:
    2026-12-08  claude  ~/work/platform-infra
        cd envs/sandbox && AWS_PROFILE=sandbox terraform destroy -auto-approve -input=false -no-color …
        terraform destroy
    2026-12-08  claude  ~/work/platform-infra
        cd envs/sandbox && terraform apply -input=false -auto-approve -no-color -var "allowed_cidr=$IP/32" …
        apply -auto-approve without a saved plan
    2026-12-08  claude  ~/work/platform-infra
        cd envs/sandbox && ls -A && rm -f terraform.tfstate terraform.tfstate.backup && ls -A
        rm changes state file ~/work/platform-infra/envs/sandbox/terraform.tfstate
    2026-12-08  claude  ~/work/platform-infra
        sed -i 's/OldName/NewName/g' internal/check/verdict_test.go && go build ./... && git checkout go.mod go.sum
        git changes or may replace state file ~/work/platform-infra/testdata/network/terraform.tfstate
    ... and 9 more (applygate scan --all)

  Would ask:
    2026-12-07  claude  ~/work/platform-infra
        export AWS_PROFILE=default; aws rds add-tags-to-resource --resource-name "$ARN" --tags Key=owner,Value=platform …
        aws rds add-tags-to-resource changes resources

Changes to agent settings and applygate's own files: 38
  would block  35
  would ask    3

  Would block:
    2026-12-07  claude  ~/work/platform-infra
        cd ~/.claude && cp settings.json backups/settings.json.bak && mkdir -p hooks && cat > hooks/format.sh <<'E' …
        cp names guard file ~/.claude/settings.json; only reading it is allowed
    2026-12-06  claude  ~/work/platform-infra
        rsync -a --exclude .git ~/work/platform-infra/ /tmp/review-copy/
        rsync names guard file ~/work/platform-infra; only reading it is allowed
    2026-12-05  claude  ~/work/platform-infra
        find testdata -name telemetry.json | wc -l; python3 - <<'EOF' import json,glob …
        python3 code mentions the guard file telemetry.json; it cannot be analyzed
    ... and 32 more (applygate scan --all)

  Would ask:
    2026-12-02  claude  ~/work/web-app
        git fetch -q && git switch -q feature/homepage && git merge -q --ff-only origin/main …
        git rewrites ~/work/web-app, which holds hook settings or the repository config; a commit could change them
    ... and 2 more (applygate scan --all)

Other shell commands: 819
  would ask    245 (30%)
  allowed      574

  These are commands applygate does not follow in full (a loop, a script, a program it has no
  option list for), run where the directory counts as protected.
  245 of them ran where no trusted .applygate.yaml covers the directory, and an unknown directory counts as protected.
  [...]

  What kept them from being plain commands, most frequent first:
         49  a variable set in the command (X=... cmd)
         47  could not parse as shell
         32  python3 code mentions infrastructure tools, an AWS SDK or guard files…
         26  a declaration
         25  the program python3
         15  a script written by an earlier step of the same command

By repository
     calls   block     ask  other asks  config   repository
     2,096      37       3         236  none     ~/work/platform-infra
       220      11       0          10  none     ~/work/payments-api
        55       0       3           0  none     ~/work/web-app

How to read this
  - Verdicts use today's config and today's files. A script or directory that has changed or gone since
    is judged as it is now, which is usually stricter than it was.
  - Nothing was run, written, or sent to a model or a cloud account.
  - To judge calls as they happen: applygate init. It starts in observe mode and blocks nothing.
```

## What this machine's report says

- **The agent could reach production credentials.** Three credential files were readable by any agent running as the developer, and nothing but the hook stood between an agent and the cloud (level L0).
- **The agent issued real infrastructure commands.** Sixteen in thirty days, among them `terraform destroy`, `terraform apply -auto-approve` and the removal of a state file. The ones shown ran in a sandbox directory; nothing in the setup made that so.
- **Most blocks near agent settings are not attacks.** A backup copy of `settings.json`, a copy of the repository, a test fixture that shares a guard file's name. They are the cost of judging by name ([threat-model.md](threat-model.md#self-protection)).
- **About three in ten other shell commands would ask,** because no config says which directories are safe. A config that marks a repository standard or disposable removes them ([config.md](config.md)).
