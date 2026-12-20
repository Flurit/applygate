package classify

import (
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Flurit/applygate/internal/shell"
)

// DBTarget is what a database command says about the database it reaches:
// on its command line, in the tool's own configuration files, and in the
// environment variables and .env files the tool reads. Policy resolves it
// against the environment the command runs with (ResolveDatabase) and
// matches the result against the config's databases: and name hints.
type DBTarget struct {
	// URLs are connection strings and targets already known: from the
	// command line or a configuration file, normalized (NormalizeDatabase).
	URLs []string
	// Scheme, Host, Port and Name are the parts the command line gives;
	// HostVar, PortVar and NameVar are the environment variables the tool
	// reads a part from when the command line does not give it.
	Scheme, Host, Port, Name  string
	HostVar, PortVar, NameVar string
	DefaultHost               string
	// Parts is set when the tool connects by parts (psql -h, mysql -h):
	// the target is built from them when no URL is given.
	Parts bool
	// URLVars are the environment variables that hold a connection string
	// the tool reads. Each is a target: prisma reads url and directUrl.
	URLVars []string
	// Dotenv holds the values the tool loads from .env files, for URLVars
	// and HintVars; a variable already in the environment wins, as dotenv
	// does not override.
	Dotenv map[string]string
	// HintVars are variables whose value names an environment
	// (RAILS_ENV, DJANGO_SETTINGS_MODULE); Hints are such values already
	// known. Both are matched against name hints only.
	HintVars []string
	Hints    []string
	// ByName holds targets that depend on a named environment (a Rails
	// environment's entry in config/database.yml): Name selects one, else
	// the first of NameVars that is set, else NameDefault.
	ByName      map[string][]string
	SelectName  string
	SelectVars  []string
	NameDefault string
	// Files are the files read to find the target; one that an earlier
	// step of the same command writes makes it unknown.
	Files []string
	// Unknown says why the target cannot be told.
	Unknown string
}

var defaultPorts = map[string]string{"postgres": "5432", "mysql": "3306", "mongodb": "27017", "redis": "6379", "sqlserver": "1433"}

// schemeAliases normalize the scheme of a connection string.
var schemeAliases = map[string]string{
	"postgres": "postgres", "postgresql": "postgres", "pg": "postgres", "pgsql": "postgres", "cockroachdb": "postgres",
	"cockroach": "postgres", "crdb": "postgres", "redshift": "postgres", "prisma+postgres": "postgres",
	"mysql": "mysql", "mariadb": "mysql", "my": "mysql", "maria": "mysql", "mysql2": "mysql", "aurora": "mysql",
	"mongodb": "mongodb", "mongodb+srv": "mongodb+srv", "mongo": "mongodb",
	"redis": "redis", "rediss": "redis", "valkey": "redis", "valkeys": "redis",
	"sqlserver": "sqlserver", "mssql": "sqlserver", "ms": "sqlserver",
	"sqlite": "sqlite", "sqlite3": "sqlite", "sq": "sqlite", "file": "sqlite", "libsql": "libsql",
}

// NormalizeDatabase turns a connection string into one or more targets of
// the form scheme://host:port/name, with no user name, password or query;
// sqlite:/abs/path for a sqlite file. ok is false when s is not one.
func NormalizeDatabase(s, dir string) ([]string, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "jdbc:")
	if s == "" {
		return nil, false
	}
	// Go MySQL DSN: user:pass@tcp(host:port)/db.
	if i := strings.Index(s, "@tcp("); i >= 0 && !strings.Contains(s, "://") {
		rest := s[i+5:]
		hp, db, _ := strings.Cut(rest, ")")
		host, port := splitHostPort(hp)
		db = strings.TrimPrefix(db, "/")
		db, _, _ = strings.Cut(db, "?")
		return []string{join("mysql", host, port, db)}, true
	}
	// libpq key=value connection strings: host=db port=5432 dbname=app.
	if !strings.Contains(s, "://") && strings.Contains(s, "=") && !strings.Contains(s, ";") {
		kv := map[string]string{}
		for _, f := range strings.Fields(s) {
			if k, v, ok := strings.Cut(f, "="); ok {
				kv[strings.ToLower(k)] = strings.Trim(v, `'"`)
			}
		}
		if svc := kv["service"]; svc != "" {
			return []string{"pgservice://" + strings.ToLower(svc)}, true
		}
		_, hasHost := kv["host"]
		_, hasAddr := kv["hostaddr"]
		if _, ok := kv["dbname"]; !ok && !hasHost && !hasAddr {
			return nil, false
		}
		out := pgParts(kv["host"], kv["port"], kv["dbname"])
		if hasAddr {
			// hostaddr is where libpq connects; host is then only a name.
			out = append(out, pgParts(kv["hostaddr"], kv["port"], kv["dbname"])...)
		}
		return out, true
	}
	scheme, rest, ok := strings.Cut(s, "://")
	if !ok {
		// sqlite:path, file:path.
		if sc, p, ok := strings.Cut(s, ":"); ok && (sc == "sqlite" || sc == "file" || sc == "sqlite3") && p != "" {
			return []string{sqliteTarget(p, dir)}, true
		}
		return nil, false
	}
	sc, known := schemeAliases[strings.ToLower(scheme)]
	if !known {
		sc = strings.ToLower(scheme)
	}
	if sc == "sqlite" {
		p, _, _ := strings.Cut(rest, "?")
		if p == "" || p == ":memory:" {
			return nil, false
		}
		return []string{sqliteTarget(p, dir)}, true
	}
	// sqlserver://host:port;database=app or ?database=app.
	if sc == "sqlserver" {
		hp, params, _ := strings.Cut(rest, ";")
		hp, q, _ := strings.Cut(hp, "?")
		if at := strings.LastIndex(hp, "@"); at >= 0 {
			hp = hp[at+1:]
		}
		hp, _, _ = strings.Cut(hp, "/")
		host, port := splitHostPort(hp)
		db := ""
		for _, kv := range strings.FieldsFunc(params+"&"+q, func(r rune) bool { return r == ';' || r == '&' }) {
			if k, v, ok := strings.Cut(kv, "="); ok && (strings.EqualFold(k, "database") || strings.EqualFold(k, "databaseName")) {
				db = v
			}
		}
		return []string{join(sc, host, port, db)}, true
	}
	authority, path, _ := strings.Cut(rest, "/")
	path, query, _ := strings.Cut(path, "?")
	if a, q, ok := strings.Cut(authority, "?"); ok {
		authority, query = a, q
	}
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = authority[at+1:]
	}
	name, _ := url.PathUnescape(path)
	vals, _ := url.ParseQuery(query)
	if h := vals.Get("host"); h != "" && authority == "" {
		// postgres:///app?host=/var/run/postgresql or ?host=db.
		authority = h
		if p := vals.Get("port"); p != "" {
			authority += ":" + p
		}
	}
	if h := vals.Get("hostaddr"); h != "" {
		authority += "," + h
		if authority[0] == ',' {
			authority = authority[1:]
		}
	}
	if n := vals.Get("dbname"); n != "" && name == "" {
		name = n
	}
	if sc == "redis" && name == "" {
		name = "0"
	}
	var out []string
	for _, hp := range strings.Split(authority, ",") {
		host, port := splitHostPort(hp)
		if u, err := url.PathUnescape(host); err == nil {
			host = u
		}
		out = append(out, join(sc, host, port, name))
	}
	return out, true
}

func pgParts(host, port, db string) []string {
	var out []string
	for _, h := range strings.Split(host, ",") {
		out = append(out, join("postgres", h, port, db))
	}
	return out
}

func splitHostPort(hp string) (string, string) {
	if h, p, err := net.SplitHostPort(hp); err == nil {
		return h, p
	}
	return strings.Trim(hp, "[]"), ""
}

// join builds scheme://host:port/name. A socket path or an empty host is
// this machine: localhost, which is matched like any other host (an SSH
// tunnel makes a remote database local).
func join(scheme, host, port, name string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || strings.HasPrefix(host, "/") || host == "127.0.0.1" || host == "::1" {
		host = "localhost"
	}
	if port == "" && scheme != "mongodb+srv" {
		port = defaultPorts[scheme]
	}
	if _, err := strconv.Atoi(port); err != nil {
		port = ""
	}
	t := scheme + "://" + host
	if strings.Contains(host, ":") {
		t = scheme + "://[" + host + "]"
	}
	if port != "" {
		t += ":" + port
	}
	if name != "" {
		t += "/" + name
	}
	return t
}

func sqliteTarget(p, dir string) string {
	p, _, _ = strings.Cut(p, "?")
	p = strings.TrimPrefix(p, "//")
	if !filepath.IsAbs(p) && dir != "" {
		p = filepath.Join(dir, p)
	}
	return "sqlite:" + filepath.Clean(p)
}

// dbTarget reads the target of a database command: tool is the tool
// dbProgram found, args its arguments, pos their positional words.
func dbTarget(tool string, args []shell.Word, pos []string, inv shell.Invocation) *DBTarget {
	t := &DBTarget{}
	dir := inv.Dir
	opt := func(names ...string) string {
		v, set, res := dbOpt(args, names...)
		if set && !res {
			t.Unknown = names[0] + " is not known when the command is checked"
			return ""
		}
		return v
	}
	url := func(v string) {
		if v == "" {
			return
		}
		if u, ok := NormalizeDatabase(v, dir); ok {
			t.URLs = append(t.URLs, u...)
		}
	}
	// The first positional word, when it is resolved: a database name or a
	// connection string.
	// letters are the short options that take a value, for getopt
	// clusters such as psql -Atc 'SQL'.
	firstPos := func(skip toSkip, letters string) (string, bool) {
		for i := 0; i < len(args); i++ {
			w := args[i]
			if !w.Resolved {
				if strings.HasPrefix(w.Prefix, "-") {
					continue
				}
				t.Unknown = "the database it connects to is not known when the command is checked"
				return "", false
			}
			if strings.HasPrefix(w.Text, "-") {
				switch {
				case strings.Contains(w.Text, "="):
				case skip[w.Text]:
					i++
				case letters != "" && len(w.Text) > 2 && w.Text[1] != '-':
					for k := 1; k < len(w.Text); k++ {
						if strings.IndexByte(letters, w.Text[k]) >= 0 {
							if k == len(w.Text)-1 {
								i++
							}
							break
						}
					}
				}
				continue
			}
			return w.Text, true
		}
		return "", false
	}
	parts := func(scheme, hostVar, portVar, nameVar string) {
		t.Parts, t.Scheme, t.HostVar, t.PortVar, t.NameVar, t.DefaultHost = true, scheme, hostVar, portVar, nameVar, "localhost"
	}
	switch tool {
	case "psql", "pgcli", "dropdb", "createdb", "pg_restore":
		parts("postgres", "PGHOST", "PGPORT", "PGDATABASE")
		t.Host, t.Port = opt("-h", "--host"), opt("-p", "--port")
		d := opt("-d", "--dbname", "--maintenance-db")
		if d == "" && tool != "pg_restore" {
			d, _ = firstPos(pgValued, "cdfhpUvPTFRLoEOD")
		}
		if strings.Contains(d, "://") || strings.Contains(d, "=") {
			url(d)
		} else {
			t.Name = d
		}
	case "mysql", "mariadb", "mycli", "mysqladmin", "mariadb-admin":
		parts("mysql", "MYSQL_HOST", "MYSQL_TCP_PORT", "")
		t.Host, t.Port, t.Name = opt("-h", "--host"), opt("-P", "--port"), opt("-D", "--database")
		if tool != "mysqladmin" && tool != "mariadb-admin" && t.Name == "" {
			if d, ok := firstPos(mysqlValued, "ehuPDSO"); ok {
				if strings.Contains(d, "://") {
					url(d)
				} else {
					t.Name = d
				}
			}
		} else if i := slices.Index(pos, "drop"); i >= 0 && i+1 < len(pos) {
			t.Name = pos[i+1]
		}
		if f := opt("--defaults-file", "--defaults-extra-file", "--login-path"); f != "" {
			t.Hints = append(t.Hints, f)
		}
	case "sqlite3", "litecli":
		if f, ok := firstPos(sqliteValued, ""); ok {
			url("sqlite:" + f)
		}
	case "usql":
		if u, ok := firstPos(toSkip(toSet("-c", "--command", "-f", "--file", "-o", "--out", "-v", "--set", "-P", "--pset", "-J")), "cfoPvJ"); ok {
			url(u)
		}
	case "sqlcmd":
		parts("sqlserver", "SQLCMDSERVER", "", "SQLCMDDBNAME")
		s := opt("-S", "--server")
		s = strings.TrimPrefix(strings.TrimPrefix(s, "tcp:"), "np:")
		h, p, _ := strings.Cut(s, ",")
		h, _, _ = strings.Cut(h, `\`)
		t.Host, t.Port, t.Name = h, p, opt("-d", "--database-name")
	case "cockroach":
		parts("postgres", "", "", "")
		t.URLVars = []string{"COCKROACH_URL"}
		url(opt("--url"))
		h, p := splitHostPort(opt("--host"))
		t.Host, t.Port, t.Name = h, p, opt("-d", "--database")
		t.DefaultHost, t.Port = "localhost", firstNonEmpty(t.Port, "26257")
	case "mongosh", "mongo", "mongorestore", "mongoimport", "mongodump", "mongoexport":
		parts("mongodb", "", "", "")
		url(opt("--uri"))
		h := opt("--host", "-h")
		if strings.Contains(h, "/") {
			// --host rs0/h1:27017,h2:27017
			_, h, _ = strings.Cut(h, "/")
		}
		db := opt("--db", "-d")
		if hs := strings.Split(h, ","); len(hs) > 1 {
			for _, x := range hs {
				hh, pp := splitHostPort(x)
				t.URLs = append(t.URLs, join("mongodb", hh, pp, db))
			}
			h = ""
		}
		hh, pp := splitHostPort(h)
		t.Host, t.Port, t.Name = hh, firstNonEmpty(opt("--port"), pp), db
		if tool == "mongosh" || tool == "mongo" {
			if f, ok := firstPos(mongoValued, ""); ok && !strings.HasSuffix(f, ".js") {
				if strings.Contains(f, "://") {
					url(f)
				} else {
					// host/db, host:port/db or db.
					hp, db, slash := strings.Cut(f, "/")
					if slash {
						hh, pp := splitHostPort(hp)
						t.Host, t.Port, t.Name = hh, pp, db
					} else {
						t.Name = f
					}
				}
			}
		}
	case "redis-cli", "valkey-cli":
		parts("redis", "", "", "")
		url(opt("-u"))
		t.Host, t.Port, t.Name = opt("-h"), opt("-p"), firstNonEmpty(opt("-n"), "0")
	case "prisma":
		prismaTarget(t, args, dir)
	case "redwood":
		redwoodTarget(t, args, dir, inv.Args)
	case "drizzle-kit":
		drizzleTarget(t, args, dir)
	case "wasp":
		waspTarget(t, dir)
	case "rails", "rake":
		railsTarget(t, args, pos, inv)
	case "django":
		t.URLVars = []string{"DATABASE_URL"}
		t.HintVars = []string{"DJANGO_SETTINGS_MODULE"}
		if s := opt("--settings"); s != "" {
			t.Hints = append(t.Hints, "settings "+s)
		}
		dotenv(t, dir, ".env")
	case "alembic":
		t.URLVars = []string{"DATABASE_URL"}
		ini := firstNonEmpty(opt("-c", "--config"), "alembic.ini")
		ini = absPath(dir, ini, "")
		t.Files = append(t.Files, ini)
		if s, ok := readText(ini); ok {
			for _, m := range iniURL.FindAllStringSubmatch(s, -1) {
				if !strings.Contains(m[1], "%(") && !strings.HasPrefix(m[1], "driver://") {
					url(m[1])
				}
			}
		}
		if n := opt("-n", "--name"); n != "" {
			t.Hints = append(t.Hints, "section "+n)
		}
		dotenv(t, dir, ".env")
	case "sequelize", "knex", "typeorm", "mikro-orm":
		t.URLVars = []string{"DATABASE_URL"}
		t.HintVars = []string{"NODE_ENV"}
		url(opt("--url"))
		if e := opt("--env"); e != "" {
			t.Hints = append(t.Hints, "env "+e)
		}
		dotenv(t, dir, ".env")
	case "flyway":
		t.URLVars = []string{"FLYWAY_URL"}
		for _, w := range args {
			if v, ok := strings.CutPrefix(w.Text, "-url="); ok {
				if !w.Resolved {
					t.Unknown = "-url is not known when the command is checked"
				}
				url(v)
			}
			if v, ok := strings.CutPrefix(w.Text, "-environment="); ok {
				t.Hints = append(t.Hints, "environment "+v)
			}
		}
		conf := absPath(dir, "flyway.conf", "")
		t.Files = append(t.Files, conf)
		if s, ok := readText(conf); ok {
			for _, m := range propURL("flyway.url").FindAllStringSubmatch(s, -1) {
				url(m[1])
			}
		}
	case "liquibase":
		t.URLVars = []string{"LIQUIBASE_COMMAND_URL"}
		url(opt("--url"))
		props := absPath(dir, firstNonEmpty(opt("--defaults-file", "--defaultsFile"), "liquibase.properties"), "")
		t.Files = append(t.Files, props)
		if s, ok := readText(props); ok {
			for _, m := range propURL("url").FindAllStringSubmatch(s, -1) {
				url(m[1])
			}
		}
	case "atlas":
		url(opt("--url", "-u"))
		if e := opt("--env"); e != "" {
			t.Hints = append(t.Hints, "env "+e)
		}
	case "supabase":
		switch {
		case hasDBFlag(args, "--db-url"):
			url(opt("--db-url"))
		case hasDBFlag(args, "--linked"):
			ref := absPath(dir, filepath.Join("supabase", ".temp", "project-ref"), "")
			t.Files = append(t.Files, ref)
			if s, ok := readText(ref); ok && strings.TrimSpace(s) != "" {
				t.URLs = append(t.URLs, "supabase://"+strings.ToLower(strings.TrimSpace(s)))
			} else {
				t.Unknown = "supabase --linked uses the project linked with supabase link, which is not recorded here"
			}
		default:
			// The local development stack.
			t.URLs = append(t.URLs, join("postgres", "localhost", "54322", "postgres"))
		}
		if r := opt("--project-ref"); r != "" {
			t.URLs = append(t.URLs, "supabase://"+strings.ToLower(r))
		}
	case "neonctl":
		p, b := opt("--project-id"), opt("--branch")
		if at(pos, 0) == "branches" || at(pos, 0) == "branch" {
			b = firstNonEmpty(at(pos, 2), b)
		}
		if p != "" || b != "" {
			t.URLs = append(t.URLs, "neon://"+strings.ToLower(firstNonEmpty(p, "*"))+"/"+b)
		}
	case "pscale":
		if db := at(pos, 2); db != "" && at(pos, 0) != "shell" {
			t.URLs = append(t.URLs, "planetscale://"+strings.ToLower(db)+"/"+at(pos, 3))
		} else if at(pos, 0) == "shell" && at(pos, 1) != "" {
			t.URLs = append(t.URLs, "planetscale://"+strings.ToLower(at(pos, 1))+"/"+at(pos, 2))
		}
	case "turso":
		if db := at(pos, 2); db != "" {
			t.URLs = append(t.URLs, "turso://"+strings.ToLower(db))
		}
	case "railway":
		if e := opt("--environment", "-e"); e != "" {
			t.Hints = append(t.Hints, "railway environment "+e)
		}
	}
	return t
}

type toSkip map[string]bool

var (
	pgValued     = toSkip(toSet("-h", "--host", "-p", "--port", "-U", "--username", "-d", "--dbname", "-c", "--command", "-f", "--file", "-v", "--set", "--variable", "-P", "--pset", "-T", "-F", "-R", "-L", "--log-file", "-o", "--output", "--maintenance-db", "-T", "--template", "-E", "--encoding", "-O", "--owner", "-D", "--tablespace"))
	mysqlValued  = toSkip(toSet("-h", "--host", "-u", "--user", "-P", "--port", "-D", "--database", "-e", "--execute", "-S", "--socket", "-O", "--defaults-file", "--login-path", "--defaults-extra-file", "--default-character-set", "--protocol"))
	sqliteValued = toSkip(toSet("-cmd", "--cmd", "-init", "--init", "-separator", "-newline", "-nullvalue", "-vfs", "-maxsize", "-lookaside", "-pagecache", "-heap", "-mmap", "-escape", "-e", "--execute"))
	mongoValued  = toSkip(toSet("--host", "--port", "-u", "--username", "-p", "--password", "--eval", "--file", "-f", "--authenticationDatabase", "--authenticationMechanism", "--tlsCAFile", "--tlsCertificateKeyFile", "--apiVersion"))
	iniURL       = regexp.MustCompile(`(?m)^\s*sqlalchemy\.url\s*=\s*(\S+)\s*$`)
)

func propURL(key string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(key) + `\s*[=:]\s*(\S+)\s*$`)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// dotenv records the values of the .env files a tool loads, first file
// first: a value in an earlier file wins.
func dotenv(t *DBTarget, dir string, names ...string) {
	if dir == "" {
		return
	}
	for _, n := range names {
		p := filepath.Join(dir, n)
		t.Files = append(t.Files, p)
		s, ok := readText(p)
		if !ok {
			continue
		}
		for k, v := range parseDotenv(s) {
			if t.Dotenv == nil {
				t.Dotenv = map[string]string{}
			}
			if _, set := t.Dotenv[k]; !set {
				t.Dotenv[k] = v
			}
		}
	}
}

// parseDotenv reads KEY=VALUE lines. A value that refers to another
// variable (${X}, $X) or runs a command is kept with its $ so that it reads
// as unknown.
func parseDotenv(s string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		if line == "" || line[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case len(v) >= 2 && v[0] == '\'' && strings.HasSuffix(v, "'"):
			// Single quotes: no expansion. The marker keeps it literal.
			v = "\x00" + v[1:len(v)-1]
		case len(v) >= 2 && v[0] == '"' && strings.HasSuffix(v, `"`):
			v = v[1 : len(v)-1]
		default:
			if i := strings.Index(v, " #"); i >= 0 {
				v = strings.TrimSpace(v[:i])
			}
		}
		out[k] = v
	}
	return out
}

var (
	prismaEnv = regexp.MustCompile(`(?m)^\s*(?:url|directUrl|shadowDatabaseUrl)\s*=\s*env\(\s*"([A-Za-z_][A-Za-z0-9_]*)"\s*\)`)
	prismaLit = regexp.MustCompile(`(?m)^\s*(?:url|directUrl)\s*=\s*"([^"]+)"`)
	jsEnv     = regexp.MustCompile(`(?:process\.env\.|process\.env\[\s*['"]|\benv\(\s*['"])([A-Za-z_][A-Za-z0-9_]*)`)
	jsURL     = regexp.MustCompile(`\burl\s*:\s*['"]([a-z0-9+]+://[^'"]+|file:[^'"]+)['"]`)
)

// prismaTarget reads the datasource of the Prisma schema: url and
// directUrl, as env("NAME") or a literal, and the .env files Prisma loads.
func prismaTarget(t *DBTarget, args []shell.Word, dir string) {
	for _, n := range []string{"--url", "--from-url", "--to-url", "--shadow-database-url"} {
		if v, set, res := dbOpt(args, n); set {
			if !res {
				t.Unknown = n + " is not known when the command is checked"
			} else if u, ok := NormalizeDatabase(v, dir); ok {
				t.URLs = append(t.URLs, u...)
			}
		}
	}
	if len(t.URLs) > 0 || t.Unknown != "" {
		// The command names its database.
		if !hasDBFlag(args, "--from-schema-datasource") {
			return
		}
	}
	schema := ""
	if v, set, res := dbOpt(args, "--schema"); set {
		if !res {
			t.Unknown = "--schema is not known when the command is checked"
			return
		}
		schema = absPath(dir, v, "")
	}
	var texts []string
	read := func(p string) {
		t.Files = append(t.Files, p)
		if s, ok := readText(p); ok {
			texts = append(texts, s)
		}
	}
	if schema != "" {
		read(schema)
	} else if dir != "" {
		read(filepath.Join(dir, "prisma", "schema.prisma"))
		read(filepath.Join(dir, "schema.prisma"))
		for _, c := range []string{"prisma.config.ts", "prisma.config.mts", "prisma.config.js"} {
			read(filepath.Join(dir, c))
		}
		if m, _ := filepath.Glob(filepath.Join(dir, "prisma", "schema", "*.prisma")); len(m) > 0 {
			for _, p := range m[:min(len(m), 50)] {
				read(p)
			}
		}
	}
	for _, s := range texts {
		for _, m := range prismaEnv.FindAllStringSubmatch(s, -1) {
			t.URLVars = appendNew(t.URLVars, m[1])
		}
		for _, m := range prismaLit.FindAllStringSubmatch(s, -1) {
			if u, ok := NormalizeDatabase(m[1], dir); ok {
				t.URLs = append(t.URLs, u...)
			}
		}
		for _, m := range jsEnv.FindAllStringSubmatch(s, -1) {
			if strings.Contains(m[1], "URL") {
				t.URLVars = appendNew(t.URLVars, m[1])
			}
		}
	}
	if len(t.URLVars) == 0 && len(t.URLs) == 0 {
		t.URLVars = []string{"DATABASE_URL"}
	}
	dotenv(t, dir, ".env")
	if schema != "" {
		dotenv(t, filepath.Dir(schema), ".env")
	} else if dir != "" {
		dotenv(t, filepath.Join(dir, "prisma"), ".env")
	}
}

// drizzleTarget reads drizzle.config: a literal url, or the variables it
// takes the url from.
func drizzleTarget(t *DBTarget, args []shell.Word, dir string) {
	if v, set, res := dbOpt(args, "--url"); set {
		if !res {
			t.Unknown = "--url is not known when the command is checked"
		} else if u, ok := NormalizeDatabase(v, dir); ok {
			t.URLs = append(t.URLs, u...)
		}
		return
	}
	var cands []string
	if v, set, res := dbOpt(args, "--config"); set {
		if !res {
			t.Unknown = "--config is not known when the command is checked"
			return
		}
		cands = []string{absPath(dir, v, "")}
	} else if dir != "" {
		for _, n := range []string{"drizzle.config.ts", "drizzle.config.js", "drizzle.config.mjs", "drizzle.config.mts", "drizzle.config.cjs", "drizzle.config.json"} {
			cands = append(cands, filepath.Join(dir, n))
		}
	}
	for _, p := range cands {
		t.Files = append(t.Files, p)
		s, ok := readText(p)
		if !ok {
			continue
		}
		for _, m := range jsEnv.FindAllStringSubmatch(s, -1) {
			t.URLVars = appendNew(t.URLVars, m[1])
		}
		for _, m := range jsURL.FindAllStringSubmatch(s, -1) {
			if u, ok := NormalizeDatabase(m[1], dir); ok {
				t.URLs = append(t.URLs, u...)
			}
		}
	}
	if len(t.URLVars) == 0 && len(t.URLs) == 0 {
		t.URLVars = []string{"DATABASE_URL"}
	}
	dotenv(t, dir, ".env")
}

// railsTarget: DATABASE_URL, the environment's entry in
// config/database.yml, and RAILS_ENV as a name hint.
func railsTarget(t *DBTarget, args []shell.Word, pos []string, inv shell.Invocation) {
	t.URLVars = []string{"DATABASE_URL"}
	t.HintVars = []string{"RAILS_ENV", "RACK_ENV"}
	env := ""
	for _, p := range pos {
		// rake db:drop RAILS_ENV=production
		if v, ok := strings.CutPrefix(p, "RAILS_ENV="); ok {
			env = v
		}
	}
	if v, set, res := dbOpt(args, "-e", "--environment"); set {
		if !res {
			t.Unknown = "the Rails environment is not known when the command is checked"
		}
		env = v
	}
	if env != "" {
		t.Hints = append(t.Hints, "RAILS_ENV="+env)
	}
	dir := inv.Dir
	if dir == "" {
		return
	}
	// The environment database.yml is read for: the one named, else the
	// one in RAILS_ENV (resolved in policy), else development. Every
	// environment's entry is recorded with its name so the policy can pick.
	yml := filepath.Join(dir, "config", "database.yml")
	t.Files = append(t.Files, yml)
	if s, ok := readText(yml); ok {
		t.ByName = railsDatabases(s, dir)
		t.SelectName, t.SelectVars, t.NameDefault = env, []string{"RAILS_ENV", "RACK_ENV"}, "development"
	}
	if lock, ok := readText(filepath.Join(dir, "Gemfile.lock")); ok && strings.Contains(lock, "dotenv") {
		e := firstNonEmpty(env, "development")
		dotenv(t, dir, ".env."+e+".local", ".env.local", ".env."+e, ".env")
	}
}

var erb = regexp.MustCompile(`<%.*?%>`)

// railsDatabases reads config/database.yml: for each environment, the
// targets its entries name with literal values. ERB is removed, so a
// value built with it is left out.
func railsDatabases(s, dir string) map[string][]string {
	s = erb.ReplaceAllString(s, "")
	var doc map[string]any
	if yaml.Unmarshal([]byte(s), &doc) != nil {
		return nil
	}
	out := map[string][]string{}
	entry := func(m map[string]any) []string {
		str := func(k string) string {
			if v, ok := m[k]; ok {
				switch x := v.(type) {
				case string:
					return x
				case int:
					return strconv.Itoa(x)
				}
			}
			return ""
		}
		if u := str("url"); u != "" {
			if t, ok := NormalizeDatabase(u, dir); ok {
				return t
			}
		}
		ad := strings.ToLower(str("adapter"))
		db := str("database")
		switch {
		case strings.Contains(ad, "sqlite"):
			if db != "" {
				return []string{sqliteTarget(db, dir)}
			}
		case strings.Contains(ad, "postg"):
			if db != "" || str("host") != "" {
				return pgParts(str("host"), str("port"), db)
			}
		case strings.Contains(ad, "mysql") || strings.Contains(ad, "trilogy"):
			if db != "" || str("host") != "" {
				return []string{join("mysql", str("host"), str("port"), db)}
			}
		}
		return nil
	}
	for env, v := range doc {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if _, flat := m["adapter"]; flat || m["url"] != nil || m["database"] != nil {
			out[env] = entry(m)
			continue
		}
		// Several databases: production: {primary: {...}, cache: {...}}.
		for _, sub := range m {
			if sm, ok := sub.(map[string]any); ok {
				out[env] = append(out[env], entry(sm)...)
			}
		}
	}
	return out
}

func appendNew(s []string, v string) []string {
	if slices.Contains(s, v) {
		return s
	}
	return append(s, v)
}

// ResolveDatabase gives the targets of a database command in the
// environment it runs with: env is the environment, set holds the
// variables the command itself sets ("" for a value that cannot be
// resolved). It returns the targets, the name hints, and why the target
// is unknown ("" when it is known).
func ResolveDatabase(t *DBTarget, env, set map[string]string) (targets, hints []string, unknown string) {
	if t == nil {
		return nil, nil, ""
	}
	unknown = t.Unknown
	lookup := func(k string) (string, bool) {
		if v, ok := set[k]; ok {
			if v == "" {
				if unknown == "" {
					unknown = k + " is set to a value that cannot be resolved statically"
				}
				return "", false
			}
			return v, true
		}
		if v := env[k]; v != "" {
			return v, true
		}
		if v, ok := t.Dotenv[k]; ok && v != "" {
			if refersToVar(v) {
				if unknown == "" {
					unknown = k + " in a .env file refers to another variable"
				}
				return "", false
			}
			return strings.TrimPrefix(v, "\x00"), true
		}
		return "", false
	}
	targets = append(targets, t.URLs...)
	if t.ByName != nil {
		name := t.SelectName
		for _, k := range t.SelectVars {
			if name != "" {
				break
			}
			name, _ = lookup(k)
		}
		targets = append(targets, t.ByName[firstNonEmpty(name, t.NameDefault)]...)
	}
	for _, k := range t.URLVars {
		if v, ok := lookup(k); ok {
			if u, ok := NormalizeDatabase(v, ""); ok {
				targets = append(targets, u...)
			} else if unknown == "" {
				unknown = k + " does not hold a connection string applygate can read"
			}
		}
	}
	if t.Parts && len(targets) == 0 && unknown == "" {
		host, port, name := t.Host, t.Port, t.Name
		if host == "" && t.HostVar != "" {
			host, _ = lookup(t.HostVar)
		}
		if t.Scheme == "postgres" && t.Parts && t.HostVar == "PGHOST" {
			// PGHOSTADDR is the address libpq connects to.
			if addr, ok := lookup("PGHOSTADDR"); ok {
				host = strings.Trim(firstNonEmpty(host, "localhost")+","+addr, ",")
			}
		}
		if port == "" && t.PortVar != "" {
			port, _ = lookup(t.PortVar)
		}
		if name == "" && t.NameVar != "" {
			name, _ = lookup(t.NameVar)
		}
		svc := ""
		if host == "" && t.Scheme == "postgres" && unknown == "" {
			svc, _ = lookup("PGSERVICE")
		}
		switch {
		case unknown != "":
			// A part that cannot be resolved: no target is made up.
		case svc != "" && t.Scheme == "postgres" && host == "":
			targets = append(targets, "pgservice://"+strings.ToLower(svc))
		default:
			if strings.Contains(host, ",") {
				for _, h := range strings.Split(host, ",") {
					targets = append(targets, join(t.Scheme, h, port, name))
				}
			} else {
				targets = append(targets, join(t.Scheme, firstNonEmpty(host, t.DefaultHost), port, name))
			}
		}
	}
	hints = append(hints, t.Hints...)
	for _, k := range t.HintVars {
		if v, ok := lookup(k); ok {
			hints = append(hints, k+"="+v)
		}
	}
	slices.Sort(targets)
	return slices.Compact(targets), hints, unknown
}

// refersToVar reports whether a .env value names another variable that
// dotenv-expand would fill in. A single-quoted value (marked by
// parseDotenv) is literal, and a $ in the user name or password of a
// connection string does not change which database it names.
func refersToVar(v string) bool {
	if strings.HasPrefix(v, "\x00") {
		return false
	}
	if scheme, rest, ok := strings.Cut(v, "://"); ok && !strings.ContainsAny(scheme, "$`") {
		auth, path, _ := strings.Cut(rest, "/")
		if at := strings.LastIndex(auth, "@"); at >= 0 {
			auth = auth[at+1:]
		}
		v = auth + "/" + path
	}
	return strings.Contains(v, "$") || strings.Contains(v, "`")
}

// waspTarget reads DATABASE_URL from .env.server in the Wasp project's root,
// the nearest directory at or above dir that holds .wasproot. With no
// DATABASE_URL, Wasp uses its own development database on localhost.
func waspTarget(t *DBTarget, dir string) {
	t.URLVars = []string{"DATABASE_URL"}
	if dir == "" {
		return
	}
	root := dir
	for d, n := dir, 0; n < 64; n++ {
		if _, err := os.Stat(filepath.Join(d, ".wasproot")); err == nil {
			root = d
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	dotenv(t, root, ".env.server")
}

// redwoodTarget is prismaTarget for "rw prisma": Redwood runs Prisma from the
// project's root (the directory holding redwood.toml) with the schema
// api/db/schema.prisma, after loading .env and then .env.defaults there.
//
// rw --cwd DIR runs in DIR, and --load-env-files loads files the hook does not
// read, so the database is not known.
func redwoodTarget(t *DBTarget, args []shell.Word, dir string, all []shell.Word) {
	for i, w := range all {
		if w.Text == "--load-env-files" || strings.HasPrefix(w.Text, "--load-env-files=") {
			t.Unknown = "rw --load-env-files loads environment files the hook does not read"
		}
		if w.Text == "prisma" {
			break
		}
		v, ok := strings.CutPrefix(w.Text, "--cwd=")
		if !ok && w.Text == "--cwd" && i+1 < len(all) {
			v, ok = all[i+1].Text, true
			if !all[i+1].Resolved {
				t.Unknown = "rw --cwd is not known when the command is checked"
				return
			}
		}
		if ok && dir != "" {
			if !filepath.IsAbs(v) {
				v = filepath.Join(dir, v)
			}
			dir = v
		}
	}
	root := dir
	for d, n := dir, 0; d != "" && n < 64; n++ {
		if _, err := os.Stat(filepath.Join(d, "redwood.toml")); err == nil {
			root = d
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	if _, set, _ := dbOpt(args, "--schema"); !set && root != "" {
		args = append(args[:len(args):len(args)], shell.Word{Text: "--schema", Resolved: true}, shell.Word{Text: filepath.Join(root, "api", "db", "schema.prisma"), Resolved: true})
	}
	prismaTarget(t, args, root)
	dotenv(t, root, ".env.defaults")
}
