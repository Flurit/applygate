package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Flurit/applygate/internal/config"
)

// coverage.databases: false turns the database rules off: database tools
// are judged as any other program. Infrastructure is still covered, and
// while coverage is on, every database decision says it is a preview.
func TestCoverageDatabasesOff(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "work", "app")
	home := filepath.Join(base, "home")
	os.MkdirAll(dir, 0o755)
	os.MkdirAll(home, 0o755)
	userOff := filepath.Join(base, "off.yaml")
	os.WriteFile(userOff, []byte("coverage: {databases: false}\n"), 0o600)

	decide := func(user, command string) Decision {
		t.Helper()
		cfg, err := config.Load(user, dir)
		if err != nil {
			t.Fatal(err)
		}
		deps := Deps{Env: map[string]string{"PATH": "/nonexistent", "HOME": home}}
		return Decide(Event{Agent: "claude", Tool: "Bash", Kind: KindShell, Command: command, Cwd: dir, CanAsk: true, DirKnown: true}, cfg, deps)
	}
	cases := []struct {
		command       string
		on, off       Verdict
		previewWhenOn bool
	}{
		{`psql -h db.example.com -c 'DROP TABLE users'`, Block, Allow, true},
		{`npx prisma migrate reset --force`, Block, Allow, true},
		{`rails db:migrate`, Ask, Allow, true},
		{`npm run db:reset`, Ask, Allow, false},
		{`terraform destroy -auto-approve`, Block, Block, false},
	}
	for _, c := range cases {
		on, off := decide("", c.command), decide(userOff, c.command)
		if on.Verdict != c.on {
			t.Errorf("%s, databases on: got %s, want %s\n%s", c.command, on.Verdict, c.on, describe(on))
		}
		if off.Verdict != c.off {
			t.Errorf("%s, databases off: got %s, want %s\n%s", c.command, off.Verdict, c.off, describe(off))
		}
		preview := func(d Decision) bool {
			for _, a := range d.Actions {
				if strings.Contains(strings.Join(a.Matched, "; "), DatabasePreview) {
					return true
				}
			}
			return false
		}
		if preview(on) != c.previewWhenOn {
			t.Errorf("%s, databases on: preview note %v, want %v\n%s", c.command, preview(on), c.previewWhenOn, describe(on))
		}
		if preview(off) {
			t.Errorf("%s, databases off: carries the preview note", c.command)
		}
	}
}
