package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Flurit/applygate/internal/hostinstall"
)

// init --template writes what a template repository commits and nothing on
// this machine: no user config, no user-scope hook, no trust entry.
func TestInitTemplate(t *testing.T) {
	wd, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Chdir(wd)
	var out, errb bytes.Buffer
	if rc := cmdInit([]string{"--template"}, &out, &errb); rc != 0 {
		t.Fatalf("init --template rc %d: %s %s", rc, out.String(), errb.String())
	}
	for _, f := range []string{".applygate.yaml", ".claude/settings.json", ".codex/hooks.json", ".gemini/settings.json"} {
		if _, err := os.Stat(filepath.Join(wd, f)); err != nil {
			t.Errorf("%s not written: %v", f, err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(wd, ".claude", "settings.json"))
	if !hostinstall.SettingsTemplateOnly(b) {
		t.Errorf("the claude settings do not hold the template hook:\n%s", b)
	}
	entries, _ := os.ReadDir(home)
	if len(entries) != 0 {
		t.Errorf("init --template wrote into the home directory: %v", entries)
	}
	if !strings.Contains(out.String(), "applygate trust") {
		t.Errorf("init --template does not tell the people who use the template to trust the config:\n%s", out.String())
	}
	// Run again: the config is kept and the hooks are not doubled.
	out.Reset()
	if rc := cmdInit([]string{"--template"}, &out, &errb); rc != 0 || !strings.Contains(out.String(), "keeping the existing") {
		t.Fatalf("second init --template rc %d: %s", rc, out.String())
	}
}

// The template hook's call to applygate leaves the decision to a user-scope
// hook when there is one: it answers nothing, so applygate runs once.
func TestTemplateHookDefersToUserHook(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	t.Setenv("HOME", t.TempDir())
	event := `{"session_id":"t","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"terraform destroy -auto-approve"},"cwd":"` + t.TempDir() + `"}`
	hookOut := func(env string) string {
		t.Helper()
		t.Setenv(hostinstall.TemplateEnv, env)
		var out, errb bytes.Buffer
		cmdHook([]string{"claude", "--no-log"}, strings.NewReader(event), &out, &errb)
		return out.String()
	}
	if got := hookOut("1"); !strings.Contains(got, "deny") {
		t.Fatalf("template hook with no user hook: %q, want a deny", got)
	}
	os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(`{"hooks":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"\"/usr/local/bin/applygate\" hook claude"}]}]}}`), 0o644)
	if got := hookOut("1"); got != "" {
		t.Fatalf("template hook with a user hook: %q, want no answer", got)
	}
	if got := hookOut(""); !strings.Contains(got, "deny") {
		t.Fatalf("the user hook itself (no %s): %q, want a deny", hostinstall.TemplateEnv, got)
	}
}
