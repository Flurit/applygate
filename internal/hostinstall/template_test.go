package hostinstall

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// commandsIn returns the hook commands of a settings file, under any event.
func commandsIn(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, list := range hookLists(doc) {
		for _, e := range list {
			out = append(out, entryCommands(e)...)
		}
	}
	return out
}

// The template hook a template repository commits is applygate's own entry:
// install replaces it, remove removes it, and it names no path.
func TestTemplateHookIsReplacedAndRemoved(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	var out, errb bytes.Buffer
	for _, a := range TemplateAgents {
		if r := InstallTemplate(a, &out, &errb); r != 0 {
			t.Fatalf("InstallTemplate(%s) = %d: %s", a, r, errb.String())
		}
		rel, _ := SettingsPath(a, "project")
		want, _ := TemplateCommand(a)
		if got := commandsIn(t, rel); len(got) != 1 || got[0] != want {
			t.Fatalf("%s: commands %q, want the template hook", a, got)
		}
		raw, _ := os.ReadFile(rel)
		if bytes.Contains(raw, []byte(`\u003e`)) || bytes.Contains(raw, []byte(`\u0026`)) {
			t.Errorf("%s: the hook command is written with HTML escapes:\n%s", a, raw)
		}
		if bytes.Contains(raw, []byte(SelfPath())) {
			t.Errorf("%s: the template hook names this machine's binary", a)
		}
		if !SettingsTemplateOnly(raw) || settingsHasDirect(raw) {
			t.Errorf("%s: a file with only the template hook is not seen as such", a)
		}
	}

	// A second template install and a real install each replace it.
	if r := InstallTemplate("claude", &out, &errb); r != 0 {
		t.Fatal(errb.String())
	}
	if got := commandsIn(t, filepath.Join(".claude", "settings.json")); len(got) != 1 {
		t.Fatalf("template installed twice: %q", got)
	}
	if r := Install("install", []string{"--agent", "claude", "--scope", "project"}, &out, &errb); r != 0 {
		t.Fatal(errb.String())
	}
	got := commandsIn(t, filepath.Join(".claude", "settings.json"))
	if len(got) != 1 || !strings.Contains(got[0], SelfPath()) {
		t.Fatalf("install over the template hook: %q, want only this binary's entry", got)
	}

	// remove takes the template hook out.
	if r := Install("remove", []string{"--agent", "codex", "--scope", "project"}, &out, &errb); r != 0 {
		t.Fatal(errb.String())
	}
	if got := commandsIn(t, filepath.Join(".codex", "hooks.json")); len(got) != 0 {
		t.Fatalf("remove left %q", got)
	}
}

// Another tool's entry that runs applygate in a shell line of its own is not
// the template hook, and is left alone.
func TestTemplateEntryIsExact(t *testing.T) {
	cmd, _ := TemplateCommand("claude")
	for _, c := range []string{
		cmd + " ",
		strings.Replace(cmd, "exit 0", "exit 1", 1),
		"if command -v applygate >/dev/null 2>&1; then exec applygate hook claude; fi",
	} {
		if isTemplateEntry(map[string]any{"command": c}) != (strings.TrimSpace(c) == cmd) {
			t.Errorf("isTemplateEntry(%q) is wrong", c)
		}
	}
	if _, ok := TemplateCommand("cursor"); ok {
		t.Error("a template hook for cursor, whose hook commands are not known to run through a shell")
	}
}

// The template hook leaves a call to a user-scope hook, but only to a real
// one: a template hook at user scope is not one.
func TestUserHookInstalledIgnoresTemplate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if UserHookInstalled("claude") {
		t.Fatal("no user settings: UserHookInstalled is true")
	}
	cmd, _ := TemplateCommand("claude")
	write := func(command string) {
		b, _ := json.Marshal(map[string]any{"hooks": map[string]any{"PreToolUse": []any{
			map[string]any{"matcher": "*", "hooks": []any{map[string]any{"type": "command", "command": command}}}}}})
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(cmd)
	if UserHookInstalled("claude") {
		t.Error("the template hook at user scope counts as a user-scope hook")
	}
	write(`"/usr/local/bin/applygate" hook claude`)
	if !UserHookInstalled("claude") {
		t.Error("a user-scope applygate hook is not found")
	}
}

// A project template hook next to a user-scope hook runs applygate once,
// not twice: doctor says so instead of warning.
func TestLaunchDirTemplateAndUserHook(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", t.TempDir())
	var out, errb bytes.Buffer
	if r := InstallTemplate("claude", &out, &errb); r != 0 {
		t.Fatal(errb.String())
	}
	c := launchDirChecks(root, map[string]bool{"claude": true})
	if len(c) != 1 || c[0].fail || !strings.Contains(c[0].msg, "runs once") {
		t.Fatalf("template hook plus user hook: %v", c)
	}
}

// A Codex user hook covers the template hook's calls only once it is trusted.
func TestUserHookCoversCodexOnlyWhenTrusted(t *testing.T) {
	b := []byte(`{"hooks":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"\"/usr/local/bin/applygate\" hook codex"}]}]}}`)
	if userHookCovers("codex", "/home/u/.codex/hooks.json", b, func() []byte { return nil }) {
		t.Error("an untrusted Codex user hook counts as covering")
	}
	claude := []byte(`{"hooks":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"\"/usr/local/bin/applygate\" hook claude"}]}]}}`)
	if !userHookCovers("claude", "/home/u/.claude/settings.json", claude, nil) {
		t.Error("the entry hook install writes does not count as covering")
	}
	if userHookCovers("gemini", "/home/u/.gemini/settings.json", claude, nil) {
		t.Error("a claude entry counts for gemini")
	}
}
