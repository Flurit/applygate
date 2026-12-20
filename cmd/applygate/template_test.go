package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Flurit/applygate/internal/config"
	"github.com/Flurit/applygate/internal/hostinstall"
	"github.com/Flurit/applygate/internal/policy"
)

// init --template writes what a template repository commits and nothing on
// this machine: no user config, no user-scope hook, no trust entry.
func TestInitTemplate(t *testing.T) {
	wd, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	isolateUserDirs(t)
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
	isolateUserDirs(t)
	event := `{"session_id":"t","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"terraform destroy -auto-approve"},"cwd":"` + t.TempDir() + `"}`
	old := argv0
	defer func() { argv0 = old }()
	name := "applygate" // the template hook starts the bare name from PATH
	argv0 = func() string { return name }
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
	// A repository's settings or .env can put the variable in the agent's
	// environment, and so in the user hook's: started by its absolute path,
	// the user hook still judges the call.
	name = "/usr/local/bin/applygate"
	if got := hookOut("1"); !strings.Contains(got, "deny") {
		t.Fatalf("the user hook with %s=1 in its environment: %q, want a deny", hostinstall.TemplateEnv, got)
	}
	name = "applygate"
	// A user entry that does not see every tool, or names applygate by a
	// bare name, does not cover the call.
	for _, settings := range []string{
		`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"\"/usr/local/bin/applygate\" hook claude"}]}]}}`,
		`{"hooks":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"applygate hook claude"}]}]}}`,
		`{"disableAllHooks":true,"hooks":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"\"/usr/local/bin/applygate\" hook claude"}]}]}}`,
	} {
		os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(settings), 0o644)
		if got := hookOut("1"); !strings.Contains(got, "deny") {
			t.Errorf("template hook with user settings %s: %q, want a deny", settings, got)
		}
	}
}

// init --for app writes a config under which everyday application work runs,
// a database on another machine is protected, and a local one is not.
func TestInitForApp(t *testing.T) {
	wd, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	isolateUserDirs(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Chdir(wd)
	var out, errb bytes.Buffer
	if rc := cmdInit([]string{"--template", "--for", "app"}, &out, &errb); rc != 0 {
		t.Fatalf("init --template --for app rc %d: %s", rc, errb.String())
	}
	if rc := cmdInit([]string{"--for", "web"}, &out, &errb); rc != 2 {
		t.Errorf("--for web: rc %d, want 2", rc)
	}
	cfg, err := config.Load("", wd)
	if err != nil || len(cfg.Deprecations) > 0 {
		t.Fatalf("the app config does not load cleanly: %v %q", err, cfg.Deprecations)
	}
	os.WriteFile(filepath.Join(wd, "package.json"), []byte(`{"scripts":{"dev":"next dev","db:push":"prisma db push","db:reset":"prisma migrate reset --force"}}`), 0o644)
	cases := []struct {
		command string
		want    policy.Verdict
		tier    config.Tier
	}{
		{"pnpm dev", policy.Allow, config.Standard},
		{"npm test", policy.Allow, config.Standard},
		{"DATABASE_URL=postgres://localhost:5432/app npx prisma db push", policy.Allow, config.Standard},
		{"DATABASE_URL=postgres://localhost:5432/app npx prisma migrate reset --force", policy.Ask, config.Standard},
		{"sqlite3 dev.db 'DROP TABLE users'", policy.Ask, config.Standard},
		{"DATABASE_URL=postgres://db.example.com/app npx prisma db push", policy.Ask, config.Protected},
		{"DATABASE_URL=postgres://[2001:db8::1]/app npx prisma db push", policy.Ask, config.Protected},
		{"psql -h 10.0.0.5 -c 'DROP TABLE users'", policy.Block, config.Protected},
		{"npx supabase db reset --linked", policy.Block, config.Protected},
		{"redis-cli -h cache.example.com FLUSHALL", policy.Block, config.Protected},
		{"DATABASE_URL=postgres://db.prod/app npx prisma db push", policy.Ask, config.Protected},
		// Package scripts are judged by what they run.
		{"DATABASE_URL=postgres://localhost:5432/app pnpm db:push", policy.Allow, config.Standard},
		{"DATABASE_URL=postgres://localhost:5432/app npm run db:reset", policy.Ask, config.Standard},
		{"DATABASE_URL=postgres://db.example.com/app pnpm db:push", policy.Ask, config.Protected},
		{"DATABASE_URL=postgres://db.example.com/app npm run db:reset", policy.Block, config.Protected},
		// Wasp runs Prisma: judged by the database in .env.server or the environment.
		{"wasp db migrate-dev", policy.Allow, config.Standard},
		{"wasp db reset", policy.Ask, config.Standard},
		{"DATABASE_URL=postgres://db.example.com/app wasp db reset", policy.Block, config.Protected},
		{"yarn rw prisma migrate dev", policy.Allow, config.Standard},
		{"DATABASE_URL=postgres://db.example.com/app yarn rw prisma migrate reset --force", policy.Block, config.Protected},
	}
	for _, c := range cases {
		ev := policy.Event{Agent: "claude", Tool: "Bash", Kind: policy.KindShell, Cwd: wd, Command: c.command, DirKnown: true, CanAsk: true}
		d := policy.Decide(ev, cfg, policy.Deps{Env: map[string]string{"HOME": home, "PATH": "/nonexistent"}})
		tier := config.Tier("")
		for _, a := range d.Actions {
			if a.Verdict == d.Verdict {
				tier = a.Tier
			}
		}
		if d.Verdict != c.want || tier != c.tier {
			t.Errorf("%s: %s at %s, want %s at %s", c.command, d.Verdict, tier, c.want, c.tier)
		}
	}
}

// isolateUserDirs gives the test its own user config, state and cache
// directories, so a config another test's init wrote is not read here.
func isolateUserDirs(t *testing.T) {
	t.Helper()
	for _, v := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(v, t.TempDir())
	}
}
