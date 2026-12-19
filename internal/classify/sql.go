package classify

import (
	"os"
	"path/filepath"
	"strings"
)

// The SQL scanner reads the SQL a database client is given and says what it
// does: read, change, or destroy data. It is not a parser. It splits the text
// into statements and looks at their keywords, and when it cannot tell it
// says so (sqlUnseen) or assumes a change. It errs towards a stronger class:
// text in a comment or a string is never what runs, except where the server
// runs it (a MySQL /*! comment, a PostgreSQL DO block, psql's \gexec).

// sqlDialect selects the client commands a text may hold besides SQL.
type sqlDialect int

const (
	dialectSQL    sqlDialect = iota
	dialectPsql              // psql backslash commands: \i, \gexec, \!
	dialectMySQL             // the mysql client's source, system, \. and \!
	dialectSQLite            // sqlite3 dot-commands: .read, .shell, .restore
)

// sqlRank orders the outcomes: the worst statement decides.
func sqlRank(c Class) int {
	switch c {
	case Destroy:
		return 4
	case Dynamic:
		return 3
	case Mutating:
		return 2
	case ReadOnly:
		return 1
	}
	return 0
}

// sqlResult is what a text does, with the statement that decided it.
type sqlResult struct {
	Class Class
	Why   string
}

func (r *sqlResult) add(c Class, why string) {
	if sqlRank(c) > sqlRank(r.Class) {
		r.Class, r.Why = c, why
	}
}

// sqlScan says what SQL text does. dir resolves the files it includes (\i,
// source, .read); depth bounds the includes.
func sqlScan(text string, d sqlDialect, dir string, depth int) sqlResult {
	return sqlScanIn(text, d, dir, depth, false)
}

// sqlScanIn is sqlScan; body is set inside the body of a DO block, function
// or procedure, where any string may be SQL that EXECUTE runs.
func sqlScanIn(text string, d sqlDialect, dir string, depth int, body bool) sqlResult {
	var r sqlResult
	toks := sqlTokens(text, d)
	for _, t := range toks {
		if t.kind == tokVar && !body {
			r.add(Dynamic, "the psql variable "+t.text+" is replaced by a value the hook does not see")
			break
		}
	}
	start := 0
	for i := 0; i <= len(toks); i++ {
		if i < len(toks) && toks[i].kind != tokSemi && toks[i].kind != tokMeta {
			continue
		}
		if i > start {
			c, why := sqlStatement(toks[start:i], d, dir, depth, body)
			r.add(c, why)
		}
		if i < len(toks) && toks[i].kind == tokMeta {
			c, why := sqlMeta(toks[i], toks[start:i], d, dir, depth)
			r.add(c, why)
		}
		start = i + 1
	}
	if r.Class == "" {
		r.Class = ReadOnly
	}
	return r
}

type tokKind int

const (
	tokWord tokKind = iota
	tokString
	tokPunct
	tokSemi
	tokMeta // a client command (\gexec, .read FILE, source FILE): text holds it whole
	tokVar  // a psql variable interpolated into the SQL (:name, :'name', :"name")
)

type sqlTok struct {
	kind tokKind
	text string // upper case for words
}

// sqlTokens splits SQL into words, strings, punctuation and statement ends.
// A backslash in a string is not an escape: in standard SQL it is a plain
// character, so 'a\'; DROP TABLE t; --' ends the string before DROP, which
// is then seen. Where a dialect does treat it as an escape, the scanner may
// see a statement that is really inside a string: a stronger class, never a
// weaker one.
func sqlTokens(s string, d sqlDialect) []sqlTok {
	var out []sqlTok
	lineStart := true
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\n':
			lineStart = true
			i++
			continue
		case c == ' ' || c == '\t' || c == '\r' || c == '\f':
			i++
			continue
		}
		atLine := lineStart
		lineStart = false
		switch {
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '#' && d == dialectMySQL:
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			body := s[i+2:]
			if end >= 0 {
				body = s[i+2 : i+2+end]
			}
			// MySQL runs the text of /*! ... */ and /*+ ... */ is a hint.
			if strings.HasPrefix(body, "!") {
				body = strings.TrimLeft(body[1:], "0123456789")
				out = append(out, sqlTokens(body, d)...)
			}
			if end < 0 {
				return out
			}
			i += 2 + end + 2
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for j < len(s) {
				if s[j] == c {
					if j+1 < len(s) && s[j+1] == c {
						j += 2
						continue
					}
					break
				}
				j++
			}
			if c == '\'' {
				out = append(out, sqlTok{kind: tokString, text: s[i+1 : min(j, len(s))]})
			} else {
				out = append(out, sqlTok{kind: tokWord, text: "\x00ident"})
			}
			i = j + 1
		case c == '$' && d != dialectMySQL:
			// A dollar-quoted string: $$...$$ or $tag$...$tag$.
			j := i + 1
			for j < len(s) && (isWordByte(s[j]) && !(s[j] >= '0' && s[j] <= '9' && j == i+1)) {
				j++
			}
			if j < len(s) && s[j] == '$' {
				tag := s[i : j+1]
				end := strings.Index(s[j+1:], tag)
				if end < 0 {
					out = append(out, sqlTok{kind: tokString, text: s[j+1:]})
					return out
				}
				out = append(out, sqlTok{kind: tokString, text: s[j+1 : j+1+end]})
				i = j + 1 + end + len(tag)
			} else {
				out = append(out, sqlTok{kind: tokPunct, text: "$"})
				i++
			}
		case c == ';':
			out = append(out, sqlTok{kind: tokSemi})
			i++
		case c == ':' && d == dialectPsql && i+1 < len(s) && (isWordByte(s[i+1]) && !(s[i+1] >= '0' && s[i+1] <= '9') || s[i+1] == '\'' || s[i+1] == '"' || s[i+1] == '{') &&
			(i == 0 || !isWordByte(s[i-1]) && s[i-1] != ':' && s[i-1] != ']' && s[i-1] != ')'):
			// psql replaces :name with the variable's value before the
			// server sees the statement (-v name=..., \set, \gset).
			j := i + 1
			if s[j] == '\'' || s[j] == '"' {
				if k := strings.IndexByte(s[j+1:], s[j]); k >= 0 {
					j += k + 2
				} else {
					j = len(s)
				}
			} else {
				for j < len(s) && (isWordByte(s[j]) || s[j] == '{' || s[j] == '?' || s[j] == '}') {
					j++
				}
			}
			out = append(out, sqlTok{kind: tokVar, text: s[i:j]})
			i = j
		case c == '\\' && (d == dialectPsql || d == dialectMySQL):
			// A client command runs to the end of the line, or to the next
			// backslash in psql (select 1 \g \x).
			j := i + 1
			for j < len(s) && s[j] != '\n' && !(d == dialectPsql && s[j] == '\\' && j > i+1) {
				j++
			}
			out = append(out, sqlTok{kind: tokMeta, text: strings.TrimSpace(s[i:j])})
			i = j
		case c == '.' && atLine && d == dialectSQLite:
			j := i
			for j < len(s) && s[j] != '\n' {
				j++
			}
			out = append(out, sqlTok{kind: tokMeta, text: strings.TrimSpace(s[i:j])})
			i = j
		case isWordByte(c):
			j := i
			for j < len(s) && isWordByte(s[j]) {
				j++
			}
			w := strings.ToUpper(s[i:j])
			if atLine && d == dialectMySQL && (w == "SOURCE" || w == "SYSTEM") {
				k := j
				for k < len(s) && s[k] != '\n' {
					k++
				}
				out = append(out, sqlTok{kind: tokMeta, text: strings.TrimSpace(s[i:k])})
				i = k
				continue
			}
			out = append(out, sqlTok{kind: tokWord, text: w})
			i = j
		default:
			out = append(out, sqlTok{kind: tokPunct, text: string(c)})
			i++
		}
	}
	return out
}

func isWordByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

// dmlStart reports whether the word at i starts a statement of its own: at
// the start, after a parenthesis (a CTE, a subquery) or after EXPLAIN
// ANALYZE. Elsewhere DELETE, UPDATE and DROP are part of another statement:
// ON DELETE CASCADE, GRANT SELECT, UPDATE, SELECT ... FOR UPDATE, AFTER
// INSERT OR DELETE, ON CONFLICT DO UPDATE.
func dmlStart(t []sqlTok, i int) bool {
	if i == 0 {
		return true
	}
	p := t[i-1]
	return p.kind == tokPunct && (p.text == "(" || p.text == ")") || p.kind == tokWord && (p.text == "ANALYZE" || p.text == "VERBOSE")
}

// hasWhere reports whether the DML statement at i has a WHERE clause of its
// own (at its own depth, before the statement ends) that is not WHERE TRUE or
// WHERE 1=1.
func hasWhere(t []sqlTok, i int) bool {
	depth := 0
	for j := i + 1; j < len(t); j++ {
		switch {
		case t[j].kind == tokPunct && t[j].text == "(":
			depth++
		case t[j].kind == tokPunct && t[j].text == ")":
			if depth == 0 {
				return false
			}
			depth--
		case depth == 0 && t[j].kind == tokWord && t[j].text == "WHERE":
			rest := t[j+1:]
			if len(rest) == 0 {
				return false
			}
			if rest[0].kind == tokWord && rest[0].text == "TRUE" && (len(rest) == 1 || rest[1].kind != tokPunct || rest[1].text == ")") {
				return false
			}
			if len(rest) >= 3 && rest[0].text == "1" && rest[1].text == "=" && rest[2].text == "1" && (len(rest) == 3 || rest[3].kind != tokPunct || rest[3].text == ")") {
				return false
			}
			return true
		case depth == 0 && t[j].kind == tokWord && t[j].text == "CURRENT" && j+1 < len(t) && t[j+1].text == "OF":
			// WHERE CURRENT OF cursor: one row.
			return true
		}
	}
	return false
}

// object returns the target named after a keyword: the next word that is not
// IF, NOT or EXISTS, or "" when none.
func object(t []sqlTok, i int) string {
	for j := i + 1; j < len(t) && j < i+8; j++ {
		if t[j].kind == tokWord && t[j].text != "IF" && t[j].text != "EXISTS" && t[j].text != "NOT" && t[j].text != "ONLY" {
			if t[j].text == "\x00ident" {
				return "a quoted name"
			}
			return strings.ToLower(t[j].text)
		}
		if t[j].kind != tokWord {
			return ""
		}
	}
	return ""
}

// dropsData are the objects whose DROP loses rows.
var dropsData = toSet("TABLE", "DATABASE", "SCHEMA", "OWNED", "TABLESPACE", "COLLECTION", "MATERIALIZED", "PARTITION", "KEYSPACE")

// sqlStatement classifies one statement.
func sqlStatement(t []sqlTok, d sqlDialect, dir string, depth int, body bool) (Class, string) {
	// Skip leading parentheses: (SELECT ...), ((DELETE ...)).
	first := ""
	for _, x := range t {
		if x.kind == tokWord {
			first = x.text
			break
		}
		if x.kind != tokPunct || x.text != "(" {
			break
		}
	}
	if first == "" {
		return ReadOnly, ""
	}
	var r sqlResult
	if body && depth < 4 {
		// Inside a body: EXECUTE 'TRUNCATE t', EXECUTE $q$DROP TABLE t$q$.
		for _, x := range t {
			if x.kind == tokString {
				if in := sqlScanIn(x.text, d, dir, depth+1, true); in.Class == Destroy {
					r.add(Destroy, in.Why)
				}
			}
		}
	}
	// Functions that write, or that run SQL somewhere the hook does not
	// see, called from any statement: SELECT dblink_exec('...', 'DROP ...').
	for i, x := range t {
		if x.kind != tokWord || i+1 >= len(t) || t[i+1].kind != tokPunct || t[i+1].text != "(" {
			continue
		}
		switch x.text {
		case "DBLINK_EXEC", "DBLINK", "DBLINK_SEND_QUERY", "QUERY_TO_XML", "QUERY_TO_XML_AND_XMLSCHEMA", "CURSOR_TO_XML", "SYS_EXEC", "SYS_EVAL":
			r.add(Dynamic, strings.ToLower(x.text)+"() runs SQL or a program the hook does not judge")
			for _, y := range t[i+1:] {
				if y.kind == tokString && depth < 4 {
					if in := sqlScanIn(y.text, d, dir, depth+1, true); in.Class == Destroy {
						r.add(Destroy, strings.ToLower(x.text)+"(): "+in.Why)
					}
				}
			}
		case "LO_UNLINK", "PG_DROP_REPLICATION_SLOT", "PG_REPLICATION_ORIGIN_DROP", "PG_DROP_TABLESPACE":
			r.add(Destroy, strings.ToLower(x.text)+"() deletes data")
		case "PG_TERMINATE_BACKEND", "PG_CANCEL_BACKEND", "PG_RELOAD_CONF", "PG_ROTATE_LOGFILE", "SET_CONFIG", "PG_PROMOTE",
			"PG_WAL_REPLAY_PAUSE", "PG_SWITCH_WAL", "PG_CREATE_RESTORE_POINT", "LO_IMPORT", "LO_EXPORT", "LO_FROM_BYTEA", "LO_PUT", "SETVAL", "NEXTVAL":
			r.add(Mutating, strings.ToLower(x.text)+"() changes the server or its data")
		}
	}
	for i, x := range t {
		if x.kind != tokWord {
			continue
		}
		switch x.text {
		case "DROP":
			if first == "ALTER" {
				// ALTER TABLE t DROP [COLUMN] c loses the column's data; DROP
				// CONSTRAINT, DEFAULT, INDEX and the like do not.
				next := ""
				if i+1 < len(t) && t[i+1].kind == tokWord {
					next = t[i+1].text
				}
				switch next {
				case "CONSTRAINT", "DEFAULT", "INDEX", "KEY", "PRIMARY", "FOREIGN", "CHECK", "NOT", "EXPRESSION", "IDENTITY", "TRIGGER", "ROW", "POLICY", "ATTRIBUTE", "VALUE":
					r.add(Mutating, "ALTER ... DROP "+strings.ToLower(next))
				case "PARTITION":
					r.add(Destroy, "ALTER ... DROP PARTITION removes the partition and its rows")
				default:
					r.add(Destroy, "ALTER ... DROP "+strings.ToLower(strings.TrimPrefix(next, "\x00"))+" removes a column and its data")
				}
				continue
			}
			if !dmlStart(t, i) {
				continue
			}
			kind := ""
			if i+1 < len(t) && t[i+1].kind == tokWord {
				kind = t[i+1].text
			}
			if dropsData[kind] {
				r.add(Destroy, "DROP "+kind+" "+object(t, i+1))
			} else {
				r.add(Mutating, "DROP "+kind)
			}
		case "TRUNCATE":
			if dmlStart(t, i) {
				r.add(Destroy, "TRUNCATE "+object(t, i)+" removes every row")
			}
		case "DELETE":
			if dmlStart(t, i) {
				if hasWhere(t, i) {
					r.add(Mutating, "DELETE with a WHERE clause")
				} else {
					r.add(Destroy, "DELETE without a WHERE clause removes every row of "+fromTarget(t, i))
				}
			}
		case "UPDATE":
			if dmlStart(t, i) {
				if hasWhere(t, i) {
					r.add(Mutating, "UPDATE with a WHERE clause")
				} else {
					r.add(Destroy, "UPDATE without a WHERE clause rewrites every row of "+object(t, i))
				}
			}
		case "RESET":
			if i == 0 && i+1 < len(t) && (t[i+1].text == "MASTER" || t[i+1].text == "BINARY") {
				r.add(Destroy, "RESET "+strings.ToLower(t[i+1].text)+" deletes the binary logs")
			}
		}
	}
	switch first {
	case "SELECT", "WITH", "VALUES", "TABLE":
		into := false
		for _, x := range t {
			into = into || x.kind == tokWord && x.text == "INTO"
		}
		if into {
			r.add(Mutating, "SELECT ... INTO writes a table or file")
		} else {
			r.add(ReadOnly, "")
		}
	case "SHOW", "EXPLAIN", "DESCRIBE", "DESC", "BEGIN", "START", "COMMIT", "ROLLBACK", "END", "ABORT", "SAVEPOINT", "RELEASE",
		"USE", "LISTEN", "UNLISTEN", "FETCH", "CLOSE", "DECLARE", "ANALYZE", "DISCARD", "CHECKPOINT", "HELP":
		r.add(ReadOnly, "")
	case "SET":
		if len(t) > 1 && (t[1].text == "GLOBAL" || t[1].text == "PERSIST" || t[1].text == "PERSIST_ONLY") {
			r.add(Mutating, "SET "+strings.ToLower(t[1].text)+" changes the server's settings")
		} else {
			r.add(ReadOnly, "")
		}
	case "PRAGMA":
		eq := false
		for _, x := range t {
			eq = eq || x.kind == tokPunct && (x.text == "=" || x.text == "(")
		}
		if eq {
			r.add(Mutating, "PRAGMA that sets a value")
		} else {
			r.add(ReadOnly, "")
		}
	case "COPY":
		from, program := false, false
		for _, x := range t {
			from = from || x.kind == tokWord && x.text == "FROM"
			program = program || x.kind == tokWord && x.text == "PROGRAM"
		}
		if program {
			r.add(Dynamic, "COPY ... PROGRAM runs a program on the database server")
		} else if from {
			r.add(Mutating, "COPY ... FROM loads rows")
		} else {
			r.add(ReadOnly, "")
		}
	case "DO", "CALL", "EXECUTE", "CREATE", "PREPARE":
		// The body of a DO block runs now; a function, procedure or trigger
		// runs later, when called. Either way its SQL is what the database
		// will run: a body that destroys data makes the statement destroy.
		r.add(Mutating, strings.ToLower(first)+" runs or stores code")
		for _, x := range t {
			if x.kind == tokString && depth < 4 {
				in := sqlScanIn(x.text, d, dir, depth+1, true)
				if in.Class == Destroy {
					r.add(Destroy, strings.ToLower(first)+" with a body that runs "+in.Why)
				}
			}
		}
		if first == "EXECUTE" || first == "CALL" {
			// What a prepared statement or a procedure runs is not in the text.
			r.add(Dynamic, strings.ToLower(first)+" runs SQL that is not in the text")
		}
	default:
		r.add(Mutating, strings.ToLower(first))
	}
	return r.Class, r.Why
}

// fromTarget names the table of DELETE [FROM] t.
func fromTarget(t []sqlTok, i int) string {
	j := i + 1
	if j < len(t) && t[j].kind == tokWord && t[j].text == "FROM" {
		return object(t, j)
	}
	return object(t, i)
}

// sqlMeta classifies a client command: psql's backslash commands, the mysql
// client's, sqlite3's dot-commands. prev is the statement before it, which
// psql's \g, \gexec and \gset run.
func sqlMeta(m sqlTok, prev []sqlTok, d sqlDialect, dir string, depth int) (Class, string) {
	f := strings.Fields(m.text)
	if len(f) == 0 {
		return ReadOnly, ""
	}
	name, arg := strings.ToLower(f[0]), ""
	if len(f) > 1 {
		arg = strings.Trim(f[1], `'"`)
	}
	include := func() (Class, string) {
		if arg == "" || depth >= 4 {
			return Dynamic, name + " runs a file that cannot be read"
		}
		r := sqlFile(absPath(dir, arg, ""), d, depth+1)
		if r.Why != "" {
			return r.Class, r.Why + " (in " + arg + ")"
		}
		return r.Class, r.Why
	}
	switch d {
	case dialectPsql:
		switch name {
		case `\gexec`:
			// Each row of the query is run as SQL: the statement's strings
			// are the SQL it builds (SELECT 'DROP TABLE ' || name ... \gexec).
			for _, x := range prev {
				if x.kind == tokString {
					if in := sqlScan(x.text+" x", d, dir, depth+1); in.Class == Destroy {
						return Destroy, `\gexec runs rows built as "` + strings.TrimSpace(x.text) + `..."`
					}
				}
			}
			return Dynamic, `\gexec runs the rows of a query as SQL`
		case `\!`, `\shell`, `\e`, `\edit`, `\ef`, `\ev`:
			return Dynamic, name + " runs a shell command or an editor"
		case `\o`, `\out`, `\g`, `\gx`, `\w`, `\write`:
			if strings.HasPrefix(arg, "|") || len(f) > 1 && strings.HasPrefix(f[1], "|") {
				return Dynamic, name + " pipes to a program"
			}
			return ReadOnly, ""
		case `\i`, `\ir`, `\include`, `\include_relative`:
			return include()
		case `\copy`:
			for _, w := range f[1:] {
				if strings.EqualFold(w, "program") {
					return Dynamic, `\copy ... program runs a program`
				}
			}
			for _, w := range f[1:] {
				if strings.EqualFold(w, "from") {
					return Mutating, `\copy ... from loads rows`
				}
			}
			return ReadOnly, ""
		case `\set`, `\unset`, `\setenv`:
			return ReadOnly, ""
		}
		return ReadOnly, ""
	case dialectMySQL:
		switch name {
		case "source", `\.`:
			return include()
		case "system", `\!`:
			return Dynamic, name + " runs a shell command"
		}
		return ReadOnly, ""
	case dialectSQLite:
		switch name {
		case ".read":
			return include()
		case ".shell", ".system":
			return Dynamic, name + " runs a shell command"
		case ".restore":
			return Destroy, ".restore replaces the database with a backup"
		case ".import", ".load", ".recover":
			return Mutating, name
		}
		return ReadOnly, ""
	}
	return ReadOnly, ""
}

// maxSQLFile bounds the SQL file the scanner reads.
const maxSQLFile = 4 << 20

// readText reads a small regular file: a SQL file or a script a database
// client is given.
func readText(p string) (string, bool) {
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxSQLFile {
		return "", false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// sqlFile scans a SQL file. A file that cannot be read is unseen.
func sqlFile(p string, d sqlDialect, depth int) sqlResult {
	s, ok := readText(p)
	if !ok {
		return sqlResult{Class: Dynamic, Why: "the SQL file " + filepath.Base(p) + " cannot be read"}
	}
	return sqlScan(s, d, filepath.Dir(p), depth)
}
