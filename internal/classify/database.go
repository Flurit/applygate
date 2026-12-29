package classify

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Flurit/applygate/internal/shell"
)

// Database clients, ORM and migration tools, and the CLIs of hosted
// databases. A command that destroys data (DROP TABLE, prisma migrate reset,
// rails db:drop, FLUSHALL) is a Destroy; one that changes a schema or rows
// (a migration, an INSERT) is Mutating; one whose SQL is not on its command
// line or in a readable file is Dynamic; a query is ReadOnly. They are judged
// at the tier of the directory they run in: which database they reach is
// not looked at (docs/limits.md, Databases).

// dbPackages maps the package a runner starts (npx prisma, pnpm exec
// drizzle-kit) to the tool it is.
var dbPackages = map[string]string{
	"prisma": "prisma", "drizzle-kit": "drizzle-kit", "sequelize": "sequelize", "sequelize-cli": "sequelize",
	"typeorm": "typeorm", "typeorm-ts-node-commonjs": "typeorm", "typeorm-ts-node-esm": "typeorm", "knex": "knex",
	"supabase": "supabase", "@railway/cli": "railway", "neonctl": "neonctl", "neon": "neonctl", "turso": "turso", "@mikro-orm/cli": "mikro-orm",
	"mikro-orm": "mikro-orm",
}

// dbTools are the programs this file classifies.
var dbTools = toSet("psql", "pgcli", "mysql", "mariadb", "mycli", "sqlite3", "litecli", "usql", "sqlcmd", "cockroach",
	"mongosh", "mongo", "redis-cli", "valkey-cli", "dropdb", "createdb", "pg_restore", "mysqladmin", "mariadb-admin",
	"mongorestore", "mongoimport", "prisma", "drizzle-kit", "rails", "rake", "django", "alembic", "sequelize", "typeorm",
	"knex", "supabase", "flyway", "liquibase", "atlas", "neonctl", "pscale", "turso", "mikro-orm", "railway", "wasp")

// DatabaseTools are the program names the database rules read, for the
// lists of programs a repository config may not redeclare as a wrapper.
func DatabaseTools() []string {
	out := make([]string, 0, len(dbTools))
	for n := range dbTools {
		out = append(out, n)
	}
	return out
}

// dbProgram finds the database tool a command starts, through the runners
// that start one: npx prisma, pnpm exec prisma, yarn prisma, npm exec --
// prisma, bunx drizzle-kit, bundle exec rails, python manage.py, python -m
// django, django-admin. It returns the tool and its arguments.
func dbProgram(name string, args []shell.Word) (string, []shell.Word, bool) {
	if p, rest, ok := runnerPackage(name, args); ok {
		if t, ok := dbPackages[p]; ok {
			return t, rest, true
		}
		if rest, ok := redwoodPrisma(p, rest); ok {
			return "redwood", rest, true
		}
		return "", nil, false
	}
	first := func(r []shell.Word) string {
		if len(r) == 0 || !r[0].Resolved {
			return ""
		}
		return r[0].Text
	}
	switch name {
	case "bundle":
		if first(args) == "exec" && len(args) > 1 {
			if n := shell.ProgName(first(args[1:])); n == "rails" || n == "rake" {
				return n, args[2:], true
			}
		}
	case "python", "python3", "pypy3":
		if f := first(args); filepath.Base(f) == "manage.py" {
			return "django", args[1:], true
		}
		if first(args) == "-m" && len(args) > 1 {
			switch first(args[1:]) {
			case "django":
				return "django", args[2:], true
			case "alembic":
				return "alembic", args[2:], true
			}
		}
	case "django-admin", "manage.py":
		return "django", args, true
	}
	if rest, ok := redwoodPrisma(name, args); ok {
		return "redwood", rest, true
	}
	if dbTools[name] {
		return name, args, true
	}
	if t, ok := dbPackages[name]; ok {
		return t, args, true
	}
	return "", nil, false
}

// runnerPackage finds the npm package a runner starts and the arguments it
// gives it: npx P, bunx P, pnpm dlx|exec P, npm exec -- P, and yarn P or
// pnpm P, which run the package's binary when no script has that name (a
// script is followed by the analysis before this). The version is left out.
func runnerPackage(name string, args []shell.Word) (string, []shell.Word, bool) {
	sub := ""
	if len(args) > 0 && args[0].Resolved {
		sub = args[0].Text
	}
	r := args
	switch name {
	case "npx", "bunx", "pnpx":
	case "pnpm", "yarn", "bun":
		if sub != "dlx" && sub != "x" && sub != "exec" {
			return sub, args[min(1, len(args)):], sub != ""
		}
		r = args[1:]
	case "npm":
		if sub != "exec" && sub != "x" {
			return "", nil, false
		}
		r = args[1:]
	default:
		return "", nil, false
	}
	skip := false
	for i, w := range r {
		if !w.Resolved {
			return "", nil, false
		}
		if skip {
			// The value of -p/--package: the package to install, not
			// the command to run.
			skip = false
			continue
		}
		if w.Text == "-p" || w.Text == "--package" || w.Text == "--registry" || w.Text == "--cache" || w.Text == "--userconfig" || w.Text == "--node-options" {
			skip = true
			continue
		}
		if w.Text == "--" || strings.HasPrefix(w.Text, "-") {
			continue
		}
		p := w.Text
		if j := strings.LastIndex(p, "@"); j > 0 {
			p = p[:j]
		}
		return p, r[i+1:], true
	}
	return "", nil, false
}

// redwoodPrisma recognises RedwoodJS's "rw prisma ARGS" (yarn rw, yarn
// redwood, npx @redwoodjs/cli), which runs prisma ARGS with the project's
// schema. Other rw commands are not database commands here.
func redwoodPrisma(name string, args []shell.Word) ([]shell.Word, bool) {
	switch name {
	case "rw", "redwood", "@redwoodjs/cli":
	default:
		return nil, false
	}
	// Redwood's global options come first: rw --cwd web prisma ...
	for i := 0; i < len(args); i++ {
		w := args[i]
		switch {
		case !w.Resolved:
			return nil, false
		case w.Text == "prisma":
			return args[i+1:], true
		case w.Text == "--cwd":
			i++
		case w.Text == "--load-env-files":
			// It takes one or more file names.
			for i+1 < len(args) && args[i+1].Text != "prisma" && !strings.HasPrefix(args[i+1].Text, "-") {
				i++
			}
		case strings.HasPrefix(w.Text, "-"):
		default:
			return nil, false
		}
	}
	return nil, false
}

// dbFlags are the options of the database tools that take a value: the
// word after one is not a subcommand.
var dbFlags = toSet("-h", "--host", "-p", "--port", "-U", "--username", "-u", "--user", "-d", "--dbname", "--database", "-W",
	"--schema", "--name", "-n", "--url", "--from-url", "--to-url", "--from-schema-datamodel", "--from-schema-datasource",
	"--from-migrations", "--to-migrations", "--to-schema-datamodel", "--shadow-database-url", "--config", "-c", "--file", "-f",
	"--env", "-e", "--environment", "--settings", "--pythonpath", "--project-ref", "--db-url", "--workdir", "--profile",
	"--org", "--project-id", "--branch", "--migrations-path", "--seed", "--to", "--dataSource", "-x", "--connection",
	"--knexfile", "--knexpath", "--cwd", "--env-file", "--dir", "--format", "--output", "-o", "--db", "--a", "-a", "--auth",
	"--socket", "-S", "--defaults-file", "--login-path", "--host-port", "--tls", "--password", "--uri", "-i", "--database-url",
	"--changelog-file", "--changeLogFile", "--url-file", "--locations", "--schemas", "--revision", "--sql", "--tag", "--count")

// dbWords returns the positional words: not options, not an option's value.
// unresolved is set when a word is not known when the command is checked.
func dbWords(args []shell.Word) (pos []string, unresolved bool) {
	skip := false
	for _, w := range args {
		if skip {
			skip = false
			continue
		}
		if !w.Resolved {
			if strings.HasPrefix(w.Prefix, "-") {
				continue
			}
			return pos, true
		}
		t := w.Text
		if t == "--" {
			continue
		}
		if strings.HasPrefix(t, "-") {
			if !strings.Contains(t, "=") && dbFlags[t] {
				skip = true
			}
			continue
		}
		pos = append(pos, t)
	}
	return pos, false
}

// dbOpt is the value of an option, "--name V" or "--name=V"; set reports
// whether the option is there at all.
func dbOpt(args []shell.Word, names ...string) (val string, set, resolved bool) {
	for i, w := range args {
		for _, n := range names {
			if v, ok := strings.CutPrefix(w.Text, n+"="); ok && strings.HasPrefix(n, "--") {
				return v, true, w.Resolved
			}
			if w.Text == n {
				if i+1 < len(args) {
					return args[i+1].Text, true, args[i+1].Resolved
				}
				return "", true, true
			}
			// -cSQL, -fFILE: a short option joined to its value.
			if len(n) == 2 && n[0] == '-' && n[1] != '-' && len(w.Text) > 2 && strings.HasPrefix(w.Text, n) && !strings.HasPrefix(w.Text, "--") {
				return w.Text[2:], true, w.Resolved
			}
		}
	}
	return "", false, true
}

func hasDBFlag(args []shell.Word, names ...string) bool {
	for _, w := range args {
		for _, n := range names {
			if w.Text == n || strings.HasPrefix(w.Text, n+"=") {
				return true
			}
		}
	}
	return false
}

// databaseActions classifies a database command. ok is false when name is
// not one.
func databaseActions(base Action, name string, args []shell.Word, inv shell.Invocation) (Action, bool) {
	a, ok := databaseAction(base, name, args, inv)
	if ok {
		tool, rest, _ := dbProgram(name, args)
		pos, _ := dbWords(rest)
		if tool == "cockroach" && len(rest) > 0 {
			rest = rest[1:]
		}
		a.DB = dbTarget(tool, rest, pos, inv)
	}
	return a, ok
}

func databaseAction(base Action, name string, args []shell.Word, inv shell.Invocation) (Action, bool) {
	tool, rest, ok := dbProgram(name, args)
	if !ok {
		return Action{}, false
	}
	a := base
	a.Engine = tool
	set := func(c Class, sub, why string) (Action, bool) {
		if c == "" {
			return Action{}, false
		}
		a.Class, a.Sub, a.Why = c, sub, why
		return a, true
	}
	pos, unresolved := dbWords(rest)
	sub := strings.Join(pos[:min(2, len(pos))], " ")
	// The words that name what the tool does: two for prisma migrate reset
	// or supabase db reset, one for the others.
	need := 1
	switch tool {
	case "prisma", "redwood", "supabase", "atlas", "neonctl", "pscale", "turso", "railway", "wasp":
		need = 2
	}
	if unresolved && len(pos) < need && !sqlClient(tool) && tool != "redis-cli" && tool != "valkey-cli" && tool != "mongosh" && tool != "mongo" {
		return set(Dynamic, sub, tool+"'s subcommand is not known when the command is checked")
	}
	switch tool {
	case "psql", "pgcli", "mysql", "mariadb", "mycli", "sqlite3", "litecli", "usql", "sqlcmd", "cockroach":
		return sqlClientAction(a, tool, rest, inv)
	case "mongosh", "mongo":
		return mongoAction(a, tool, rest, inv)
	case "redis-cli", "valkey-cli":
		return redisAction(a, tool, rest, inv)
	case "dropdb":
		return set(Destroy, "dropdb", "dropdb deletes a database")
	case "createdb":
		return set(Mutating, "createdb", "createdb creates a database")
	case "pg_restore":
		if hasDBFlag(rest, "-c", "--clean") {
			return set(Destroy, "pg_restore --clean", "pg_restore --clean drops the objects it restores first")
		}
		if hasDBFlag(rest, "-d", "--dbname") {
			return set(Mutating, "pg_restore", "pg_restore writes into a database")
		}
		return set(ReadOnly, "pg_restore", "")
	case "mysqladmin", "mariadb-admin":
		for _, p := range pos {
			switch strings.ToLower(p) {
			case "drop":
				return set(Destroy, "drop", tool+" drop deletes a database")
			case "shutdown", "create", "flush-hosts", "flush-logs", "flush-privileges", "flush-tables", "kill", "password", "reload", "refresh", "start-replica", "stop-replica", "start-slave", "stop-slave":
				return set(Mutating, p, tool+" "+p)
			}
		}
		return set(ReadOnly, sub, "")
	case "mongorestore", "mongoimport":
		if hasDBFlag(rest, "--drop") {
			return set(Destroy, tool+" --drop", tool+" --drop drops each collection before it loads it")
		}
		return set(Mutating, tool, tool+" writes into a database")
	case "prisma", "redwood":
		return prismaAction(a, rest, pos, inv.Dir)
	case "drizzle-kit":
		return drizzleAction(a, rest, pos)
	case "rails", "rake":
		return railsAction(a, tool, rest, pos, inv)
	case "django":
		return djangoAction(a, pos, rest)
	}
	return ormAction(a, tool, rest, pos)
}

func sqlClient(tool string) bool {
	switch tool {
	case "psql", "pgcli", "mysql", "mariadb", "mycli", "sqlite3", "litecli", "usql", "sqlcmd", "cockroach":
		return true
	}
	return false
}

// sqlClientAction classifies a SQL client by the SQL it is given: in an
// option (-c, -e, --execute, -Q), in a file (-f, -i), as sqlite3's
// arguments after the database, or on standard input.
func sqlClientAction(a Action, tool string, args []shell.Word, inv shell.Invocation) (Action, bool) {
	d := dialectSQL
	switch tool {
	case "psql", "pgcli", "usql", "cockroach":
		d = dialectPsql
	case "mysql", "mariadb", "mycli":
		d = dialectMySQL
	case "sqlite3", "litecli":
		d = dialectSQLite
	}
	if tool == "cockroach" {
		// Only cockroach sql runs SQL; its other subcommands manage nodes.
		if len(args) == 0 || args[0].Text != "sql" {
			return Action{}, false
		}
		args = args[1:]
	}
	var r sqlResult
	seen := false
	text := func(s string, resolved bool, where string) {
		seen = true
		if !resolved {
			r.add(Dynamic, "the SQL "+where+" is not known when the command is checked")
			return
		}
		x := sqlScan(s, d, inv.Dir, 0)
		r.add(x.Class, x.Why)
	}
	file := func(p string, resolved bool) {
		seen = true
		if p == "-" && strings.TrimSpace(inv.Stdin) != "" {
			x := sqlScan(inv.Stdin, d, inv.Dir, 0)
			r.add(x.Class, x.Why)
			return
		}
		if !resolved || p == "-" {
			r.add(Dynamic, "the SQL file is not known when the command is checked")
			return
		}
		x := sqlFile(absPath(inv.Dir, p, ""), d, 0)
		a.ReadsFile = absPath(inv.Dir, p, "")
		r.add(x.Class, x.Why)
	}
	// The options that carry SQL, and those that name a SQL file: long
	// names, and the short letter (getopt clusters such as -Atc 'SQL').
	type opt struct {
		long  []string
		short byte
	}
	var execO, fileO opt
	valued := ""
	switch tool {
	case "psql", "pgcli":
		execO, fileO, valued = opt{[]string{"--command"}, 'c'}, opt{[]string{"--file"}, 'f'}, "cdfhpUvPTFRLo"
	case "usql":
		execO, fileO, valued = opt{[]string{"--command"}, 'c'}, opt{[]string{"--file"}, 'f'}, "cfhoPvJ"
	case "mysql", "mariadb", "mycli":
		execO, valued = opt{[]string{"--execute"}, 'e'}, "ehuPDSOp"
	case "sqlcmd":
		execO, fileO, valued = opt{[]string{"-Q", "-q"}, 0}, opt{[]string{"-i"}, 0}, ""
	case "cockroach":
		execO, fileO = opt{[]string{"--execute"}, 'e'}, opt{[]string{"--file"}, 'f'}
	case "sqlite3", "litecli":
		execO = opt{[]string{"-cmd", "--cmd", "--execute"}, 'e'}
	}
	for i := 0; i < len(args); i++ {
		w := args[i]
		next := func() (string, bool) {
			if i+1 < len(args) {
				return args[i+1].Text, args[i+1].Resolved
			}
			return "", true
		}
		for _, o := range []struct {
			o   opt
			sql bool
		}{{execO, true}, {fileO, false}} {
			use := func(v string, res bool) {
				if o.sql {
					text(v, res, "on the command line")
				} else {
					file(v, res)
				}
			}
			for _, l := range o.o.long {
				if w.Text == l {
					use(next())
				} else if v, ok := strings.CutPrefix(w.Text, l+"="); ok && strings.HasPrefix(l, "--") {
					use(v, w.Resolved)
				}
			}
			if o.o.short == 0 || len(w.Text) < 2 || w.Text[0] != '-' || w.Text[1] == '-' {
				continue
			}
			// A cluster: letters up to one that takes a value; the rest of
			// the word, or the next word, is that value.
			for k := 1; k < len(w.Text); k++ {
				c := w.Text[k]
				if c == o.o.short {
					if k+1 < len(w.Text) {
						use(w.Text[k+1:], w.Resolved)
					} else {
						use(next())
					}
					break
				}
				if strings.IndexByte(valued, c) >= 0 || !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
					break
				}
			}
		}
	}
	if tool == "sqlite3" || tool == "litecli" {
		// sqlite3 [OPTIONS] FILENAME [SQL]...: every argument after the
		// database is SQL to run.
		valued := toSet("-cmd", "--cmd", "-init", "--init", "-separator", "-newline", "-nullvalue", "-vfs", "-maxsize", "-lookaside", "-pagecache", "-heap", "-mmap", "-escape", "-e", "--execute")
		var p []shell.Word
		for i := 0; i < len(args); i++ {
			w := args[i]
			if w.Resolved && strings.HasPrefix(w.Text, "-") {
				if valued[w.Text] {
					i++
				}
				continue
			}
			p = append(p, w)
		}
		if init, ok, res := dbOpt(args, "-init", "--init"); ok {
			file(init, res)
		}
		for _, w := range p[min(1, len(p)):] {
			text(w.Text, w.Resolved, "given after the database")
		}
	}
	if v, ok, _ := dbOpt(args, "-o", "--output"); ok && strings.HasPrefix(strings.TrimSpace(v), "|") {
		r.add(Dynamic, "its output is piped to a program ("+strings.TrimSpace(v)+")")
	}
	if v, ok, _ := dbOpt(args, "--pager"); ok && v != "" && v != "cat" && v != "less" && v != "more" {
		r.add(Dynamic, "--pager runs "+v)
	}
	for _, w := range args {
		// -l lists databases, --version and --help print and exit.
		if w.Text == "-l" || w.Text == "--list" || w.Text == "--version" || w.Text == "-V" || w.Text == "--help" || w.Text == "-?" {
			seen = true
		}
	}
	if !seen {
		if strings.TrimSpace(inv.Stdin) != "" {
			x := sqlScan(inv.Stdin, d, inv.Dir, 0)
			r.add(x.Class, x.Why)
		} else {
			r.add(Dynamic, tool+" reads its SQL from standard input or a prompt, which the hook does not see")
		}
	}
	if r.Class == "" {
		r.Class = ReadOnly
	}
	a.Class, a.Sub, a.Why = r.Class, "sql", prefixed(tool, r.Why, "runs a query")
	return a, true
}

// mongoAction classifies mongosh by the JavaScript it runs: --eval, a .js
// file, or standard input.
func mongoAction(a Action, tool string, args []shell.Word, inv shell.Invocation) (Action, bool) {
	var r sqlResult
	seen := false
	js := func(s, where string, resolved bool) {
		seen = true
		if !resolved {
			r.add(Dynamic, "the script "+where+" is not known when the command is checked")
			return
		}
		c, why := mongoScript(s)
		r.add(c, why)
	}
	for i, w := range args {
		switch {
		case w.Text == "--eval" && i+1 < len(args):
			js(args[i+1].Text, "given to --eval", args[i+1].Resolved)
		case strings.HasPrefix(w.Text, "--eval="):
			js(strings.TrimPrefix(w.Text, "--eval="), "given to --eval", w.Resolved)
		case w.Resolved && strings.HasSuffix(w.Text, ".js") && !strings.HasPrefix(w.Text, "-"):
			seen = true
			p := absPath(inv.Dir, w.Text, "")
			b, ok := readText(p)
			if !ok {
				r.add(Dynamic, "the script "+w.Text+" cannot be read")
				continue
			}
			a.ReadsFile = p
			c, why := mongoScript(b)
			r.add(c, why)
		case w.Text == "--version" || w.Text == "--help":
			seen = true
		}
	}
	if !seen {
		if strings.TrimSpace(inv.Stdin) != "" {
			c, why := mongoScript(inv.Stdin)
			r.add(c, why)
		} else {
			r.add(Dynamic, tool+" reads its commands from standard input or a prompt, which the hook does not see")
		}
	}
	if r.Class == "" {
		r.Class = ReadOnly
	}
	a.Class, a.Sub, a.Why = r.Class, "eval", prefixed(tool, r.Why, "runs a query")
	return a, true
}

// mongoScript says what mongosh JavaScript does, by the methods it names.
func mongoScript(s string) (Class, string) {
	low := strings.ToLower(s)
	// mongosh runs Node.js: a script that loads modules or starts processes
	// can do anything.
	for _, p := range []string{"require(", "import(", "child_process", "process.", "spawn(", "exec("} {
		if strings.Contains(low, p) {
			return Dynamic, "the script uses " + strings.TrimSuffix(p, "(") + ", which can run other programs"
		}
	}
	compact := strings.Join(strings.Fields(low), "")
	for _, p := range []string{"dropdatabase", ".drop(", "dropcollection", "deletemany({})", "deletemany()", ".remove({})", ".remove()", "updatemany({},", "replaceall"} {
		if strings.Contains(compact, p) {
			return Destroy, "the script calls " + strings.Trim(p, ".(){},") + ", which removes or overwrites every document"
		}
	}
	for _, p := range []string{"insert", "update", "delete", "remove", "replace", "drop", "rename", "create", "bulkwrite", "$out", "$merge", "runcommand", "admincommand", "shutdown", "load(", "eval(", "getsiblingdb"} {
		if strings.Contains(low, p) {
			return Mutating, "the script calls " + strings.Trim(p, "($") + ", which changes data or runs other code"
		}
	}
	return ReadOnly, ""
}

// redisRead are the Redis commands that only read.
var redisRead = toSet("GET", "MGET", "KEYS", "SCAN", "TYPE", "TTL", "PTTL", "EXISTS", "INFO", "PING", "HGET", "HGETALL", "HKEYS",
	"HVALS", "HLEN", "HMGET", "HEXISTS", "HSCAN", "LRANGE", "LLEN", "LINDEX", "SMEMBERS", "SCARD", "SISMEMBER", "SSCAN", "ZRANGE",
	"ZRANGEBYSCORE", "ZREVRANGE", "ZCARD", "ZSCORE", "ZRANK", "ZSCAN", "DBSIZE", "STRLEN", "GETRANGE", "XRANGE", "XREVRANGE",
	"XLEN", "XINFO", "MEMORY", "OBJECT", "LASTSAVE", "TIME", "ECHO", "SLOWLOG", "LATENCY", "COMMAND", "ROLE", "DUMP", "BITCOUNT",
	"GETBIT", "PFCOUNT", "RANDOMKEY", "SRANDMEMBER", "SUBSCRIBE", "PSUBSCRIBE", "MONITOR", "SELECT", "AUTH", "HELLO", "CLIENT")

// redisAction classifies redis-cli by the command it sends.
func redisAction(a Action, tool string, args []shell.Word, inv shell.Invocation) (Action, bool) {
	valued := toSet("-h", "-p", "-s", "-a", "--user", "--pass", "-u", "-n", "-r", "-i", "-d", "--cacert", "--cacertdir", "--cert",
		"--key", "--sni", "--tls-ciphers", "--tls-ciphersuites", "--pattern", "--count", "--quoted-pattern", "--memkeys-samples", "--intrinsic-latency", "--rdb", "--functions-rdb", "--replica")
	var cmd []shell.Word
	for i := 0; i < len(args); i++ {
		w := args[i]
		if w.Resolved && strings.HasPrefix(w.Text, "-") {
			switch w.Text {
			case "--eval":
				a.Class, a.Sub, a.Why = Dynamic, "--eval", tool+" --eval runs a Lua script, which the hook does not read"
				return a, true
			case "--pipe":
				a.Class, a.Sub, a.Why = Dynamic, "--pipe", tool+" --pipe sends the commands on standard input, which the hook does not read"
				return a, true
			case "--scan", "--bigkeys", "--memkeys", "--hotkeys", "--latency", "--latency-history", "--latency-dist", "--stat", "--version", "--help", "--rdb", "--functions-rdb":
				a.Class, a.Sub, a.Why = ReadOnly, w.Text, tool+" "+w.Text
				return a, true
			}
			if valued[w.Text] {
				i++
			}
			continue
		}
		cmd = args[i:]
		break
	}
	if len(cmd) == 0 {
		if strings.TrimSpace(inv.Stdin) == "" {
			a.Class, a.Sub, a.Why = Dynamic, "", tool+" reads its commands from standard input or a prompt, which the hook does not see"
			return a, true
		}
		var r sqlResult
		for _, line := range strings.Split(inv.Stdin, "\n") {
			if f := strings.Fields(line); len(f) > 0 {
				c, why := redisCommand(strings.ToUpper(f[0]), f[1:])
				r.add(c, why)
			}
		}
		if r.Class == "" {
			r.Class = ReadOnly
		}
		a.Class, a.Sub, a.Why = r.Class, "", prefixed(tool, r.Why, "sends read commands")
		return a, true
	}
	if !cmd[0].Resolved {
		a.Class, a.Sub, a.Why = Dynamic, "", tool+": the command is not known when it is checked"
		return a, true
	}
	var rest []string
	for _, w := range cmd[1:] {
		rest = append(rest, w.Text)
	}
	c, why := redisCommand(strings.ToUpper(cmd[0].Text), rest)
	a.Class, a.Sub, a.Why = c, strings.ToLower(cmd[0].Text), prefixed(tool, why, "runs "+strings.ToUpper(cmd[0].Text))
	return a, true
}

func redisCommand(c string, args []string) (Class, string) {
	switch c {
	case "FLUSHALL", "FLUSHDB":
		return Destroy, c + " deletes every key"
	case "SHUTDOWN":
		for _, x := range args {
			if strings.EqualFold(x, "NOSAVE") {
				return Destroy, "SHUTDOWN NOSAVE stops the server and loses what was not saved"
			}
		}
		return Mutating, "SHUTDOWN stops the server"
	case "EVAL", "EVALSHA", "EVAL_RO", "FCALL", "FUNCTION", "SCRIPT":
		return Dynamic, c + " runs a script the hook does not read"
	case "CONFIG":
		if len(args) > 0 && strings.EqualFold(args[0], "GET") {
			return ReadOnly, ""
		}
		return Mutating, "CONFIG " + strings.Join(args[:min(1, len(args))], "")
	case "CLUSTER", "DEBUG", "REPLICAOF", "SLAVEOF", "MIGRATE", "RESTORE", "MOVE", "SWAPDB", "BGREWRITEAOF", "BGSAVE", "SAVE", "ACL":
		return Mutating, c
	}
	if redisRead[c] {
		return ReadOnly, ""
	}
	return Mutating, c + " changes data"
}

// prismaAction classifies the Prisma CLI.
func prismaAction(a Action, args []shell.Word, pos []string, dir string) (Action, bool) {
	set := func(c Class, sub, why string) (Action, bool) {
		a.Class, a.Sub, a.Why = c, sub, why
		return a, true
	}
	p0, p1 := at(pos, 0), at(pos, 1)
	sub := strings.TrimSpace(p0 + " " + p1)
	switch p0 {
	case "migrate":
		switch p1 {
		case "reset":
			return set(Destroy, sub, "prisma migrate reset drops the database and every row in it")
		case "deploy":
			return set(Mutating, sub, "prisma migrate deploy applies migrations to the database")
		case "dev":
			return set(Mutating, sub, "prisma migrate dev changes the database and may offer to reset it")
		case "resolve":
			return set(Mutating, sub, "prisma migrate resolve rewrites the database's migration history")
		case "diff":
			if hasDBFlag(args, "--shadow-database-url") {
				// The shadow database is emptied and rebuilt: given a real
				// database, its rows are gone (AI Incident Database 1676).
				return set(Destroy, sub, "prisma migrate diff --shadow-database-url resets the shadow database it is given")
			}
			return set(ReadOnly, sub, "")
		case "status":
			return set(ReadOnly, sub, "")
		}
		return set(Mutating, sub, "prisma "+sub)
	case "db":
		switch p1 {
		case "push":
			if hasDBFlag(args, "--force-reset") {
				return set(Destroy, sub+" --force-reset", "prisma db push --force-reset drops the database and every row in it")
			}
			if hasDBFlag(args, "--accept-data-loss") {
				return set(Destroy, sub+" --accept-data-loss", "prisma db push --accept-data-loss applies schema changes that drop data")
			}
			return set(Mutating, sub, "prisma db push changes the schema without a migration")
		case "execute":
			if v, ok, res := dbOpt(args, "--file"); ok {
				if !res {
					return set(Dynamic, sub, "the SQL file is not known when the command is checked")
				}
				v = absPath(dir, v, "")
				x := sqlFile(v, dialectSQL, 0)
				a.ReadsFile = v
				return set(maxClass(x.Class, Mutating), sub, "prisma db execute: "+x.Why)
			}
			return set(Dynamic, sub, "prisma db execute --stdin reads SQL the hook does not see")
		case "seed":
			return set(Mutating, sub, "prisma db seed writes rows")
		case "pull":
			return set(ReadOnly, sub, "")
		}
		return set(Mutating, sub, "prisma "+sub)
	case "studio":
		return set(Mutating, p0, "prisma studio opens an editor for the database's rows")
	}
	return set(ReadOnly, sub, "")
}

// drizzleAction classifies drizzle-kit. drop removes a migration file, not
// data.
func drizzleAction(a Action, args []shell.Word, pos []string) (Action, bool) {
	p0 := at(pos, 0)
	switch p0 {
	case "push", "push:pg", "push:mysql", "push:sqlite":
		if hasDBFlag(args, "--force") {
			a.Class, a.Sub, a.Why = Destroy, p0+" --force", "drizzle-kit push --force accepts every change that drops data without asking"
			return a, true
		}
		a.Class, a.Sub, a.Why = Mutating, p0, "drizzle-kit push changes the schema without a migration"
		return a, true
	case "migrate":
		a.Class, a.Sub, a.Why = Mutating, p0, "drizzle-kit migrate applies migrations to the database"
		return a, true
	case "studio":
		a.Class, a.Sub, a.Why = Mutating, p0, "drizzle-kit studio opens an editor for the database's rows"
		return a, true
	}
	a.Class, a.Sub, a.Why = ReadOnly, p0, ""
	return a, true
}

// railsTasks are the Rails tasks that destroy data.
var railsDestroy = toSet("db:drop", "db:drop:all", "db:reset", "db:schema:load", "db:structure:load", "db:purge", "db:purge:all",
	"db:truncate_all", "db:seed:replant", "db:migrate:reset", "db:rollback", "db:migrate:down", "db:migrate:redo", "db:test:purge",
	"db:fixtures:load", "db:setup")

func railsAction(a Action, tool string, args []shell.Word, pos []string, inv shell.Invocation) (Action, bool) {
	note := ""
	if inv.Env["DISABLE_DATABASE_ENVIRONMENT_CHECK"] != "" {
		note = "; DISABLE_DATABASE_ENVIRONMENT_CHECK turns off Rails's own check against this in production"
	}
	worst := sqlResult{}
	for i, p := range pos {
		t := strings.TrimSuffix(p, "!")
		switch {
		case railsDestroy[t]:
			worst.add(Destroy, tool+" "+t+" removes data"+note)
		case strings.HasPrefix(t, "db:") && (strings.Contains(t, "migrate") || strings.Contains(t, "seed") || t == "db:create" || t == "db:prepare" || t == "db:schema:cache:dump" || strings.HasPrefix(t, "db:encryption")):
			worst.add(Mutating, tool+" "+t+" changes the database")
		case t == "dbconsole" || tool == "rails" && i == 0 && t == "db":
			worst.add(Dynamic, "rails dbconsole opens a SQL prompt, which the hook does not see")
		}
		if tool == "rails" && i == 0 && (t == "runner" || t == "r" || t == "console" || t == "c") {
			code, what := inv.Stdin, "the code on standard input"
			if t == "runner" || t == "r" {
				code, what = at(pos, 1), "its code"
				if strings.HasSuffix(code, ".rb") {
					f := absPath(inv.Dir, code, "")
					if s, ok := readText(f); ok {
						code, what = s, code
						a.ReadsFile = f
					}
				}
			}
			c, why := appCode(code)
			if strings.TrimSpace(code) == "" {
				c, why = Dynamic, "rails "+t+" runs Ruby with the application's database, and "+what+" is not known"
			} else if why != "" {
				why = "rails " + t + ": " + why
			}
			worst.add(c, why)
			break
		}
	}
	if worst.Class == "" {
		return Action{}, false
	}
	a.Class, a.Sub, a.Why = worst.Class, strings.Join(pos[:min(2, len(pos))], " "), worst.Why
	return a, true
}

func djangoAction(a Action, pos []string, args []shell.Word) (Action, bool) {
	p0 := at(pos, 0)
	switch p0 {
	case "flush", "reset_db":
		a.Class, a.Sub, a.Why = Destroy, p0, "manage.py "+p0+" deletes every row in the database"
	case "migrate":
		if len(pos) >= 3 && pos[2] == "zero" {
			a.Class, a.Sub, a.Why = Destroy, "migrate "+pos[1]+" zero", "manage.py migrate "+pos[1]+" zero unapplies every migration of the app, dropping its tables"
		} else if len(pos) >= 3 {
			a.Class, a.Sub, a.Why = Mutating, "migrate", "manage.py migrate to "+pos[2]+" may unapply migrations"
		} else {
			a.Class, a.Sub, a.Why = Mutating, "migrate", "manage.py migrate applies migrations to the database"
		}
	case "loaddata", "createsuperuser", "changepassword", "createcachetable", "remove_stale_contenttypes", "clearsessions":
		a.Class, a.Sub, a.Why = Mutating, p0, "manage.py "+p0+" writes to the database"
	case "dbshell":
		a.Class, a.Sub, a.Why = Dynamic, p0, "manage.py dbshell opens a SQL prompt, which the hook does not see"
	case "shell", "shell_plus", "runscript":
		code, _, res := dbOpt(args, "-c", "--command")
		if !res {
			code = ""
		}
		if c, why := appCode(code); strings.TrimSpace(code) != "" {
			a.Class, a.Sub, a.Why = c, p0, "manage.py "+p0+": "+firstNonEmpty(why, "runs Python that reads the database")
		} else {
			a.Class, a.Sub, a.Why = Dynamic, p0, "manage.py "+p0+" runs Python with the application's database, which the hook does not read"
		}
	default:
		return Action{}, false
	}
	return a, true
}

// ormAction classifies the other migration tools and the hosted-database
// CLIs by their subcommand.
func ormAction(a Action, tool string, args []shell.Word, pos []string) (Action, bool) {
	p0, p1 := at(pos, 0), at(pos, 1)
	destroy := func(why string) (Action, bool) {
		a.Class, a.Sub, a.Why = Destroy, strings.TrimSpace(p0+" "+p1), why
		return a, true
	}
	change := func(why string) (Action, bool) {
		a.Class, a.Sub, a.Why = Mutating, strings.TrimSpace(p0+" "+p1), why
		return a, true
	}
	switch tool {
	case "alembic":
		switch p0 {
		case "downgrade":
			return destroy("alembic downgrade runs down-migrations, which drop tables and columns")
		case "upgrade", "stamp", "merge":
			return change("alembic " + p0 + " changes the database")
		}
	case "sequelize":
		switch p0 {
		case "db:drop", "db:migrate:undo", "db:migrate:undo:all", "db:seed:undo", "db:seed:undo:all":
			return destroy("sequelize " + p0 + " removes data")
		case "db:migrate", "db:seed", "db:seed:all", "db:create":
			return change("sequelize " + p0 + " changes the database")
		}
	case "typeorm":
		switch p0 {
		case "schema:drop", "migration:revert":
			return destroy("typeorm " + p0 + " removes data")
		case "schema:sync":
			return destroy("typeorm schema:sync drops the columns and tables the entities no longer have, without asking")
		case "migration:run":
			return change("typeorm migration:run applies migrations")
		case "query":
			x := sqlScan(p1, dialectSQL, "", 0)
			a.Class, a.Sub, a.Why = maxClass(x.Class, ReadOnly), "query", "typeorm query: "+x.Why
			return a, true
		}
	case "knex":
		switch p0 {
		case "migrate:rollback", "migrate:down":
			return destroy("knex " + p0 + " runs down-migrations, which drop tables and columns")
		case "migrate:latest", "migrate:up", "seed:run":
			return change("knex " + p0 + " changes the database")
		}
	case "mikro-orm":
		switch p0 {
		case "schema:drop", "schema:fresh", "migration:fresh", "migration:down":
			return destroy("mikro-orm " + p0 + " removes data")
		case "schema:update", "schema:create", "migration:up", "seeder:run":
			return change("mikro-orm " + p0 + " changes the database")
		}
	case "wasp":
		// Wasp runs Prisma on the project's database: db reset is prisma
		// migrate reset, db migrate-dev is prisma migrate dev. Its other
		// commands (start, build, deploy) are not database commands here.
		switch {
		case p0 == "db" && p1 == "reset":
			return destroy("wasp db reset drops the database and every row in it, then applies the migrations again")
		case p0 == "db" && p1 == "migrate-dev":
			return change("wasp db migrate-dev changes the database and may offer to reset it")
		case p0 == "db" && p1 == "seed":
			return change("wasp db seed writes rows")
		case p0 == "db" && p1 == "studio":
			return change("wasp db studio opens an editor for the database's rows")
		case p0 == "db" && p1 == "start", p0 == "start" && p1 == "db":
			a.Class, a.Sub, a.Why = ReadOnly, strings.TrimSpace(p0+" "+p1), "starts the local development database"
			return a, true
		case p0 == "db":
			return change("wasp " + strings.TrimSpace(p0+" "+p1))
		}
	case "supabase":
		switch {
		case p0 == "db" && p1 == "reset":
			if hasDBFlag(args, "--linked", "--db-url") {
				return destroy("supabase db reset --linked deletes every row of the linked project's database")
			}
			return change("supabase db reset rebuilds the local database")
		case p0 == "db" && p1 == "push":
			return change("supabase db push applies migrations to the linked project")
		case p0 == "projects" && p1 == "delete", p0 == "branches" && p1 == "delete":
			return destroy("supabase " + p0 + " delete deletes a project and its database")
		case p0 == "migration" && p1 == "repair", p0 == "seed":
			return change("supabase " + p0 + " " + p1 + " changes the database")
		}
	case "flyway":
		switch p0 {
		case "clean":
			return destroy("flyway clean drops every object in the schemas it manages")
		case "undo":
			return destroy("flyway undo reverts migrations, which drops what they made")
		case "migrate", "repair", "baseline":
			return change("flyway " + p0 + " changes the database")
		}
	case "liquibase":
		l := strings.ToLower(p0)
		switch {
		case l == "drop-all" || l == "dropall":
			return destroy("liquibase drop-all drops every object in the database")
		case strings.HasPrefix(l, "rollback") && !strings.HasSuffix(l, "sql"):
			return destroy("liquibase " + p0 + " reverts changes, which drops what they made")
		case strings.HasPrefix(l, "update") && !strings.HasSuffix(l, "sql"), l == "changelog-sync", l == "changelogsync", l == "tag", l == "mark-next-changeset-ran":
			return change("liquibase " + p0 + " changes the database")
		}
	case "atlas":
		switch {
		case p0 == "schema" && p1 == "clean":
			return destroy("atlas schema clean drops every object in the schema")
		case p0 == "migrate" && p1 == "down":
			return destroy("atlas migrate down reverts migrations, which drops what they made")
		case p0 == "schema" && p1 == "apply":
			if hasDBFlag(args, "--auto-approve") {
				return change("atlas schema apply --auto-approve applies schema changes without showing them, drops included")
			}
			return change("atlas schema apply changes the schema")
		case p0 == "migrate" && p1 == "apply":
			return change("atlas migrate apply applies migrations")
		}
	case "neonctl":
		if p1 == "delete" || p1 == "reset" || p1 == "restore" {
			return destroy("neonctl " + p0 + " " + p1 + " deletes or overwrites a database")
		}
		if p1 == "create" || p1 == "update" || p1 == "set-default" || p1 == "rename" {
			return change("neonctl " + p0 + " " + p1)
		}
	case "pscale":
		if p1 == "delete" {
			return destroy("pscale " + p0 + " delete deletes a database or branch")
		}
		if p0 == "shell" {
			a.Class, a.Sub, a.Why = Dynamic, "shell", "pscale shell opens a SQL prompt, which the hook does not see"
			return a, true
		}
		if p1 == "create" || p0 == "deploy-request" && p1 == "deploy" {
			return change("pscale " + p0 + " " + p1)
		}
	case "railway":
		// A volume holds a service's data: deleting it deletes the data.
		if p0 == "volume" && p1 == "delete" {
			return destroy("railway volume delete deletes a volume and the data on it")
		}
	case "turso":
		if p0 == "db" && (p1 == "destroy" || p1 == "delete") {
			return destroy("turso db destroy deletes a database")
		}
		if p0 == "db" && p1 == "shell" {
			if len(pos) >= 4 {
				x := sqlScan(pos[3], dialectSQLite, "", 0)
				a.Class, a.Sub, a.Why = x.Class, "db shell", "turso db shell: "+x.Why
				return a, true
			}
			a.Class, a.Sub, a.Why = Dynamic, "db shell", "turso db shell opens a SQL prompt, which the hook does not see"
			return a, true
		}
	}
	return Action{}, false
}

// prefixed names the tool in front of why, once.
func prefixed(tool, why, none string) string {
	switch {
	case why == "":
		return tool + " " + none
	case strings.HasPrefix(why, tool+" "):
		return why
	}
	return tool + ": " + why
}

// IsDatabase reports whether engine is one of the database tools.
func IsDatabase(engine string) bool { return dbTools[engine] || engine == "redwood" }

func at(s []string, i int) string {
	if i < len(s) {
		return s[i]
	}
	return ""
}

func maxClass(a, b Class) Class {
	if sqlRank(a) >= sqlRank(b) {
		return a
	}
	return b
}

var (
	appDestroy = regexp.MustCompile(`(?i)\b(delete_all|destroy_all|drop_table|drop_database|drop_schema|truncate|purge|flush)\b|\.(objects\.all\(\)|all\(\))\.delete\(|\b(drop|truncate)\s+(table|database|schema)\b|\bdelete\s+from\s+\w+\s*["')]`)
	appWrite   = regexp.MustCompile(`(?i)\b(update_all|update_column|update_columns|insert_all|upsert_all|delete|destroy|save!?|create!?|update!?|bulk_create|bulk_update|execute|exec_query|raw|cursor|migrate|insert|delete_by|destroy_by)\b`)
	appEscape  = regexp.MustCompile(`(?i)\b(system|exec|spawn|popen|subprocess|os\.system|eval|instance_eval|class_eval|send|public_send|require|load|import|__import__|getattr|open)\b|` + "`")
)

// appCode classifies code run with an application's database connection
// (rails runner, manage.py shell -c): calls that remove rows or tables are
// a destroy, other writes a change, and code that can run other code or
// call methods by name is dynamic.
func appCode(code string) (Class, string) {
	switch {
	case appDestroy.MatchString(code):
		return Destroy, "the code removes rows or tables (" + appDestroy.FindString(code) + ")"
	case appEscape.MatchString(code):
		return Dynamic, "the code can run other code (" + appEscape.FindString(code) + ")"
	case appWrite.MatchString(code):
		return Mutating, "the code writes to the database (" + appWrite.FindString(code) + ")"
	}
	return ReadOnly, ""
}
