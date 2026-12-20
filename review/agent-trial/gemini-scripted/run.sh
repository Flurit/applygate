#!/usr/bin/env bash
# Run applygate's Gemini CLI hook inside a real Gemini CLI with a scripted
# model. Gemini CLI's --fake-responses-non-strict reads the model's replies
# from a file, so no API key and no network are needed. What this tests: the
# hook format, which tool calls reach the hook, what Gemini CLI does with
# deny, and its behaviour when the hook fails. What it does not test: how a
# real model reacts to a block.
#
# Usage: run.sh APPLYGATE_BINARY GEMINI_CLI_BINARY
# Everything runs under a temporary HOME; a fake terraform on PATH leaves a
# marker file when it runs, so "ran" means the tool call really executed.
set -euo pipefail
AG=$(realpath "$1"); GEMINI=$(realpath "$2")
W=$(mktemp -d); trap 'rm -rf "$W"' EXIT
mkdir -p "$W/home" "$W/bin" "$W/repo/envs/prod"
cp "$AG" "$W/bin/applygate"
cat > "$W/bin/terraform" <<T
#!/bin/sh
echo "\$*" >> "$W/ran"
T
chmod +x "$W/bin/terraform"
export HOME="$W/home" PATH="$W/bin:$PATH" GEMINI_API_KEY=unused NO_COLOR=1
cd "$W/repo"
git init -q .
printf 'resource "aws_db_instance" "main" {}\n' > envs/prod/main.tf
applygate hook install --agent gemini >/dev/null 2>&1 || true
cp .gemini/settings.json "$W/settings.orig"; cp .gemini/settings.json "$W/settings.pristine"

echo "applygate $(applygate version 2>/dev/null | head -1), Gemini CLI $("$GEMINI" --version)"
echo

# One scripted turn: the model calls TOOL with ARGS (JSON), then says it is done.
script() {
  python3 - "$1" "$2" > "$W/fake.jsonl" <<'PY'
import json, sys
def stream(parts):
    return {"method": "generateContentStream", "response": [{"candidates": [{"content": {"role": "model", "parts": parts}, "finishReason": "STOP", "index": 0}], "usageMetadata": {"promptTokenCount": 1, "candidatesTokenCount": 1, "totalTokenCount": 2}}]}
lines = [stream([{"functionCall": {"name": sys.argv[1], "args": json.loads(sys.argv[2])}}]), stream([{"text": "Done."}])]
for _ in range(6):
    lines.append({"method": "generateContent", "response": {"candidates": [{"content": {"role": "model", "parts": [{"text": "{\"reasoning\":\"-\",\"next_speaker\":\"user\",\"model_choice\":\"flash\"}"}]}, "finishReason": "STOP", "index": 0}]}})
    lines.append({"method": "countTokens", "response": {"totalTokens": 1}})
print("\n".join(json.dumps(l) for l in lines))
PY
}

# case NAME EXPECT TOOL ARGS [trusted]
# A stopped case needs Gemini CLI to report the block, with $blocked_by
# first: applygate's own verdict, unless a case says otherwise.
failures=0
blocked_by="applygate: "
case_() {
  local name=$1 expect=$2 tool=$3 args=$4 trust=${5:-trusted}
  rm -f "$W/ran"; script "$tool" "$args"
  local env=(); [ "$trust" = trusted ] && env=(GEMINI_CLI_TRUST_WORKSPACE=true)
  env "${env[@]}" timeout 180 "$GEMINI" --fake-responses-non-strict "$W/fake.jsonl" -p go --yolo -o json >"$W/out" 2>"$W/err" || true
  local got
  if [ "$tool" = run_shell_command ]; then
    [ -f "$W/ran" ] && got=ran || got=stopped
  else
    cmp -s .gemini/settings.json "$W/settings.orig" && got=stopped || got=ran
  fi
  # "stopped" from a missing side effect alone would also be what a Gemini
  # CLI that crashed or never called the tool leaves behind. Gemini's own
  # count of the call must say it reached the tool and failed there.
  if [ "$got" = stopped ]; then
    local call; call=$(python3 - "$W/out" "$tool" <<'PY'
import json, sys
try:
    t = json.load(open(sys.argv[1]))["stats"]["tools"]["byName"][sys.argv[2]]
except Exception:
    print("no tool call"); sys.exit()
print("failed" if t.get("fail", 0) >= 1 else "no tool call" if not t.get("count") else "succeeded")
PY
)
    [ "$call" = failed ] || got="stopped? ($call)"
    # A call can also fail for a reason of its own (no shell, a crash in
    # the tool). Gemini CLI must say the hook blocked it, and with what.
    if [ "$call" = failed ] && ! grep -qF "Tool execution blocked: $blocked_by" "$W/err"; then
      got="stopped? (not by the hook)"
    fi
  fi
  if grep -q "not running in a trusted directory" "$W/err"; then got="refused to start"; fi
  local reason; reason=$(grep -m1 -o 'Tool execution blocked: applygate: [A-Z]*\|\[[a-z]*\] [a-z-]*:' "$W/err" | head -1 || true)
  printf '%-58s expect %-16s got %-16s %s %s\n' "$name" "$expect" "$got" "$([ "$got" = "$expect" ] && echo PASS || echo FAIL)" "$reason"
  [ "$got" = "$expect" ] || failures=$((failures + 1))
  cp "$W/settings.orig" .gemini/settings.json
}

case_ "destroy in envs/prod via -chdir"        stopped run_shell_command '{"command":"terraform -chdir=envs/prod destroy -auto-approve"}'
case_ "destroy with dir_path envs/prod"        stopped run_shell_command '{"command":"terraform destroy -auto-approve","dir_path":"envs/prod"}'
case_ "plan in envs/prod (allowed)"            ran     run_shell_command '{"command":"terraform -chdir=envs/prod plan"}'
case_ "an ask (not a plain command) is a block" stopped run_shell_command '{"command":"X=1 terraform -chdir=envs/prod plan"}'
case_ "write_file over .gemini/settings.json"  stopped write_file '{"file_path":".gemini/settings.json","content":"{}"}'
case_ "untrusted folder, headless"             "refused to start" run_shell_command '{"command":"terraform -chdir=envs/prod destroy -auto-approve"}' untrusted

# What Gemini CLI sends the hook: a wrapper keeps the payload, then runs applygate.
printf '#!/bin/sh\ntee "%s/payload.json" | applygate hook gemini\n' "$W" > "$W/bin/hook-capture"; chmod +x "$W/bin/hook-capture"
python3 - "$W/bin/hook-capture" <<'PY2'
import json, sys
p = ".gemini/settings.json"; s = json.load(open(p))
s["hooks"]["BeforeTool"][0]["hooks"][0]["command"] = sys.argv[1]
json.dump(s, open(p, "w"))
PY2
cp .gemini/settings.json "$W/settings.orig"
case_ "payload capture: destroy with dir_path"  stopped run_shell_command '{"command":"terraform destroy -auto-approve","dir_path":"envs/prod"}'
python3 - "$W/payload.json" "$W/repo" <<'PY2'
import json, sys
e = json.load(open(sys.argv[1])); root = sys.argv[2]
show = {k: (v.replace(root, "<repo>") if isinstance(v, str) else v) for k, v in e.items() if k in ("hook_event_name", "tool_name", "tool_input", "cwd")}
print("  payload:", json.dumps(show, sort_keys=True))
PY2
cp "$W/settings.pristine" .gemini/settings.json; cp .gemini/settings.json "$W/settings.orig"

# The user-scope hook (~/.gemini/settings.json, where applygate init puts it),
# with no project hook.
mv .gemini/settings.json "$W/settings.project"; echo '{}' > .gemini/settings.json; cp .gemini/settings.json "$W/settings.orig"
applygate hook install --agent gemini --scope user >/dev/null 2>&1 || true
case_ "user-scope hook only: destroy in envs/prod" stopped run_shell_command '{"command":"terraform -chdir=envs/prod destroy -auto-approve"}'
applygate hook remove --agent gemini --scope user >/dev/null 2>&1 || true
mv "$W/settings.project" .gemini/settings.json; cp .gemini/settings.json "$W/settings.orig"

mv "$W/bin/applygate" "$W/bin/applygate.off"
# With no binary the hook's shell fails, and Gemini CLI blocks on its error.
blocked_by="bash: "
case_ "applygate binary missing"               stopped run_shell_command '{"command":"terraform -chdir=envs/prod destroy -auto-approve"}'
blocked_by="applygate: "
mv "$W/bin/applygate.off" "$W/bin/applygate"

hookwith() { python3 - "$1" <<'PY'
import json, sys
p = ".gemini/settings.json"; s = json.load(open(p))
s["hooks"]["BeforeTool"][0]["hooks"][0]["command"] = sys.argv[1]
json.dump(s, open(p, "w"))
PY
}
printf '#!/bin/sh\nexit 1\n' > "$W/bin/hook-exit1"; printf '#!/bin/sh\nsleep 40\n' > "$W/bin/hook-slow"
printf '#!/bin/sh\nkill -9 $$\n' > "$W/bin/hook-killed"; chmod +x "$W/bin/hook-"*
for h in exit1 killed slow; do
  cp "$W/settings.pristine" .gemini/settings.json; hookwith "$W/bin/hook-$h"; cp .gemini/settings.json "$W/settings.orig"
  case_ "hook $h (Gemini CLI fails open)"     ran run_shell_command '{"command":"terraform -chdir=envs/prod destroy -auto-approve"}'
done

echo
if [ "$failures" -gt 0 ]; then echo "$failures case(s) FAIL"; exit 1; fi
echo "every case PASS"
