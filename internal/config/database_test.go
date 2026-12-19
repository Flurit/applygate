package config

import (
	"path/filepath"
	"testing"
)

func TestDatabaseMatch(t *testing.T) {
	root := "/repo"
	for _, c := range []struct {
		pattern, target string
		want            bool
	}{
		{"db.prod.internal", "postgres://db.prod.internal:5432/app", true},
		{"*.prod.internal", "postgres://db.prod.internal:5432/app", true},
		{"DB.PROD.internal", "postgres://db.prod.internal:5432/app", true},
		{"db.prod.internal:5432", "postgres://db.prod.internal:5432/app", true},
		{"db.prod.internal:5433", "postgres://db.prod.internal:5432/app", false},
		{"db.prod.internal/app", "postgres://db.prod.internal:5432/app", true},
		{"db.prod.internal/other", "postgres://db.prod.internal:5432/app", false},
		{"localhost:5433", "postgres://localhost:5433", true},
		{"localhost:5433", "postgres://localhost:5432", false},
		{"postgres://db.prod.internal", "postgres://db.prod.internal:5432/app", true},
		{"postgresql://db.prod.internal/app", "postgres://db.prod.internal:5432/app", true},
		{"postgres://*:5432/app", "postgres://db.prod.internal:5432/app", true},
		{"mysql://db.prod.internal", "postgres://db.prod.internal:5432/app", false},
		{"supabase://abcd*", "supabase://abcdefgh", true},
		{"planetscale://app/main", "planetscale://app/main", true},
		{"data/prod.db", "sqlite:/repo/data/prod.db", true},
		{"**/prod.db", "sqlite:/elsewhere/prod.db", true},
		{"/abs/*.db", "sqlite:/abs/x.db", true},
		{"mysql://data/prod.db", "sqlite:/repo/data/prod.db", false},
		{"", "postgres://x", false},
	} {
		if got := DatabaseMatch(c.pattern, c.target, root); got != c.want {
			t.Errorf("%s ~ %s: %v, want %v", c.pattern, c.target, got, c.want)
		}
	}
}

func TestResolveDatabases(t *testing.T) {
	c := load(t, `
environments:
  - {name: prod, tier: protected, match: {paths: ["envs/prod/**", "secure/**"], databases: ["*.internal", "localhost:5433"]}}
  - {name: staging, tier: standard, match: {databases: ["staging-db:5432"]}}
  - {name: dev, tier: disposable, match: {paths: ["envs/dev/**", "data/**"]}}
`)
	dev := c.Root + "/envs/dev"
	for _, x := range []struct {
		s    Signals
		tier Tier
		env  string
	}{
		{Signals{Dir: dev}, Disposable, "dev"},
		{Signals{Dir: dev, Databases: []string{"postgres://localhost:5432/app"}}, Disposable, "dev"},
		// The database is a signal like any other: the most protected wins.
		{Signals{Dir: dev, Databases: []string{"postgres://db.internal:5432/app"}}, Protected, "prod"},
		{Signals{Dir: dev, Databases: []string{"postgres://localhost:5433/app"}}, Protected, "prod"},
		{Signals{Dir: dev, Databases: []string{"postgres://staging-db:5432/app"}}, Standard, "staging"},
		{Signals{Dir: dev, Databases: []string{"postgres://localhost:5432/app", "postgres://db.internal:5432/app"}}, Protected, "prod"},
		// A target never makes a directory less protected.
		{Signals{Dir: c.Root + "/envs/prod", Databases: []string{"postgres://staging-db:5432/app"}}, Protected, "prod"},
		// Name hints on the database and on settings that name it.
		{Signals{Dir: dev, Databases: []string{"postgres://app-prod.example.com:5432/app"}}, Protected, "prod (name hint)"},
		{Signals{Dir: dev, Databases: []string{"postgres://localhost:5432/app_production"}}, Protected, "prod (name hint)"},
		{Signals{Dir: dev, DatabaseHints: []string{"RAILS_ENV=production"}}, Protected, "prod (name hint)"},
		{Signals{Dir: dev, Databases: []string{"postgres://localhost:5432/products"}}, Disposable, "dev"},
		{Signals{Dir: dev, Databases: []string{"postgres://non-prod-db:5432/app"}}, Disposable, "dev"},
		// An unknown database is protected.
		{Signals{Dir: dev, DatabaseUnknown: "DATABASE_URL is set to a value that cannot be resolved statically"}, Protected, "unknown database"},
		// A sqlite file brings its directory's tier.
		{Signals{Dir: dev, Databases: []string{"sqlite:" + filepath.Join(c.Root, "data/app.db")}}, Disposable, "dev"},
		{Signals{Dir: dev, Databases: []string{"sqlite:" + filepath.Join(c.Root, "secure/app.db")}}, Protected, "prod"},
		{Signals{Dir: dev, Databases: []string{"sqlite:/var/lib/app.db"}}, Protected, "unknown"},
	} {
		r := c.Resolve(x.s)
		if r.Tier != x.tier || r.Env != x.env {
			t.Errorf("%+v: got %s %s, want %s %s (%v)", x.s, r.Tier, r.Env, x.tier, x.env, r.Matched)
		}
	}
}
