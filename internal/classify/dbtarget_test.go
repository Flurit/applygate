package classify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeDatabase(t *testing.T) {
	for in, want := range map[string]string{
		"postgres://u:p@db.prod:6432/app?sslmode=require":     "postgres://db.prod:6432/app",
		"postgresql://DB.Example.com/app":                     "postgres://db.example.com:5432/app",
		"postgres:///app?host=/var/run/postgresql":            "postgres://localhost:5432/app",
		"postgres://a:1,b:2/app":                              "postgres://a:1/app postgres://b:2/app",
		"host=db.prod port=5433 dbname=app user=x password=y": "postgres://db.prod:5433/app",
		"service=prod":                                 "pgservice://prod",
		"jdbc:postgresql://db:5432/app":                "postgres://db:5432/app",
		"mysql://root:pw@127.0.0.1/app":                "mysql://localhost:3306/app",
		"root:pw@tcp(db.prod:3307)/app?parseTime=true": "mysql://db.prod:3307/app",
		"mongodb+srv://u:p@cluster0.x.mongodb.net/app": "mongodb+srv://cluster0.x.mongodb.net/app",
		"mongodb://h1:27017,h2/app?replicaSet=rs":      "mongodb://h1:27017/app mongodb://h2:27017/app",
		"rediss://:pw@cache:6380":                      "redis://cache:6380/0",
		"sqlserver://sa:pw@db:1433;database=app":       "sqlserver://db:1433/app",
		"file:./dev.db":                                "sqlite:/repo/dev.db",
		"sqlite:///abs/x.db":                           "sqlite:/abs/x.db",
		"postgres://[::1]:5432/app":                    "postgres://localhost:5432/app",
	} {
		got, ok := NormalizeDatabase(in, "/repo")
		if !ok || strings.Join(got, " ") != want {
			t.Errorf("%s: got %v %v, want %s", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "not a url", "app_production"} {
		if got, ok := NormalizeDatabase(in, ""); ok {
			t.Errorf("%q: got %v, want none", in, got)
		}
	}
}

func TestNormalizedTargetsHoldNoSecrets(t *testing.T) {
	for _, in := range []string{"postgres://user:hunter2@db/app", "host=db password=hunter2 dbname=app", "u:hunter2@tcp(db)/app", "redis://:hunter2@cache"} {
		got, _ := NormalizeDatabase(in, "")
		if s := strings.Join(got, " "); strings.Contains(s, "hunter2") || strings.Contains(s, "user") {
			t.Errorf("%s: %s keeps a credential", in, s)
		}
	}
}

// target classifies a command in dir and resolves its database with env.
func target(t *testing.T, dir, cmd string, env map[string]string) ([]string, []string, string) {
	t.Helper()
	acts := classify(t, cmd, dir, nil)
	for _, a := range acts {
		if a.DB != nil {
			return ResolveDatabase(a.DB, env, a.Env)
		}
	}
	t.Fatalf("%s: no database action in %+v", cmd, acts)
	return nil, nil, ""
}

func TestDatabaseTargets(t *testing.T) {
	dir := t.TempDir()
	write := func(p, s string) {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("prisma/schema.prisma", "datasource db {\n  provider = \"postgresql\"\n  url = env(\"APP_DB\")\n  directUrl = env(\"APP_DIRECT\")\n}\n")
	write(".env", "APP_DB=\"postgresql://u:p@pooler.prod:6543/app\"\nAPP_DIRECT=${OTHER}\n")
	write("config/database.yml", "default: &d\n  adapter: postgresql\ndevelopment:\n  <<: *d\n  database: app_dev\nproduction:\n  primary:\n    adapter: postgresql\n    host: db1.prod\n    database: app\n  cache:\n    adapter: sqlite3\n    database: storage/cache.sqlite3\n")
	write("drizzle.config.ts", "import 'dotenv/config'\nexport default defineConfig({ dbCredentials: { url: process.env.DRIZZLE_URL! } })\n")
	write("alembic.ini", "[alembic]\nsqlalchemy.url = postgresql://alembic.prod/app\n")
	write("supabase/.temp/project-ref", "abcdefgh\n")

	cases := []struct {
		cmd     string
		env     map[string]string
		targets string
		hints   string
		unknown string
	}{
		{"psql -c 'select 1'", nil, "postgres://localhost:5432", "", ""},
		{"psql -Atc 'select 1'", nil, "postgres://localhost:5432", "", ""},
		{"psql -h db.prod -p 6432 -U x app -c 'select 1'", nil, "postgres://db.prod:6432/app", "", ""},
		{"psql -hdb.prod -d app -c 'select 1'", nil, "postgres://db.prod:5432/app", "", ""},
		{"psql 'host=db.prod dbname=app' -c 'select 1'", nil, "postgres://db.prod:5432/app", "", ""},
		{"psql -c 'select 1'", map[string]string{"PGHOST": "pg.prod", "PGDATABASE": "app"}, "postgres://pg.prod:5432/app", "", ""},
		{"psql -c 'select 1'", map[string]string{"PGSERVICE": "prod"}, "pgservice://prod", "", ""},
		{"psql \"$URL\" -c 'select 1'", nil, "", "", "the database it connects to is not known when the command is checked"},
		{"psql -h \"$H\" -c 'select 1'", nil, "", "", "-h is not known when the command is checked"},
		{"PGHOST=$(cat h) psql -c 'select 1'", nil, "", "", "PGHOST is set to a value that cannot be resolved statically"},
		// libpq connects to PGHOSTADDR even when -h names a host, and doppler
		// may set it.
		{"doppler run -- psql -h db.prod -d app -p 5432 -c 'select 1'", nil, "", "", "PGHOSTADDR is set to a value that cannot be resolved statically"},
		{"PGHOSTADDR=10.0.0.5 psql -h db.prod -c 'select 1'", nil, "postgres://10.0.0.5:5432 postgres://db.prod:5432", "", ""},
		{"dropdb -h db.prod app", nil, "postgres://db.prod:5432/app", "", ""},
		{"mysql -h my.prod -P 3307 -uroot -psecret app -e 'select 1'", nil, "mysql://my.prod:3307/app", "", ""},
		{"mysql -e 'select 1'", map[string]string{"MYSQL_HOST": "m.prod"}, "mysql://m.prod:3306", "", ""},
		{"mysqladmin -h my.prod drop app", nil, "mysql://my.prod:3306/app", "", ""},
		{"sqlite3 data/app.db 'select 1'", nil, "sqlite:" + filepath.Join(dir, "data/app.db"), "", ""},
		{"usql pg://u:p@db.prod/app -c 'select 1'", nil, "postgres://db.prod:5432/app", "", ""},
		{"sqlcmd -S tcp:sql.prod,1444 -d app -Q 'select 1'", nil, "sqlserver://sql.prod:1444/app", "", ""},
		{"mongosh mongodb://m1,m2/app --eval 'db.x.find()'", nil, "mongodb://m1:27017/app mongodb://m2:27017/app", "", ""},
		{"mongosh --host rs0/m1:27017,m2:27018 --eval 'db.x.find()'", nil, "mongodb://m1:27017 mongodb://m2:27018", "", ""},
		{"mongorestore --uri mongodb://m.prod/app --drop dump", nil, "mongodb://m.prod:27017/app", "", ""},
		{"redis-cli -h cache.prod -n 2 GET k", nil, "redis://cache.prod:6379/2", "", ""},
		{"redis-cli -u redis://cache.prod:6380 GET k", nil, "redis://cache.prod:6380/0", "", ""},
		{"npx prisma migrate deploy", nil, "postgres://pooler.prod:6543/app", "", "APP_DIRECT in a .env file refers to another variable"},
		{"npx prisma migrate deploy", map[string]string{"APP_DB": "postgres://env.wins/app", "APP_DIRECT": "postgres://direct/app"}, "postgres://direct:5432/app postgres://env.wins:5432/app", "", ""},
		{"npx prisma db execute --url postgres://x.prod/app --file q.sql", nil, "postgres://x.prod:5432/app", "", ""},
		{"npx drizzle-kit push", map[string]string{"DRIZZLE_URL": "postgres://dz.prod/app"}, "postgres://dz.prod:5432/app", "", ""},
		{"bin/rails db:migrate", nil, "postgres://localhost:5432/app_dev", "", ""},
		{"bin/rails db:migrate", map[string]string{"RAILS_ENV": "production"}, "postgres://db1.prod:5432/app sqlite:" + filepath.Join(dir, "storage/cache.sqlite3"), "RAILS_ENV=production", ""},
		{"bundle exec rake db:drop RAILS_ENV=production", nil, "postgres://db1.prod:5432/app sqlite:" + filepath.Join(dir, "storage/cache.sqlite3"), "RAILS_ENV=production", ""},
		{"bin/rails db:migrate", map[string]string{"DATABASE_URL": "postgres://url.prod/app"}, "postgres://localhost:5432/app_dev postgres://url.prod:5432/app", "", ""},
		{"python manage.py migrate --settings app.settings.prod", nil, "", "settings app.settings.prod", ""},
		{"alembic upgrade head", nil, "postgres://alembic.prod:5432/app", "", ""},
		{"supabase db reset --linked", nil, "supabase://abcdefgh", "", ""},
		{"supabase db reset", nil, "postgres://localhost:54322/postgres", "", ""},
		{"supabase db push --db-url postgres://s.prod/postgres", nil, "postgres://s.prod:5432/postgres", "", ""},
		{"pscale branch delete app main", nil, "planetscale://app/main", "", ""},
		{"turso db destroy app-prod", nil, "turso://app-prod", "", ""},
		{"flyway -url=jdbc:postgresql://fw.prod/app clean", nil, "postgres://fw.prod:5432/app", "", ""},
		{"doppler run -- npx prisma migrate deploy", nil, "postgres://pooler.prod:6543/app", "", "APP_DIRECT in a .env file refers to another variable"},
		{"doppler run -- psql -c 'select 1'", nil, "", "", "PGHOST is set to a value that cannot be resolved statically"},
	}
	for _, c := range cases {
		targets, hints, unknown := target(t, dir, c.cmd, c.env)
		if got := strings.Join(targets, " "); got != c.targets {
			t.Errorf("%s: targets %q, want %q", c.cmd, got, c.targets)
		}
		if got := strings.Join(hints, " "); got != c.hints {
			t.Errorf("%s: hints %q, want %q", c.cmd, got, c.hints)
		}
		if unknown != c.unknown {
			t.Errorf("%s: unknown %q, want %q", c.cmd, unknown, c.unknown)
		}
	}
}

func TestDatabaseTargetFileWrittenEarlier(t *testing.T) {
	dir := t.TempDir()
	for _, cmd := range []string{
		"echo DATABASE_URL=postgres://db.prod/app > .env && npx prisma migrate reset --force",
		"cp ../prod.yml config/database.yml; bin/rails db:drop",
		"printf 'x' > supabase/.temp/project-ref && supabase db reset --linked",
	} {
		_, _, unknown := target(t, dir, cmd, nil)
		if !strings.Contains(unknown, "written by an earlier step") {
			t.Errorf("%s: unknown %q", cmd, unknown)
		}
	}
	// A file the command only reads is not a reason.
	if _, _, unknown := target(t, dir, "cat .env && npx prisma migrate reset --force", nil); unknown != "" {
		t.Errorf("read only: unknown %q", unknown)
	}
}

func TestDatabaseEnvIsUnknownUnderRunners(t *testing.T) {
	for _, cmd := range []string{"mise exec -- psql -c 'drop table t'", "direnv exec . psql -c 'drop table t'", "op run -- psql -c 'drop table t'"} {
		_, _, unknown := target(t, t.TempDir(), cmd, nil)
		if unknown == "" {
			t.Errorf("%s: the database should be unknown", cmd)
		}
	}
}

func TestDotenvValuesThatLookLikeVariables(t *testing.T) {
	for v, want := range map[string]bool{
		"postgres://u:pa$$word@db/app":     false,
		"postgres://u:${PW}@db/app":        false,
		"postgres://u:p@${DB_HOST}/app":    true,
		"postgres://u:p@db/${DB_NAME}":     true,
		"${DATABASE_URL}":                  true,
		"\x00postgres://u:p@$host/app":     false,
		"postgres://u:p@db/app?x=`whoami`": true,
	} {
		if got := refersToVar(v); got != want {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
	got := parseDotenv("A='postgres://$x/app'\nB=\"postgres://$y/app\"\n")
	if !strings.HasPrefix(got["A"], "\x00") || strings.HasPrefix(got["B"], "\x00") {
		t.Errorf("quoting: %q", got)
	}
}

// Wasp reads DATABASE_URL from .env.server in the project's root, the
// directory that holds .wasproot, wherever in the project it is run.
func TestWaspDatabaseTarget(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "src", "client"), 0o755)
	os.WriteFile(filepath.Join(dir, ".wasproot"), nil, 0o644)
	if targets, _, _ := target(t, filepath.Join(dir, "src", "client"), "wasp db reset", nil); len(targets) != 0 {
		t.Errorf("no .env.server: targets %q, want none (Wasp's own development database)", targets)
	}
	os.WriteFile(filepath.Join(dir, ".env.server"), []byte("DATABASE_URL=postgres://u:p@db.prod/app\n"), 0o644)
	for _, d := range []string{dir, filepath.Join(dir, "src", "client")} {
		targets, _, unknown := target(t, d, "wasp db migrate-dev", nil)
		if got := strings.Join(targets, " "); got != "postgres://db.prod:5432/app" || unknown != "" {
			t.Errorf("in %s: targets %q unknown %q", d, got, unknown)
		}
	}
	targets, _, _ := target(t, dir, "wasp db seed", map[string]string{"DATABASE_URL": "postgres://env.wins/app"})
	if got := strings.Join(targets, " "); !strings.Contains(got, "env.wins") {
		t.Errorf("the environment's DATABASE_URL is not read: %q", got)
	}
}

// Redwood's rw prisma reads api/db/schema.prisma and the root's .env, then
// .env.defaults, wherever in the project it is run.
func TestRedwoodDatabaseTarget(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "api", "db"), 0o755)
	os.MkdirAll(filepath.Join(dir, "web", "src"), 0o755)
	os.WriteFile(filepath.Join(dir, "redwood.toml"), nil, 0o644)
	os.WriteFile(filepath.Join(dir, "api", "db", "schema.prisma"), []byte("datasource db {\n  provider = \"postgresql\"\n  url = env(\"RW_DB\")\n}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".env.defaults"), []byte("RW_DB=postgres://localhost:5432/dev\n"), 0o644)
	for _, d := range []string{dir, filepath.Join(dir, "web", "src")} {
		targets, _, _ := target(t, d, "yarn rw prisma migrate reset --force", nil)
		if got := strings.Join(targets, " "); got != "postgres://localhost:5432/dev" {
			t.Errorf("in %s: targets %q, want the .env.defaults database", d, got)
		}
	}
	os.WriteFile(filepath.Join(dir, ".env"), []byte("RW_DB=postgres://db.prod/app\n"), 0o644)
	targets, _, _ := target(t, filepath.Join(dir, "web", "src"), "yarn rw prisma migrate reset --force", nil)
	if got := strings.Join(targets, " "); got != "postgres://db.prod:5432/app" {
		t.Errorf("targets %q, want .env to win over .env.defaults", got)
	}
	// rw --cwd names the project; --load-env-files loads files not read.
	elsewhere := t.TempDir()
	targets, _, _ = target(t, elsewhere, "yarn rw --cwd "+dir+" prisma migrate reset --force", nil)
	if got := strings.Join(targets, " "); got != "postgres://db.prod:5432/app" {
		t.Errorf("rw --cwd: targets %q", got)
	}
	if _, _, unknown := target(t, dir, "yarn rw --load-env-files .env.x prisma migrate reset --force", nil); unknown == "" {
		t.Error("rw --load-env-files leaves the database known")
	}
}
