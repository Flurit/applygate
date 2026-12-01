package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Flurit/applygate/internal/hostinstall"
)

const applygateSettings = `{
  "hooks": {
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "\"/usr/bin/applygate\" hook claude"}]}
    ]
  }
}`

func TestDoctorFailsFromSubdirectoryWithoutUserHook(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".claude"), 0o755)
	os.WriteFile(filepath.Join(root, ".claude", "settings.json"), []byte(applygateSettings), 0o644)
	os.WriteFile(filepath.Join(root, ".applygate.yaml"), []byte("version: 1\nmode: observe\nenvironments:\n  - {name: prod, tier: protected, match: {paths: [\"envs/prod/**\"]}}\n"), 0o644)
	sub := filepath.Join(root, "envs", "prod")
	os.MkdirAll(sub, 0o755)
	t.Chdir(sub)
	var out, errb bytes.Buffer
	if rc := cmdDoctor(&out, &errb); rc != 1 || !strings.Contains(out.String(), "FAIL claude: the project hook is in "+root) {
		t.Fatalf("doctor from a subdirectory without a user hook: rc %d\n%s", rc, out.String())
	}
	if !strings.Contains(out.String(), "Fix: applygate hook install --agent claude --scope user") {
		t.Fatalf("doctor should print the fix:\n%s", out.String())
	}
	// Install the user-scope hook: the failure goes away.
	var ib bytes.Buffer
	if rc := hostinstall.Install("install", []string{"--agent", "claude", "--scope", "user"}, &ib, &errb); rc != 0 {
		t.Fatalf("install: %d %s", rc, errb.String())
	}
	if b, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json")); err != nil || !hostinstall.SettingsHasApplygate(b) {
		t.Fatalf("user-scope install did not write ~/.claude/settings.json: %v", err)
	}
	out.Reset()
	cmdDoctor(&out, &errb)
	if strings.Contains(out.String(), "FAIL") {
		t.Fatalf("doctor should not fail once a user-scope hook exists:\n%s", out.String())
	}
	// remove without --scope cleans both scopes.
	var rb bytes.Buffer
	if rc := hostinstall.Install("remove", []string{"--agent", "claude"}, &rb, &errb); rc != 0 {
		t.Fatalf("remove: %d %s", rc, errb.String())
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".claude", "settings.json")); hostinstall.SettingsHasApplygate(b) {
		t.Fatal("remove did not clean the user scope")
	}
	if !strings.Contains(rb.String(), "removed 1 applygate hook entry from "+filepath.Join(home, ".claude", "settings.json")) {
		t.Fatalf("remove output: %s", rb.String())
	}
}

func TestInitInstallsHooksForDetectedAgents(t *testing.T) {
	wd := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(wd, ".claude"), 0o755)
	old, _ := os.Getwd()
	if err := os.Chdir(wd); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	var out, errb bytes.Buffer
	if rc := cmdInit(nil, &out, &errb); rc != 0 {
		t.Fatalf("init rc %d: %s %s", rc, out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "detected agents: claude") {
		t.Fatalf("init should report the detected agent: %s", out.String())
	}
	// init installs at user scope, so the hook fires from any directory.
	b, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil || !hostinstall.SettingsHasApplygate(b) {
		t.Fatalf("init should install the claude user-scope hook: %v %s", err, b)
	}
	if _, err := os.Stat(filepath.Join(wd, ".claude", "settings.json")); err == nil {
		t.Fatal("init should not write a project-scope hook by default")
	}
	if !strings.Contains(out.String(), "user scope") {
		t.Fatalf("init should explain the scope choice: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(wd, ".applygate.yaml")); err != nil {
		t.Fatal("config not written")
	}
	// --scope project keeps the old behaviour.
	wd3 := t.TempDir()
	os.MkdirAll(filepath.Join(wd3, ".claude"), 0o755)
	os.Chdir(wd3)
	out.Reset()
	if rc := cmdInit([]string{"--scope", "project"}, &out, &errb); rc != 0 {
		t.Fatalf("init --scope project rc %d", rc)
	}
	if b, err := os.ReadFile(filepath.Join(wd3, ".claude", "settings.json")); err != nil || !hostinstall.SettingsHasApplygate(b) {
		t.Fatalf("init --scope project should write the project hook: %v", err)
	}
	os.Chdir(wd)
	// --no-hooks writes the config only.
	wd2 := t.TempDir()
	os.MkdirAll(filepath.Join(wd2, ".claude"), 0o755)
	os.Chdir(wd2)
	out.Reset()
	if rc := cmdInit([]string{"--no-hooks"}, &out, &errb); rc != 0 {
		t.Fatalf("init --no-hooks rc %d", rc)
	}
	if _, err := os.Stat(filepath.Join(wd2, ".claude", "settings.json")); err == nil {
		t.Fatal("--no-hooks must not install hooks")
	}
}

// hook install writes a Claude matcher that sees every tool, and doctor warns
// about a Claude hook installed before that, whose matcher misses some.
func TestClaudeHookSeesMCPCalls(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".claude"), 0o755)
	os.WriteFile(filepath.Join(root, ".claude", "settings.json"), []byte(applygateSettings), 0o644)
	os.WriteFile(filepath.Join(root, ".applygate.yaml"), []byte("version: 1\nmode: observe\n"), 0o644)
	t.Chdir(root)
	var out, errb bytes.Buffer
	cmdDoctor(&out, &errb)
	if !strings.Contains(out.String(), "WARN claude hook in .claude/settings.json does not see every tool") ||
		!strings.Contains(out.String(), "applygate hook install --agent claude --scope project") {
		t.Fatalf("doctor should warn about the old matcher:\n%s", out.String())
	}
	if rc := hostinstall.Install("install", []string{"--agent", "claude", "--scope", "project"}, &bytes.Buffer{}, &errb); rc != 0 {
		t.Fatalf("install: %d %s", rc, errb.String())
	}
	b, _ := os.ReadFile(filepath.Join(root, ".claude", "settings.json"))
	var doc struct {
		Hooks struct {
			PreToolUse []struct {
				Matcher string `json:"matcher"`
			}
		}
	}
	if err := json.Unmarshal(b, &doc); err != nil || len(doc.Hooks.PreToolUse) != 1 || doc.Hooks.PreToolUse[0].Matcher != "*" {
		t.Fatalf("installed matchers: %v %v", doc.Hooks.PreToolUse, err)
	}
	out.Reset()
	cmdDoctor(&out, &errb)
	if strings.Contains(out.String(), "does not see every tool") {
		t.Fatalf("no MCP warning once reinstalled:\n%s", out.String())
	}
}

// init installs only adapters verified live; the others are named with the
// command that installs them.
func TestInitSkipsDocsOnlyAgents(t *testing.T) {
	wd := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	os.MkdirAll(filepath.Join(home, ".cursor"), 0o755)
	t.Chdir(wd)
	var out, errb bytes.Buffer
	if rc := cmdInit(nil, &out, &errb); rc != 0 {
		t.Fatalf("init rc %d: %s", rc, errb.String())
	}
	if !strings.Contains(out.String(), "cursor: not installed by init") || !strings.Contains(out.String(), "hook install --agent cursor --scope user") {
		t.Fatalf("init output: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".cursor", "hooks.json")); err == nil {
		t.Fatal("init installed the cursor hook")
	}
	if b, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json")); err != nil || !hostinstall.SettingsHasApplygate(b) {
		t.Fatalf("init did not install the claude hook: %v", err)
	}
}
