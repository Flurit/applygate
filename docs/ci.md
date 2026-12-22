# applygate in CI and in Terragrunt

The same verdict the agent hooks produce is available to a pipeline and to a
Terragrunt unit through `applygate plan-check`: it reads the JSON of a saved
plan (`terraform show -json tfplan`), applies the plan-gate rules for a tier,
and exits 0 for allow, 4 for ask, 3 for block and 2 on an error. Nothing runs
`terraform apply`; the gate sits between the plan a pipeline already makes and
the apply it is about to run. Two of the three public Terraform incidents that
destroyed production ran through CI with a plan that had gone stale or carried
destroys nobody read, so this is where a plan-content check earns its place.
How it sits next to Sentinel, OPA and approvals: [where-it-fits.md](where-it-fits.md).

What `plan-check` judges: destroyed or replaced stateful resources, removed
protection (deletion protection, final snapshot, `force_destroy`, versioning),
internet exposure, IAM wildcards, changes to the state backend, destroys above
`plan_gate.max_destroy`, `protected_resources`, and `plan_gate.scope`. What it
does not judge: the workspace recorded in the binary planfile (Terraform 1.15
and later refuse that mismatch themselves) and local state freshness, which
are preflight checks in the hook path. Rules and tiers come from the
repository's `.applygate.yaml` as everywhere else, and the tier from the same
signals the hook reads: the path, the selected workspace and the backend. A
replace is judged like a destroy, as in the hook, unless every replace in
the plan is a routine one ([policy.md](policy.md), step 6): such a plan exits 0
in a standard tier, where it exited 4 before, and still exits 3 in a protected
one. A runner has no trust store,
so the repository config is not read and every directory is judged protected,
and `plan-check` says so; pass `--trust-config` (the Action's `trust-config:
true`) to read the checked-out config. On pull requests from forks that config
is the contributor's. Pass `--tier protected`,
`standard` or `disposable` to override; any other value is an error (exit 2),
and so is JSON that is not a plan, such as state JSON.

## GitHub Actions

The repository ships a composite action. Make the plan, then judge it before
the apply step (for a protected environment with a reviewer and separate roles, see [A reviewed apply](#a-reviewed-apply)):

```yaml
jobs:
  apply:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: hashicorp/setup-terraform@v3
      - run: terraform init -input=false && terraform plan -input=false -out=tfplan
        working-directory: envs/prod
      - uses: Flurit/applygate@v0.11.1
        id: gate
        with:
          plan: tfplan
          working-directory: envs/prod   # tier resolves from .applygate.yaml; or set tier: protected
          fail-on: block                 # block (default), ask, or never
      - run: terraform apply -input=false tfplan
        working-directory: envs/prod
```

The action installs the pinned release through `install.sh` with the cosign
signature required, runs `terraform show -json` on the planfile (or takes
plan JSON directly), and writes the verdict and findings to the job summary.
Outputs: `verdict` (allow, ask, block), `exit-code` (0, 4, 3; 2 on error) and
`summary` (the text). `fail-on: ask` makes a standard-tier ask fail the job,
which is the right setting for a protected environment whose applies need a
second pair of eyes; `fail-on: never` turns the step into a report, useful
while a team is still tuning its config. An error (unreadable plan, config
error, missing binary) always fails the job: the gate fails closed.

Inputs: `plan` (required), `tier`, `fail-on`, `working-directory`, `comment` and `comment-key` ([below](#a-comment-on-the-pull-request)),
`terraform` (`tofu` for OpenTofu), `trust-config` (read the repository's
`.applygate.yaml`, default false), `version` (a release tag such as v0.11.1;
anything else is an error), and `binary` to skip the download and
use a binary already on the runner. The release is installed with the
`install.sh` that comes with the action, at the ref your workflow pins, and its
signature is required. Pin the action by commit SHA to fix both.
`.github/workflows/action-check.yml` in this repository exercises the action
on every push against two real AWS-provider plans.

Which release it installs: the default of `version` in the `action.yml` your
workflow pins. From v0.6.2 on, that is the release the
action is tagged at. The action at the v0.6.0 and v0.6.1 tags installs the
release before it (v0.5.0 and v0.6.0); set `version` there to choose. For
v0.6.1 the two judge a plan the same way.

## A reviewed apply

The single job above plans, judges and applies in one run with one set of credentials. [examples/github-actions/reviewed-apply.yml](../examples/github-actions/reviewed-apply.yml) is the fuller form for a protected environment, on GitHub Actions with Terraform or OpenTofu and AWS through OIDC. It is a template to read and adapt, and [limits.md](limits.md#the-boundary-examples) says how far it has been checked.

- **Pull request:** the `plan` job assumes a read-only role, plans with `-lock=false`, judges the plan with `fail-on: never` and comments the verdict beside the diff.
- **Push to main:** the same job plans again and uploads the plan for one day, with its hash as a job output. The `apply` job then waits at the `production` environment. After a reviewer approves, it checks the hash, judges the plan again with `fail-on: ask` as a protected tier, and runs `terraform apply tfplan`. Terraform refuses a saved plan if the state has changed since it was made.
- **Two roles, each trusted by OIDC:** the plan role ([aws-plan-oidc-trust.json](../examples/boundary/aws-plan-oidc-trust.json)) for pull requests and the main branch, with the read-only policy of [credentials.md](credentials.md); and the apply role ([aws-apply-oidc-trust.json](../examples/boundary/aws-apply-oidc-trust.json)), trusted only for one repository's `production` environment. Neither is trusted for anything else.

What you set in GitHub, because the file cannot:

- the `production` environment, with required reviewers, and "prevent self-review" if one person opens and approves;
- the environment's deployment branches, limited to `main`, so a job on another branch cannot reach the apply role;
- branch protection on `main`, and a code-owner rule for `.github/workflows`;
- the repository variables `AWS_PLAN_ROLE_ARN`, `AWS_APPLY_ROLE_ARN` and `AWS_REGION`.

What it does not do:

- **It does not make a person read the plan.** A reviewer approves a job. The verdict from `plan-check` is the short answer they are given.
- **applygate does not see any of it.** Not this file, the reviewer rule, branch protection or the trust policies. In `doctor --boundary` these stay attested, not checked: `ci_apply` (applies run only here, with a role the agent cannot assume), and optionally `oidc_pinned` and `branch_protection` ([boundary.md](boundary.md)).
- **Whoever can push a branch can run code in the plan job.** A pull request runs its own copy of the workflow, and `terraform plan` runs providers and data sources, so the plan role's credentials are in reach of any branch writer. That is why the plan role is read-only, and why the read-only role can read the Terraform state, which holds secrets in plain text ([credentials.md](credentials.md)).
- **An agent that can edit the workflow and merge can change this pipeline.** Branch protection and a code-owner rule are what stop that.
- **The pipeline is itself a holder of production credentials.** It moves the apply role out of the agent's reach. It does not make it harmless.
- **A saved plan can hold secret values in plain text.** The artifact lives one day and is readable by anyone who can read the repository's runs.
- **The `sub` claim can differ.** GitHub documents another form for repositories created after 2026-07-15 or set to immutable subject claims: check the `sub` your repository sends before pinning.

## GitLab CI

A `.gitlab-ci.yml` with three jobs: `plan` makes the plan, `gate` judges it, and `apply` runs it on the default branch once someone starts it.

```yaml
variables:
  TF_DIR: envs/prod
  APPLYGATE_VERSION: v0.11.1

stages: [plan, gate, apply]

plan:
  stage: plan
  image:
    name: hashicorp/terraform:1.17
    entrypoint: [""]
  script:
    - cd "$TF_DIR"
    - terraform init -input=false
    - terraform plan -input=false -out=tfplan
    - terraform show -json tfplan > tfplan.json
  artifacts:
    paths:
      - $TF_DIR/tfplan
      - $TF_DIR/tfplan.json
      - $TF_DIR/.terraform.lock.hcl
    expire_in: 1 day

gate:
  stage: gate
  image: alpine:3.25
  needs: [plan]
  script:
    - apk add --no-cache curl cosign
    - curl -fsSL "https://raw.githubusercontent.com/Flurit/applygate/$APPLYGATE_VERSION/install.sh"
      | APPLYGATE_VERIFY_SIGNATURE=require APPLYGATE_INSTALL_DIR=/usr/local/bin sh
    - applygate plan-check --cwd "$TF_DIR" "$TF_DIR/tfplan.json"
  allow_failure:
    exit_codes: [4]   # ask: passes with a warning; block (3) and errors (2) fail

apply:
  stage: apply
  image:
    name: hashicorp/terraform:1.17
    entrypoint: [""]
  needs: [plan, gate]
  environment: production
  rules:
    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
      when: manual
  script:
    - cd "$TF_DIR"
    - terraform init -input=false
    - terraform apply -input=false tfplan
```

- **The verdict.** `gate` exits 0 for allow, 4 for ask and 3 for block. An ask shows as a passed job with a warning, and its log lists what to read before starting `apply`. A block or an error fails `gate` and the pipeline, and `apply` cannot be started.
- **The apply waits for a person** on every verdict. For applies that run unattended, remove `when: manual` and `allow_failure`: then only an allow reaches `apply`, and an ask fails the pipeline as a block does.
- **The tier.** A runner has no trust store, so `plan-check` judges every directory protected and says so. Add `--trust-config` to read the checked-out `.applygate.yaml`, or `--tier standard` to set it. A merge request from a fork runs its pipeline with the fork's copy of that config.
- **The install** takes `install.sh` and the release from the same tag, with the cosign signature required; Alpine's `cosign` package provides the check. Pin both with `APPLYGATE_VERSION`.
- **Who can start `apply`:** anyone who can run a manual job on the default branch, unless `production` is a protected environment, which limits it to named people or roles. Keep the apply credentials in variables that are protected and scoped to that environment, so the `plan` job and merge-request pipelines cannot read them.
- **The plan artifact** can hold secret values in plain text, and anyone who can read the project's jobs can download it for a day. Terraform refuses the saved plan if the state has changed since it was made.
- **OpenTofu:** use an OpenTofu image and `tofu` in place of `terraform`.

## Atlantis

Atlantis plans a pull request and applies it when someone comments `atlantis apply`. A custom workflow on the server runs `plan-check` right after `plan`, so a blocked plan fails and Atlantis does not apply it.

The server's image needs the binary. Build one from Atlantis's image, with the release pinned and its signature checked:

```dockerfile
FROM ghcr.io/runatlantis/atlantis:v0.50.0
ARG APPLYGATE_VERSION=v0.11.1
USER root
RUN apk add --no-cache cosign \
 && curl -fsSL "https://raw.githubusercontent.com/Flurit/applygate/${APPLYGATE_VERSION}/install.sh" \
    | APPLYGATE_VERIFY_SIGNATURE=require APPLYGATE_INSTALL_DIR=/usr/local/bin sh \
 && applygate version
USER atlantis
```

Then the workflow, in the server-side repo config (`--repo-config repos.yaml`):

```yaml
repos:
  - id: /.*/
    workflow: applygate
    apply_requirements: [approved, mergeable]
workflows:
  applygate:
    plan:
      steps:
        - init
        - plan
        - show
        - run: |
            applygate plan-check --cwd "$DIR" "$SHOWFILE" && exit 0
            rc=$?
            if [ "$rc" -eq 4 ]; then
              echo "applygate: ask. Read the findings above before anyone comments atlantis apply."
              exit 0
            fi
            rm -f "$PLANFILE"
            exit "$rc"
```

- **The verdict.** `show` writes the plan as JSON to `$SHOWFILE`, and the last step judges it. The verdict and its findings appear in Atlantis's plan comment under the plan.
  - **Allow** (exit 0): the plan succeeds and can be applied as usual.
  - **Ask** (exit 4): the plan also succeeds, and the comment ends with the line above. `atlantis apply` works as for any plan, so what stands between an ask and the apply is the person who approves the pull request.
  - **Block** (exit 3) or an error (exit 2): the plan fails with a "Plan Error" that shows the verdict, the plan file is deleted, and `atlantis apply` refuses.
- **To stop an ask as well,** delete the `if` block: every verdict but allow then fails the plan.
- **The tier.** The server has no trust store, so `plan-check` judges every directory protected and says so. `--tier standard` in the `run` line sets it; `--trust-config` reads `.applygate.yaml` from the checkout. Both can be changed from a pull request: the checkout holds the pull request's changes, so with `--trust-config` its author chooses the tier. With one workflow per tier and `allowed_overrides: [workflow]`, a repository's `atlantis.yaml` chooses the workflow, and so does a pull request that changes that file. Where that matters, keep one workflow at the default, protected.
- **Keep the workflow on the server.** With `allow_custom_workflows: true`, a pull request's `atlantis.yaml` can define a workflow without this step, and Atlantis's own docs warn that it can then run any code on the server.
- **Who can apply:** anyone who can comment on the pull request, unless `apply_requirements` asks for more. `approved` and `mergeable` make Atlantis wait for an approval and for the branch rules of your VCS host. The server holds the credentials for both plan and apply, and `terraform plan` runs the providers and data sources a pull request brings.
- **The install** takes `install.sh` and the release from the same tag, with the cosign signature required. Pin both with `APPLYGATE_VERSION`, and pin the Atlantis image by digest if you need the base fixed too.
- **OpenTofu:** start the server with `--default-tf-distribution=opentofu`. Nothing in the workflow changes.
- **Where it was tried:** Atlantis v0.50.0 with Terraform 1.17.3 and applygate v0.9.1, with a local Gitea as the VCS host, on 18 December 2026. A create was allowed and applied; a new database with deletion protection off and the final snapshot skipped was asked about; a replace was blocked, and both `atlantis apply -d envs/prod` and `atlantis apply` refused it while the state stayed as it was. Without the `rm`, v0.50.0 also refused the blocked plan ("has status plan_errored"); deleting the file keeps the apply refused where a version does not check that. Not tried: GitHub or GitLab as the host, `apply_requirements`, and OpenTofu.

## Any other CI

`scripts/ci-plan-check.sh` is what the action runs and has no GitHub-specific
dependency beyond writing `$GITHUB_OUTPUT` and `$GITHUB_STEP_SUMMARY` when
they exist. Install the release (the verify steps in [install.md](install.md#verify-a-download), or `install.sh`
with `APPLYGATE_VERIFY_SIGNATURE=require`), then:

```bash
terraform plan -input=false -out=tfplan
PLAN=tfplan TIER=protected FAIL_ON=block scripts/ci-plan-check.sh
terraform apply -input=false tfplan
```

Or call the binary directly and branch on its exit code:

```bash
terraform show -json tfplan > tfplan.json
applygate plan-check --cwd . tfplan.json; rc=$?
case $rc in 0) ;; 4) echo "needs review" ;; 3) exit 1 ;; *) exit 1 ;; esac
```

## A comment on the pull request

With `comment: true` the action also writes the verdict on the pull request, so
a reviewer sees it beside the diff and next to what Sentinel, OPA or a branch
policy report, without opening the job log. It is off by default, because it
needs a permission the check itself does not. [A demo pull request](https://github.com/Flurit/applygate-demo/pull/1) shows one, on a plan that replaces a database:

```yaml
jobs:
  plan:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      pull-requests: write   # for the comment only
    # One run per pull request at a time, the newest: see "Which verdict stays".
    concurrency:
      group: plan-${{ github.event.pull_request.number || github.ref }}
      cancel-in-progress: true
    steps:
      # checkout, setup-terraform and terraform plan as above
      # comment needs v0.6.2 or later: the action at an earlier tag has no
      # such input and would run the check without commenting.
      - uses: Flurit/applygate@v0.11.1
        with:
          plan: tfplan
          working-directory: envs/prod
          comment: true
```

**What it says.** The verdict (allow, ask, block, or error when the plan could
not be judged), the plan, the tier and the environment it resolved from, and the
reasons, with the destroyed or replaced stateful resources first. Each reason
lists up to five resources; longer lists, and what was found but did not decide
the verdict, are in a collapsed block. A plan with thousands of changes still
gives a short comment, cut to fit GitHub's size limit with the rest left to the
job log.

> ### applygate plan check: ⛔ block
>
> Plan `envs/prod/tfplan` · environment `prod` (`path envs/prod/**`) · tier **protected** · 2 changes, 1 destroyed, 0 replaced
>
> The rules for a protected tier say this plan should not be applied as it is.
>
> **Why block**
>
> - **critical** plan destroys or replaces stateful resources (`stateful-destroyed`)
>   - `aws_db_instance.main (aws_db_instance) is destroyed`
> - A protected tier blocks any destroy or replace; this plan has 1 (1 named above)
> - **critical** plan removes data protection (`protection-removed`)
>   - `aws_db_instance.main: final snapshot skipped while it is being deleted`

**Its footer** links to [pr-comment.md](pr-comment.md), a page for the reviewers who read it: what the verdicts mean and what to do about a block.

**Which comment.** There is one comment for each plan a job judges, and later
runs update it; a plan that is fixed turns its block into an allow in place.
The comment is found by a hidden first line, a hash of:

- what was judged: `working-directory` and `plan`, as a path in the
  repository (the runner's checkout directory is not part of it), or
  `comment-key` when you set it, which is also the name the comment shows;
- who judged it: the workflow's name, the job, the job's matrix values and
  `TF_WORKSPACE`.

So two workflows, two jobs or the legs of a matrix each get their own comment
for the same plan, and none of the hash comes from files in the working
directory, so a run that fails early still finds the comment. Renaming the
workflow or the job starts a new comment and leaves the old one. Two steps of
one job that judge the same plan in the same directory (at two tiers, or after
`terraform workspace select`) share a comment: give each a `comment-key`. Until
you do, the comment shows the more severe of their verdicts and the step leaves
a notice that names `comment-key`, so an allow never covers a block of the same
run. Only a comment written by the workflow's own token (`github-actions[bot]`)
is updated; one a contributor starts with the same hidden line is ignored.

**Which verdict stays.** A hidden second line records the run that wrote the
comment. A run does not replace a comment a later run wrote, so a slow run for
an older commit cannot put its verdict over a newer one. The comparison is made
when the step reads the comments, and two runs that finish in the same second
can still cross; the `concurrency` group in the example removes that, and saves
the runner time. If two runs post a first comment at once, the comment exists
twice; both are updated from then on.

**Errors.** A check that ends in an error replaces the comment with one that
says the plan was not judged, so a comment that said allow for an earlier commit
does not stay. That covers what `plan-check` reports (an unreadable plan, a
config error) and what fails before it runs (a missing plan or working
directory, `terraform show` failing, a bad input). When applygate itself cannot
be installed (a failed download or signature check) the check does not run: a
comment an earlier run wrote is changed to say so, and where there is none, none
is made. One case is left: a job that fails before it reaches the action (the
plan step itself, say) does not run the action, and the comment keeps the
verdict of the last run that did. The failed job is what shows it.

**The check does not change.** `plan-check` runs once, as without the comment,
and with `--comment-file` writes the comment beside the output it always
printed; the verdict, the outputs and the exit code are the same. When the
comment cannot be written the step says why and the job goes on:

- the run is not for a pull request (a push, a schedule): nothing is posted;
- the token cannot comment: the job lacks `pull-requests: write`, or the pull
  request comes from a fork, where GitHub makes the token of a `pull_request`
  run read-only whatever the workflow asks;
- the installed release cannot write a comment (`version` set to v0.6.1 or
  earlier), or `gh` is not on a self-hosted runner.

The action uses the job's `github.token` for this and takes no other token. It
reads the pull request from `pull_request` and `pull_request_target` events.

**Untrusted text.** Everything in the comment that comes from the plan or the
repository (resource addresses, the rules' evidence, environment names, paths)
is untrusted. It is written only inside code spans, on one line, with control
and direction characters removed, so a resource named to look like a link, a
mention, a heading or HTML shows as its characters. A value longer than 300
bytes is cut in its middle: the end of an address, which names the resource and
says what happens to it, stays however long a module path or a `for_each` key
is. The text is the one the job log already has: resource addresses, attribute
names and the rules' wording. The plan check quotes no attribute values apart
from the action names of an IAM policy it flags and the name of a state bucket,
and the comment adds none. The text never passes through a shell command: it
goes from `plan-check` to a file and from the file to `gh`.

**On another CI.** `COMMENT_FILE=comment.md scripts/ci-plan-check.sh` writes the
same Markdown to a file for your own posting step (`COMMENT_KEY` names the
plan), and `applygate plan-check --comment-file comment.md plan.json` does it
without the script. The two hidden lines are added by
`scripts/ci-pr-comment.sh`, the GitHub posting step; the file has none.

## Terragrunt

Terragrunt runs `before_hook`s before the Terraform command, and a failing
hook aborts the run. One hook gives a unit the plan gate and the destroy
guard; put it in the shared `root.hcl` (or `terragrunt.hcl`) so every unit
inherits it:

```hcl
terraform {
  # Every apply and destroy is judged for this unit's tier before Terraform
  # runs. "terragrunt apply tfplan" (tfplan the last argument of apply) is
  # judged by the saved plan's contents; anything else (apply without a plan,
  # apply -destroy, destroy) is judged as the command it is, so a plan left
  # over from an earlier run is never judged in place of the one that runs.
  # --enforce makes the exit code follow the verdict even when your user
  # config is in observe mode. --cwd points tier resolution at the live
  # directory (envs/prod/...).
  # The arguments reach the script as positional parameters ("$@"), never as
  # text pasted into it: an option value that contains "tfplan" or a quote
  # cannot select the plan branch or end the script.
  before_hook "applygate_gate" {
    commands = ["apply", "destroy"]
    execute = concat(["sh", "-c", <<-EOT
      set -eu
      cmd=$1; dir=$2; shift 2
      last=""
      for a in "$@"; do last=$a; done
      if [ "$cmd" = apply ] && [ "$last" = tfplan ] && [ -f tfplan ]; then
        terraform show -json tfplan > tfplan.json
        applygate plan-check --cwd "$dir" tfplan.json
      else
        applygate check --enforce --no-judge --cwd "$dir" "terraform $cmd $*"
      fi
    EOT
    , "applygate-gate", get_terraform_command(), get_terragrunt_dir()], get_terraform_cli_args())
  }
}
```

On a CI runner, add `--trust-config` to the `plan-check` line, since a
runner has no trust store. This hook follows Terragrunt's documented `get_terraform_command()` and
`get_terraform_cli_args()`; it has not been run against a live Terragrunt
plan yet.

Use the saved-plan flow the hook expects:

```bash
terragrunt plan -out=tfplan
terragrunt apply tfplan
```

Notes. `terragrunt run --all apply` adds `-auto-approve` and still runs the
hook in every unit, so a destructive plan in one unit stops that unit only.
`applygate check` cannot prompt, so an ask verdict is an abort with the reason
printed. On a workstation, `applygate apply tfplan` is the flow that can ask:
it judges the plan the same way and takes a typed confirmation before running
the engine. The hooks need `applygate` on PATH on the machine or
runner that runs Terragrunt; `applygate doctor` from the unit directory
confirms the config it will use. Terragrunt's own `prevent_destroy = true`
remains the right setting for units that must never be destroyed at all.

## Exit codes

| Code | Meaning | Default action behaviour |
|---|---|---|
| 0 | allow | pass |
| 4 | ask | pass with `fail-on: block`, fail with `fail-on: ask` |
| 3 | block | fail (pass only with `fail-on: never`) |
| 2 | error: unreadable plan, config error, missing binary | fail, always |
