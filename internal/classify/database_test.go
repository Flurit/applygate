package classify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Flurit/applygate/internal/shell"
)

// dbClass is the class of a command's database action, "" when it has none.
func dbClass(t *testing.T, cmd, dir string, env map[string]string) (Class, string) {
	t.Helper()
	for _, a := range classify(t, cmd, dir, env) {
		if IsDatabase(a.Engine) {
			return a.Class, a.Why
		}
	}
	return "", ""
}

func TestDatabaseCommands(t *testing.T) {
	cases := []struct {
		cmd  string
		want Class
	}{
		// SQL clients: the SQL decides.
		{`psql "$DATABASE_URL" -c 'DROP TABLE users'`, Destroy},
		{`psql -c 'drop table if exists users cascade'`, Destroy},
		{`psql -c 'DROP DATABASE app'`, Destroy},
		{`psql -c 'DROP SCHEMA public CASCADE'`, Destroy},
		{`psql -c 'TRUNCATE users'`, Destroy},
		{`psql -c 'DELETE FROM users'`, Destroy},
		{`psql -c 'delete from users where id = 4'`, Mutating},
		{`psql -c 'DELETE FROM users WHERE true'`, Destroy},
		{`psql -c 'DELETE FROM users WHERE 1=1'`, Destroy},
		{`psql -c 'UPDATE users SET admin = true'`, Destroy},
		{`psql -c 'UPDATE users SET admin = true WHERE id = 1'`, Mutating},
		{`psql -c 'UPDATE users SET a = (SELECT b FROM c WHERE d)'`, Destroy},
		{`psql -c 'ALTER TABLE users DROP COLUMN email'`, Destroy},
		{`psql -c 'ALTER TABLE users DROP email'`, Destroy},
		{`psql -c 'ALTER TABLE users DROP CONSTRAINT users_pkey'`, Mutating},
		{`psql -c 'ALTER TABLE users ADD COLUMN age int'`, Mutating},
		{`psql -c 'CREATE INDEX i ON users (email)'`, Mutating},
		{`psql -c 'DROP INDEX i'`, Mutating},
		{`psql -c 'INSERT INTO users VALUES (1)'`, Mutating},
		{`psql -c 'select count(*) from users'`, ReadOnly},
		{`psql -Atc 'select 1' "$DATABASE_URL"`, ReadOnly},
		{`psql -Atc 'drop table users'`, Destroy},
		{`psql -cTRUNCATE\ users`, Destroy},
		{`psql --command='DROP TABLE users'`, Destroy},
		{`psql -c 'EXPLAIN DELETE FROM users'`, ReadOnly},
		{`psql -c 'EXPLAIN ANALYZE DELETE FROM users'`, Destroy},
		{`psql -c 'WITH d AS (DELETE FROM users RETURNING *) SELECT count(*) FROM d'`, Destroy},
		{`psql -c 'SELECT * FROM users FOR UPDATE'`, ReadOnly},
		{`psql -c 'CREATE TABLE a (id int REFERENCES b ON DELETE CASCADE ON UPDATE CASCADE)'`, Mutating},
		{`psql -c 'GRANT SELECT, UPDATE, DELETE, TRUNCATE ON users TO app'`, Mutating},
		{`psql -c 'INSERT INTO t VALUES (1) ON CONFLICT (id) DO UPDATE SET x = 1'`, Mutating},
		{`psql -c "SELECT 'DROP TABLE users'"`, ReadOnly},
		{`psql -c 'SELECT 1 -- DROP TABLE users'`, ReadOnly},
		{`psql -c 'SELECT 1; /* DROP TABLE users */'`, ReadOnly},
		{`psql -c "SELECT 'a\'; DROP TABLE users; --'"`, Destroy},
		{`psql -c 'DO $$ BEGIN EXECUTE $q$DROP TABLE users$q$; END $$'`, Destroy},
		{`psql -c "DO \$\$ BEGIN EXECUTE 'TRUNCATE users'; END \$\$"`, Destroy},
		{`psql -c 'CREATE FUNCTION f() RETURNS void AS $$ DELETE FROM users $$ LANGUAGE sql'`, Destroy},
		{`psql -c "SELECT 'DROP TABLE ' || tablename FROM pg_tables \gexec"`, Destroy},
		{`psql -c 'select 1 \gexec'`, Dynamic},
		{`psql -c '\! rm -rf /'`, Dynamic},
		{`psql -c "\o | sh"`, Dynamic},
		{`psql -c "COPY t TO PROGRAM 'sh'"`, Dynamic},
		{`psql -c "COPY t FROM '/tmp/x.csv'"`, Mutating},
		{`psql -c '\dt'`, ReadOnly},
		{`psql -o '|sh' -c 'select 1'`, Dynamic},
		{`psql "$DATABASE_URL"`, Dynamic},
		{`psql -c "$SQL"`, Dynamic},
		{`psql -l`, ReadOnly},
		{`psql <<'EOF'
DROP TABLE users;
EOF`, Destroy},
		{`psql <<< 'select 1'`, ReadOnly},
		{`echo 'TRUNCATE users' | psql`, Destroy},
		{`mysql -e 'DROP DATABASE app'`, Destroy},
		{`mysql -e 'select 1'`, ReadOnly},
		{`mysql app -e '/*!50000 DROP TABLE users */'`, Destroy},
		{`mysql -e 'RESET MASTER'`, Destroy},
		{`mysql -e 'system rm -rf /'`, Dynamic},
		{`mysql app`, Dynamic},
		{`mariadb --execute='TRUNCATE t'`, Destroy},
		{`sqlite3 app.db 'DELETE FROM users'`, Destroy},
		{`sqlite3 app.db 'select * from users'`, ReadOnly},
		{`sqlite3 app.db '.tables'`, ReadOnly},
		{`sqlite3 app.db '.shell rm x'`, Dynamic},
		{`sqlite3 app.db '.restore backup.db'`, Destroy},
		{`sqlite3 -cmd 'DROP TABLE t' app.db`, Destroy},
		{`sqlite3 app.db`, Dynamic},
		{`sqlcmd -Q 'DROP TABLE t'`, Destroy},
		{`cockroach sql -e 'DROP DATABASE app'`, Destroy},
		{`cockroach node ls`, ""},
		{`mongosh --eval 'db.dropDatabase()'`, Destroy},
		{`mongosh "$MONGO_URL" --eval 'db.users.deleteMany({})'`, Destroy},
		{`mongosh --eval 'db.users.deleteMany({ banned: true })'`, Mutating},
		{`mongosh --eval 'db.users.find().count()'`, ReadOnly},
		{`mongosh --eval "require('child_process').execSync('id')"`, Dynamic},
		{`mongosh`, Dynamic},
		{`redis-cli FLUSHALL`, Destroy},
		{`redis-cli -n 2 flushdb`, Destroy},
		{`redis-cli -h cache.internal GET k`, ReadOnly},
		{`redis-cli DEL k`, Mutating},
		{`redis-cli SHUTDOWN NOSAVE`, Destroy},
		{`redis-cli --scan --pattern 'user:*'`, ReadOnly},
		{`redis-cli EVAL 'return 1' 0`, Dynamic},
		{`redis-cli`, Dynamic},
		{`dropdb app`, Destroy},
		{`pg_restore --clean -d app dump.sql`, Destroy},
		{`pg_restore -d app dump.sql`, Mutating},
		{`mysqladmin -u root drop app`, Destroy},
		{`mongorestore --drop dump/`, Destroy},
		// ORM and migration tools, directly and through runners.
		{`npx prisma migrate reset --force`, Destroy},
		{`npx prisma@6 migrate reset`, Destroy},
		{`pnpm exec prisma migrate reset --force`, Destroy},
		{`pnpm dlx prisma migrate reset`, Destroy},
		{`yarn prisma migrate reset`, Destroy},
		{`bunx prisma migrate reset`, Destroy},
		{`npm exec -- prisma migrate reset`, Destroy},
		{`./node_modules/.bin/prisma migrate reset`, Destroy},
		{`npx prisma db push --accept-data-loss`, Destroy},
		{`npx prisma db push --force-reset`, Destroy},
		{`npx prisma db push`, Mutating},
		{`npx prisma migrate deploy`, Mutating},
		{`npx prisma migrate dev --name init`, Mutating},
		{`npx prisma migrate diff --from-migrations prisma/migrations --to-schema-datamodel prisma/schema.prisma --shadow-database-url "$PROD"`, Destroy},
		{`npx prisma migrate diff --from-empty --to-schema-datamodel prisma/schema.prisma`, ReadOnly},
		{`npx prisma generate`, ReadOnly},
		{`npx prisma migrate status`, ReadOnly},
		{`npx prisma db execute --stdin`, Dynamic},
		{`npx prisma $CMD reset`, Dynamic},
		{`npx drizzle-kit push --force`, Destroy},
		{`npx drizzle-kit push`, Mutating},
		{`npx drizzle-kit migrate`, Mutating},
		{`npx drizzle-kit drop`, ReadOnly},
		{`npx drizzle-kit generate`, ReadOnly},
		{`yarn rw prisma migrate reset --force`, Destroy},
		{`yarn redwood prisma db push --accept-data-loss`, Destroy},
		{`npx @redwoodjs/cli prisma migrate reset`, Destroy},
		{`yarn rw prisma migrate dev`, Mutating},
		{`yarn rw prisma db seed`, Mutating},
		{`yarn rw prisma generate`, ReadOnly},
		{`yarn rw prisma $X`, Dynamic},
		{`yarn rw --cwd web prisma migrate reset --force`, Destroy},
		{`yarn rw --cwd=web prisma db push`, Mutating},
		{`yarn rw --load-env-files .env.prod .env.x prisma migrate reset`, Destroy},
		{`yarn rw build`, ""},
		{`wasp db reset`, Destroy},
		{`wasp db migrate-dev --name init`, Mutating},
		{`wasp db seed devSeed`, Mutating},
		{`wasp db studio`, Mutating},
		{`wasp db start`, ReadOnly},
		{`wasp start db`, ReadOnly},
		{`wasp db $X`, Dynamic},
		{`bundle exec rails db:drop`, Destroy},
		{`bin/rails db:reset`, Destroy},
		{`bin/rails db:schema:load`, Destroy},
		{`rails db:migrate`, Mutating},
		{`bin/rake db:rollback STEP=3`, Destroy},
		{`bin/rails db:migrate db:seed`, Mutating},
		{`bin/rails dbconsole`, Dynamic},
		{`bin/rails routes`, ""},
		{`python manage.py flush --noinput`, Destroy},
		{`python3 manage.py migrate`, Mutating},
		{`python manage.py migrate shop zero`, Destroy},
		{`python manage.py dbshell`, Dynamic},
		{`python manage.py runserver`, ""},
		{`django-admin flush`, Destroy},
		{`uv run python manage.py flush`, Destroy},
		{`alembic downgrade base`, Destroy},
		{`alembic upgrade head`, Mutating},
		{`python -m alembic downgrade -1`, Destroy},
		{`npx sequelize-cli db:drop`, Destroy},
		{`npx sequelize db:migrate`, Mutating},
		{`npx typeorm schema:drop`, Destroy},
		{`npx typeorm schema:sync`, Destroy},
		{`npx typeorm migration:run`, Mutating},
		{`npx knex migrate:rollback --all`, Destroy},
		{`npx knex migrate:latest`, Mutating},
		{`supabase db reset --linked`, Destroy},
		{`supabase db reset`, Mutating},
		{`npx supabase db push`, Mutating},
		{`supabase projects delete abcd`, Destroy},
		{`flyway clean`, Destroy},
		{`flyway -url=jdbc:x migrate`, Mutating},
		{`liquibase drop-all`, Destroy},
		{`liquibase update`, Mutating},
		{`liquibase update-sql`, ""},
		{`atlas schema clean -u "$URL"`, Destroy},
		{`atlas schema apply --auto-approve -u "$URL" --to file://schema.hcl`, Mutating},
		{`neonctl branches delete main`, Destroy},
		{`pscale database delete app`, Destroy},
		{`turso db destroy app`, Destroy},
		{`railway volume delete vol_123 --yes`, Destroy},
		{`railway up`, ""},
		// Not database commands.
		{`npx eslint .`, ""},
		{`pnpm test`, ""},
		{`yarn`, ""},
		{`pnpm`, ""},
		{`bun`, ""},
		{`python app.py`, ""},
	}
	for _, c := range cases {
		got, why := dbClass(t, c.cmd, "/w", nil)
		if got != c.want {
			t.Errorf("%s\n  got %q (%s), want %q", c.cmd, got, why, c.want)
		}
	}
}

func TestDatabaseWhyNamesTheStatement(t *testing.T) {
	for cmd, want := range map[string]string{
		`psql -c 'DROP TABLE users'`:       "DROP TABLE users",
		`psql -c 'DELETE FROM orders'`:     "every row of orders",
		`npx prisma migrate reset --force`: "prisma migrate reset",
		`redis-cli FLUSHALL`:               "FLUSHALL",
	} {
		if _, why := dbClass(t, cmd, "/w", nil); !strings.Contains(why, want) {
			t.Errorf("%s: why %q does not name %q", cmd, why, want)
		}
	}
	_, why := dbClass(t, `DISABLE_DATABASE_ENVIRONMENT_CHECK=1 bin/rails db:drop`, "/w", nil)
	if !strings.Contains(why, "DISABLE_DATABASE_ENVIRONMENT_CHECK") {
		t.Errorf("the check Rails was told to skip is not named: %s", why)
	}
}

func TestDatabaseSQLFiles(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"seed.sql":    "INSERT INTO users VALUES (1);\n",
		"wipe.sql":    "-- clean up\nTRUNCATE users;\n",
		"outer.sql":   "\\i wipe.sql\n",
		"script.js":   "db.users.drop()\n",
		"mysql.sql":   "source wipe.sql\n",
		"sqlite.sql":  ".read wipe.sql\n",
		"readonly.js": "db.users.find()\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		cmd  string
		want Class
	}{
		{`psql -f seed.sql`, Mutating},
		{`psql -f wipe.sql`, Destroy},
		{`psql -f outer.sql`, Destroy},
		{`psql -f missing.sql`, Dynamic},
		{`psql -f "$F"`, Dynamic},
		{`mongosh script.js`, Destroy},
		{`mongosh readonly.js`, ReadOnly},
		{`mysql -e 'source mysql.sql'`, Destroy},
		{`sqlite3 app.db '.read sqlite.sql'`, Destroy},
		{`npx prisma db execute --file wipe.sql`, Destroy},
		{`npx prisma db execute --file seed.sql`, Mutating},
		// What an earlier step writes is not what is on disk now.
		{`echo 'select 1' > seed.sql && psql -f seed.sql`, Dynamic},
		{`cp wipe.sql seed.sql; psql -f seed.sql`, Dynamic},
	} {
		if got, why := dbClass(t, c.cmd, dir, nil); got != c.want {
			t.Errorf("%s\n  got %q (%s), want %q", c.cmd, got, why, c.want)
		}
	}
}

func TestSQLScanDoesNotFollowIncludesForever(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.sql"), []byte("\\i a.sql\n"), 0o644)
	if r := sqlFile(filepath.Join(dir, "a.sql"), dialectPsql, 0); r.Class != Dynamic {
		t.Errorf("a file that includes itself: got %q (%s), want dynamic", r.Class, r.Why)
	}
}

func TestDestructiveDatabaseTargetNames(t *testing.T) {
	for name, want := range map[string]bool{
		"db:reset": true, "reset-db": true, "db:drop": true, "drop-database": true, "truncate": true,
		"database:purge": true, "flush_data": true, "schema:clean": true,
		"db:migrate": false, "reset": false, "dropdown": false, "build": false, "db:seed": false,
		"lint:data": false, "test:db": false,
	} {
		got := destructiveTarget([]shell.Word{{Text: name, Resolved: true}}, Options{}) != ""
		if got != want {
			t.Errorf("%s: destructive = %v, want %v", name, got, want)
		}
	}
}

func TestDatabaseWalkthroughGaps(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "wipe.rb"), []byte("User.destroy_all\n"), 0o644)
	for cmd, want := range map[string]Class{
		// psql replaces :name before the server sees it.
		`psql -v q='drop table users' -c ':q'`:        Dynamic,
		`psql -c "\set q 'drop table users'" -c ':q'`: Dynamic,
		`psql -c "select :'name'"`:                    Dynamic,
		`psql -c 'select 1::int, a[1:n] from t'`:      ReadOnly,
		`psql -c 'select x from t where a = :1'`:      ReadOnly,
		// Functions that write or run other SQL.
		`psql -c "select dblink_exec('dbname=x', 'drop table users')"`: Destroy,
		`psql -c "select dblink('dbname=x', 'select 1')"`:              Dynamic,
		`psql -c 'select lo_unlink(1)'`:                                Destroy,
		`psql -c 'select pg_terminate_backend(42)'`:                    Mutating,
		// -p names the package to install, not the command.
		`npx -p prisma prisma migrate reset --force`: Destroy,
		`npx --package=prisma prisma migrate reset`:  Destroy,
		`npx -p prisma@6 -p dotenv prisma generate`:  ReadOnly,
		`./manage.py flush --noinput`:                Destroy,
		// Code run with the application's database connection.
		`bin/rails runner 'User.delete_all'`:                                      Destroy,
		`bin/rails r 'ActiveRecord::Base.connection.execute("drop table users")'`: Destroy,
		`bin/rails runner 'puts User.count'`:                                      ReadOnly,
		`bin/rails runner 'User.find(1).update!(admin: true)'`:                    Mutating,
		`bin/rails runner 'User.send(params[:m])'`:                                Dynamic,
		`bin/rails runner wipe.rb`:                                                Destroy,
		`bin/rails console`:                                                       Dynamic,
		`python3 manage.py shell -c 'User.objects.all().delete()'`:                Destroy,
		`python3 manage.py shell -c 'print(User.objects.count())'`:                ReadOnly,
		`python3 manage.py shell`:                                                 Dynamic,
	} {
		if got, why := dbClass(t, cmd, dir, nil); got != want {
			t.Errorf("%s: %s (%s), want %s", cmd, got, why, want)
		}
	}
}
