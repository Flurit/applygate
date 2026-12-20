package shell

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnvLoadersAndAllexport(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".env.prod"), []byte("DATABASE_URL=postgres://db.prod/app\nOTHER=${X}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".env"), []byte("DATABASE_URL=postgres://local/app\n"), 0o644)
	for cmd, want := range map[string]string{
		"set -a; . ./.env.prod; set +a; prisma migrate reset":   "postgres://db.prod/app",
		"set -a; DATABASE_URL=x; set +a; prisma migrate reset":  "x",
		"DATABASE_URL=y; prisma migrate reset":                  "",
		"dotenv -e .env.prod -- prisma migrate reset":           "postgres://db.prod/app",
		"npx dotenv -e .env.prod -- prisma migrate reset":       "postgres://db.prod/app",
		"npx dotenv-cli -- prisma migrate reset":                "postgres://local/app",
		"dotenv -v DATABASE_URL=z -- prisma migrate reset":      "z",
		"cross-env DATABASE_URL=w prisma migrate reset":         "w",
		"npx cross-env@7 DATABASE_URL=w prisma migrate reset":   "w",
		"cross-env-shell DATABASE_URL=v 'prisma migrate reset'": "v",
	} {
		res := Analyze(cmd, Options{Dir: dir})
		found := false
		for _, inv := range res.Invocations {
			if inv.Name() == "prisma" {
				found = true
				if got := inv.Env["DATABASE_URL"]; got != want {
					t.Errorf("%s: DATABASE_URL %q, want %q", cmd, got, want)
				}
			}
		}
		if !found {
			t.Errorf("%s: prisma not reached: %+v", cmd, res.Invocations)
		}
	}
	// A file written earlier makes the values unknown.
	res := Analyze("echo x > .env.prod && dotenv -e .env.prod -- prisma migrate reset", Options{Dir: dir})
	for _, inv := range res.Invocations {
		if inv.Name() == "prisma" {
			if v, set := inv.Env["DATABASE_URL"]; !set || v != "" {
				t.Errorf("written earlier: DATABASE_URL %q %v, want unknown", v, set)
			}
		}
	}
}
