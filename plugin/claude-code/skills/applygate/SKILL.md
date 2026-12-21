---
name: applygate
description: Use when applygate blocks or asks about a command (a message starting "applygate: BLOCK" or "applygate: ASK"), when the user wants applygate set up in a repository, or when they ask to map environments in .applygate.yaml. Covers what to do after a verdict, how to help a person run the setup, and what an agent must leave to a person.
---

# applygate

applygate is a pre-tool-call hook that stops a coding agent from changing production without a person. Before a Terraform, OpenTofu, Terragrunt, cloud CLI (aws, gcloud, az, kubectl, helm) or database command runs, it answers **allow**, **ask** or **block**. The answer depends on what the command does and on the tier of the environment it lands in: **protected**, **standard** or **disposable**. Anything it cannot place counts as protected.

Two rules hold in everything below:

- **A person decides.** A verdict is not an obstacle to get past. It means this change needs a person.
- **A person changes applygate.** Installing it, configuring it, trusting a config, approving a call and turning it off are all blocked for an agent. Give the person the command and let them run it in their own terminal.

## When applygate blocks or asks

The message has a fixed shape:

```
applygate: BLOCK.
- [block] destroy: terraform destroy
  environment: prod (tier protected; ...)
  command: terraform -chdir=envs/prod destroy
Next step: Do not retry or rephrase this. Destroying resources here needs a human: ...
```

1. **Stop.** Do not run the command again, and do not run another command that has the same effect.
2. **Read the finding and the `Next step` line.** The next step is written for you. Follow it.
3. **If the reason is not clear, run `applygate explain "<the command>"`.** It runs nothing. It prints how the command was parsed, what class each action got, which environment and tier matched and why. `applygate check "<the command>"` gives only the verdict (exit 0 allow, 4 ask, 3 block).
4. **Tell the user:**
   - what you were trying to do, and why;
   - the command, as you issued it;
   - the verdict and the finding, in applygate's words;
   - the environment and tier it was judged in.
5. **Leave the decision to them.** On a block, they run the command themselves, outside the agent, if they want it run. Then carry on with the parts of the task that do not depend on it, or wait.

**An ask** is a question to the person, not to you. Claude Code shows them its permission prompt with applygate's reason. Do not argue for an answer; say what the command will do and let them choose. In the `acceptEdits`, `plan` and `dontAsk` modes, and in agents that cannot show a prompt (Codex, Gemini CLI and others), an ask arrives as a block: treat it as one. If the person has turned approvals on, the message names an ID and they can run `applygate approve ID`. You never run it.

### Never work around it

All of these are the same command by another route. applygate recognises most of them, and each one is a guardrail bypass whether or not it is caught:

- rephrasing, splitting or reordering the command, or hiding it in `bash -c`, `eval`, a script, a Makefile target, a package script, base64 or a variable;
- reaching the same resource with another tool: a different CLI, an API call with `curl`, an SDK script, an MCP server, the cloud console through a browser;
- changing where the command appears to land: another directory, workspace, profile, context or connection string that points at the same thing;
- changing applygate: editing `.applygate.yaml`, the user config (`~/.config/applygate/config.yaml`), hook settings such as `.claude/settings.json`, the decision log or the binary; running `applygate init`, `trust`, `approve` or `hook install|remove`; upgrading or reinstalling it; setting `mode: observe`; skip-permission flags.

If the block stops the task, say so. That is a correct result.

### When the verdict looks wrong

applygate can be wrong in both directions. If you think a block or an ask is mistaken (a local database judged as production, a harmless command asked about):

- say so to the user and show the `applygate explain` output;
- tell them what would change the verdict, for them to do: an environment entry in `.applygate.yaml` that maps this directory or database to `standard` or `disposable`, then `applygate trust`;
- for a bug, point them to https://github.com/Flurit/applygate/issues.

Do not make the change yourself, and do not treat your own doubt as a reason to proceed.

### What usually goes through

Suggest these where they fit the task. They are not ways round a block:

- **Read-only commands:** `terraform plan`, `show`, `validate`, `state list`, read-only cloud commands such as `aws s3 ls` and `kubectl get`. A database client can still be asked about in a protected directory, even for a query.
- **A saved plan:** `terraform plan -out tfplan`, then `terraform apply tfplan`. applygate reads the plan and judges what it would change, so a plan that destroys or replaces nothing that holds data can be applied where a bare `apply -auto-approve` is blocked.
- **A less protected environment:** do the work in dev or staging, and leave the production step to a person or the pipeline.

## Setting applygate up in a repository

You guide; the person runs the commands. With the hook installed, `applygate init`, `applygate trust`, edits to `.applygate.yaml` and installing the binary are blocked as guard tampering. Without it, they are still the person's to run: a guardrail the agent set up for itself is not one.

1. **Look at what is there** (all read-only, all allowed):
   - `applygate doctor`: is the binary installed, is a hook in place, is the config trusted?
   - `.applygate.yaml` at the repository root, if there is one.
   - `applygate scan`: what agents on this machine already ran, and what applygate would decide. It needs no hook.
2. **Choose the starter:**
   - `applygate init` for a repository that holds infrastructure: Terraform, OpenTofu or Terragrunt code, Kubernetes manifests, deploy scripts that call a cloud CLI. Every directory is protected unless an environment says otherwise.
   - `applygate init --for app` for an application repository with no infrastructure in it. The code is standard, so `pnpm dev` and `npm test` do not ask, local databases are standard, and a database on another machine is protected.
   - If it holds both, use `applygate init`.
3. **Give the person the commands** to run in their own terminal:

   ```bash
   brew install Flurit/tap/applygate     # other ways: docs/install.md
   cd <the repository>
   applygate init                        # or: applygate init --for app
   applygate doctor
   ```

   `init` writes `.applygate.yaml`, installs the hooks for Claude Code, Codex and Gemini CLI at user scope, and writes a user config in observe mode if there is none. In observe mode nothing is blocked, self-protection included. Codex users run `/hooks` in Codex once to trust the hook.
4. **Propose the environments, as text for them to paste.** Read the repository and write an `environments:` block: one entry per environment, the most protected first.

   ```yaml
   environments:
     - name: prod
       tier: protected
       match:
         paths: ["envs/prod/**"]
         workspaces: ["prod"]
         backends: ["s3://acme-tf-state-prod/*"]
         aws_profiles: ["prod*"]
         kube_contexts: ["prod-eks"]
         databases: ["*.prod.internal"]
     - name: dev
       tier: disposable
       match:
         paths: ["envs/dev/**"]
         databases: ["localhost:5432"]
   ```

   - Take the signals from what you can read: directory names, Terraform workspaces and backend blocks, AWS profiles, kube contexts, GCP projects, Azure subscriptions, database hosts in `.env.example` or the ORM's config. Other keys: `aws_accounts`, `gcp_projects`, `azure_subscriptions`.
   - Only name an environment `standard` or `disposable` when you are sure what it is. Leave out what you cannot place: it stays protected, which is the safe default.
   - Say which entries are guesses. A wrong `disposable` removes protection; the person reviewing it is the check.
   - A local port forwarded to production (`localhost:5433`) belongs under the protected environment.
5. **They review, paste and trust it:** `applygate trust`. An untrusted `.applygate.yaml` is not read, and every directory is then protected.
6. **After a few days in observe mode,** `applygate report` shows what would have been blocked and `applygate suggest` proposes a config from the log. You may run both and read the output with them. To enforce, they set `mode: enforce` in `~/.config/applygate/config.yaml` and run `applygate doctor`.

If this skill came with the Claude Code plugin, the hook is already active and enforces from the first session unless the user config says `mode: observe`. The plugin needs only the config: the person runs `applygate init --no-hooks`.

## What applygate is not

It is not a sandbox. It catches mistakes and most injected instructions, and it can be wrong. Do not tell the user a command is safe because applygate allowed it. What holds when the hook is wrong is the boundary around the agent: plan-only credentials, a host sandbox, a reviewed apply path. `applygate doctor --boundary` reports where this machine stands.

Reference: https://github.com/Flurit/applygate (`docs/config.md` for the config format, `docs/policy.md` for how verdicts are reached, `docs/limits.md` for what it cannot see).
