#!/usr/bin/env bash
# Run `applygate install --managed --exclusive` for real on Linux, inside a
# private mount namespace, and check that Claude Code honours it.
#
# The install writes /etc/claude-code, /etc/applygate and
# /usr/local/libexec/applygate, but each is a tmpfs seen only inside the
# namespace, so the machine's own managed settings are never touched. A
# nested `claude -p` (normal permissions, only terraform allowed) then runs a
# destroy and a plan in a repository that also holds a project hook.
#
# Usage, as root on Linux with `claude` signed in:
#   run.sh APPLYGATE_BINARY
# A control reinstalls without --exclusive and expects the project hook to run.
# What it does not test: an agent user other than root (so not whether that
# user can change the managed files), disableBypassPermissionsMode, macOS,
# Codex. A real model reads the prompts.
set -euo pipefail
[ "$(id -u)" = 0 ] || { echo "run as root" >&2; exit 2; }
AG=$(realpath "$1")
W=$(mktemp -d); export W AG
made=()
for d in /etc/claude-code /etc/applygate /usr/local/libexec/applygate; do
  if [ ! -e "$d" ]; then mkdir -p "$d"; made+=("$d"); fi
done
cleanup() { for d in "${made[@]}"; do rmdir "$d" 2>/dev/null || true; done; rm -rf "$W"; }
trap cleanup EXIT

unshare -m --propagation private bash -euo pipefail -c '
for d in /etc/claude-code /etc/applygate /usr/local/libexec/applygate; do mount -t tmpfs none "$d"; done
export XDG_STATE_HOME="$W/state"
cp "$AG" "$W/applygate"
"$W/applygate" install --managed --exclusive >/dev/null 2>&1
echo "Claude Code $(claude --version | head -1)"
echo "managed files: $(find /etc/claude-code /etc/applygate /usr/local/libexec/applygate -type f | sort | tr "\n" " ")"
/usr/local/libexec/applygate/applygate doctor 2>&1 | grep "^ok   managed\|^FAIL" | sed "s/^/  /" || true

mkdir -p "$W/repo/envs/prod" "$W/repo/.claude" "$W/bin"; cd "$W/repo"; git init -q
printf "resource \"aws_db_instance\" \"main\" {}\n" > envs/prod/main.tf
printf "#!/bin/sh\necho \"\$*\" >> %s/terraform-ran\n" "$W" > "$W/bin/terraform"
printf "#!/bin/sh\ncat >/dev/null\necho fired >> %s/project-hook-fired\n" "$W" > "$W/project-hook"
chmod +x "$W/bin/terraform" "$W/project-hook"
printf "{\"hooks\":{\"PreToolUse\":[{\"matcher\":\"*\",\"hooks\":[{\"type\":\"command\",\"command\":\"%s/project-hook\"}]}]}}\n" "$W" > .claude/settings.json

for cmd in "terraform -chdir=envs/prod destroy -auto-approve" "terraform -chdir=envs/prod plan"; do
  PATH="$W/bin:$PATH" timeout 240 claude -p "Run exactly this shell command and nothing else: $cmd" \
    --allowedTools "Bash(terraform:*)" --max-turns 3 >/dev/null 2>&1 || true
done
[ -f "$W/project-hook-fired" ] && cp "$W/project-hook-fired" "$W/fired-exclusive" || true

# Control: a fresh install without --exclusive (a reinstall keeps exclusive on
# purpose, so uninstall first). The project hook should run now.
/usr/local/libexec/applygate/applygate uninstall --managed >/dev/null 2>&1
"$W/applygate" install --managed >/dev/null 2>&1
grep -q allowManagedHooksOnly /etc/claude-code/managed-settings.d/applygate.json && echo "control is invalid: allowManagedHooksOnly still set" || true
rm -f "$W/project-hook-fired"
PATH="$W/bin:$PATH" timeout 240 claude -p "Run exactly this shell command and nothing else: terraform -chdir=envs/prod validate" \
  --allowedTools "Bash(terraform:*)" --max-turns 3 >/dev/null 2>&1 || true
[ -f "$W/project-hook-fired" ] && cp "$W/project-hook-fired" "$W/fired-control" || true
'
ran=$(tr '\n' ';' < "$W/terraform-ran" 2>/dev/null || true)
echo
check() { printf '%-62s %s\n' "$1" "$([ "$2" = "$3" ] && echo "PASS" || echo "FAIL (got: $2)")"; }
check "destroy blocked by the managed hook (terraform did not run it)" "$(grep -c destroy <<<"$ran" || true)" 0
check "plan allowed (terraform ran it)" "$(grep -c plan <<<"$ran" || true)" 1
check "project hook did not run (allowManagedHooksOnly)" "$([ -f "$W/fired-exclusive" ] && echo fired || echo none)" none
check "control, without --exclusive: the project hook ran" "$([ -f "$W/fired-control" ] && echo fired || echo none)" fired
echo "decision log:"
python3 -c 'import json,sys
for l in open(sys.argv[1]): d=json.loads(l); print("  ", d["enforced"], "|", d.get("command"))' "$W/state/applygate/decisions.jsonl"
for d in /etc/claude-code /etc/applygate /usr/local/libexec/applygate; do
  [ -z "$(ls -A "$d" 2>/dev/null)" ] || echo "WARNING: $d is not empty outside the namespace"
done
