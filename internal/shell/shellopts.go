package shell

import "strings"

// shellOpts is what the options of a shell's command line say.
type shellOpts struct {
	command   bool // -c: the first word after the options is the program
	stdin     bool // -s: the program is read from standard input
	stdinPlus bool // +s, which bash reads as -s and dash as "not -s"
	info      bool // --help or --version: nothing runs
	allexport bool
	cdable    bool     // cdable_vars: cd NAME may go to $NAME
	rcfiles   []Word   // --rcfile and --init-file
	rest      []Word   // the words after the options
	unclear   []string // why the options may mean something else
}

// Families of shells that read their options alike.
const (
	famBash    = iota // sh, bash, dash, ash: each o and O of a cluster takes a following word as its option name
	famKsh            // zsh, ksh and their relatives: o takes the rest of its cluster, else the next word; O takes none
	famCsh            // csh, tcsh: no option takes a name
	famForeign        // fish, nu, xonsh, elvish: options may also follow the command
)

func shellFamily(bn string) int {
	switch strings.TrimRight(bn, "0123456789.-") {
	case "zsh", "ksh", "mksh", "oksh", "loksh", "posh", "yash":
		return famKsh
	case "csh", "tcsh":
		return famCsh
	case "fish", "nu", "xonsh", "elvish":
		return famForeign
	}
	return famBash
}

// bashLong are bash's long options. bash takes them with one dash too, but
// only before the first short option; the value says whether a word follows.
var bashLong = map[string]bool{"debug": false, "debugger": false, "dump-po-strings": false, "dump-strings": false, "help": false,
	"init-file": true, "login": false, "noediting": false, "noprofile": false, "norc": false, "posix": false, "pretty-print": false,
	"protected": false, "rcfile": true, "restricted": false, "verbose": false, "version": false, "wordexp": false}

// foreignLong are the long options of the shells that are not POSIX-like
// which run nothing and take no word.
var foreignLong = map[string]bool{"--help": true, "--version": true, "--login": true, "--interactive": true, "--no-config": true,
	"--private": true, "--no-config-file": true, "--no-rc": true, "--norc": true}

// readShellOpts reads the options of shell bn as that shell does. What
// matters most is which word a -c runs: `bash -cO extglob CMD` runs CMD,
// and so does `bash -c - CMD`.
func readShellOpts(bn string, words []Word) shellOpts {
	var o shellOpts
	fam := shellFamily(bn)
	i, long := 0, true
	unclear := func(why string) { o.unclear = append(o.unclear, why) }
	// name is the option name an o or O takes from the next word. When there
	// is none, the shell lists its options and goes on.
	name := func(on bool) {
		if i >= len(words) {
			return
		}
		if !words[i].Resolved {
			unclear("an option name that cannot be resolved statically")
		} else if on {
			o.named(words[i].Text, unclear)
		}
		i++
	}
	for i < len(words) {
		w := words[i]
		t := w.Text
		if t == "" || t[0] != '-' && (t[0] != '+' || fam == famCsh || fam == famForeign) {
			break
		}
		if !w.Resolved {
			unclear("an option that cannot be resolved statically")
		}
		i++
		if t == "-" || t == "--" {
			break
		}
		if strings.HasPrefix(t, "--") || fam == famBash && long && t[0] == '-' && isBashLong(t[1:]) {
			n := strings.TrimLeft(t, "-")
			switch {
			case n == "help" || n == "version":
				o.info = true
			case n == "rcfile" || n == "init-file":
				if i < len(words) {
					o.rcfiles = append(o.rcfiles, words[i])
					i++
				}
			case n == "emulate" && fam == famKsh:
				i = min(i+1, len(words))
			case fam == famForeign && !foreignLong[t]:
				unclear("the option " + t)
			}
			continue
		}
		long = false
		on := t[0] == '-'
	cluster:
		for k := 1; k < len(t); k++ {
			switch t[k] {
			case 'c':
				o.command = true
				if fam == famForeign && k+1 < len(t) {
					unclear("the option " + t)
					break cluster
				}
			case 's':
				o.stdin = o.stdin || on
				o.stdinPlus = o.stdinPlus || !on
			case 'a':
				o.allexport = o.allexport || on
			case 'k':
				if on && (fam == famBash || fam == famKsh) {
					unclear("the option -k, which turns words after a command into environment")
				}
			case 'h':
				o.info = o.info || fam == famForeign
			case 'o':
				switch {
				case fam == famKsh && k+1 < len(t):
					if on {
						o.named(t[k+1:], unclear)
					}
					break cluster
				case fam == famBash || fam == famKsh:
					name(on)
				}
			case 'O':
				if fam == famBash {
					name(on)
				}
			case 'R', 'T':
				// They take a word in some of these shells and not in others.
				if fam == famKsh && !strings.HasPrefix(bn, "zsh") {
					unclear("the option " + t)
				}
			}
		}
	}
	o.rest = words[i:]
	if fam == famForeign && o.command && len(o.rest) > 0 {
		for _, w := range o.rest[1:] {
			if !w.Resolved || strings.HasPrefix(w.Text, "-") {
				unclear("a word after the command that may be an option")
				break
			}
		}
	}
	return o
}

func isBashLong(n string) bool {
	_, ok := bashLong[n]
	return ok
}

// named turns on an option given by name, as -o or -O NAME. zsh ignores
// case and underscores in one.
func (o *shellOpts) named(n string, unclear func(string)) {
	switch strings.ReplaceAll(strings.ToLower(n), "_", "") {
	case "allexport":
		o.allexport = true
	case "cdablevars":
		o.cdable = true
	case "keyword":
		unclear("the option keyword, which turns words after a command into environment")
	}
}
