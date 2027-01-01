package shell

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// optSpec lists the options of a wrapper, as its getopt_long call does. What
// matters is which of them take the next word: `sudo -nu deploy CMD` runs
// CMD, not deploy.
type optSpec struct {
	short map[byte]optArg
	long  map[string]longOpt
}

type longOpt struct {
	arg  optArg
	name string // the short option it stands for, else its own name
}

// optArg says whether an option takes a value.
type optArg int

const (
	optNone   optArg = iota
	optValue         // the rest of its word, else the next word
	optGlued         // the rest of its word, or none
	optEither        // optValue in some versions and optGlued in others
)

// optionsOf reads a specification. short is as in getopt: a letter with ":"
// after it takes a value, with "::" only a glued one, and with ":::" it
// depends on the version. long holds names with colons in the same way, and "=c" when the name stands for the short
// option c: "user:=u".
func optionsOf(short, long string) *optSpec {
	s := &optSpec{short: map[byte]optArg{}, long: map[string]longOpt{}}
	arg := func(colons string) optArg { return optArg(len(colons)) }
	for i := 0; i < len(short); {
		n := i + 1
		for n < len(short) && short[n] == ':' {
			n++
		}
		s.short[short[i]] = arg(short[i+1 : n])
		i = n
	}
	for _, f := range strings.Fields(long) {
		spec, name, _ := strings.Cut(f, "=")
		l := strings.TrimRight(spec, ":")
		if name == "" {
			name = l
		}
		s.long[l] = longOpt{arg: arg(spec[len(l):]), name: name}
	}
	return s
}

// lookup finds a long option by its name or by an abbreviation that fits no
// other one, as getopt_long does.
func (s *optSpec) lookup(name string) (longOpt, bool) {
	if o, ok := s.long[name]; ok {
		return o, true
	}
	var found longOpt
	n := 0
	for l, o := range s.long {
		if strings.HasPrefix(l, name) && (n == 0 || o != found) {
			found = o
			n++
		}
	}
	return found, n == 1
}

// wrapperOptions are the options of the wrappers the analysis takes apart,
// from their manuals and sources. An option of any version or system is
// listed when it means the same in the others or does not exist there.
var wrapperOptions = map[string]*optSpec{
	"sudo": optionsOf("Aa:BbC:c:D:Eeg:Hh:iKklNnPp:R:r:SsT:t:U:u:Vv",
		"askpass auth-type: background bell close-from: login-class: chdir:=D preserve-env:: edit group: set-home help host: login=i "+
			"remove-timestamp reset-timestamp list non-interactive no-update preserve-groups prompt: chroot: role: stdin shell=s type: "+
			"command-timeout: other-user: user: version validate"),
	"doas":    optionsOf("a:C:Lnsu:", ""),
	"su":      suOptions,
	"runuser": suOptions,
	"exec":    optionsOf("cla:", ""),
	"command": optionsOf("pvV", ""),
	"builtin": optionsOf("", ""),
	"noglob":  optionsOf("", ""), "nocorrect": optionsOf("", ""), "-": optionsOf("", ""),
	"nohup":      optionsOf("", "help version"),
	"chronic":    optionsOf("ve", ""),
	"unbuffer":   optionsOf("p", ""),
	"setsid":     optionsOf("cfwhV", "ctty fork wait help version"),
	"caffeinate": optionsOf("dimsut:w:", ""),
	"time":       optionsOf("af:hlo:pqvV", "append format: output: portability quiet verbose help version"),
	"nice":       optionsOf("0123456789hn:V", "adjustment: help version"),
	"ionice":     optionsOf("c:n:p:P:u:thV", "class: classdata: pid: pgid: uid: ignore help version"),
	"stdbuf":     optionsOf("i:o:e:hV", "input: output: error: help version"),
	"taskset":    optionsOf("apchV", "all-tasks pid cpu-list help version"),
	"timeout":    optionsOf("fhk:ps:vV", "foreground kill-after: preserve-status signal: verbose help version"),
	"flock": optionsOf("sxeunoFw:E:c:hV", "shared exclusive unlock nonblock=n nonblocking=n nb=n timeout: wait: conflict-exit-code: close "+
		"no-fork verbose fcntl command:=c help version"),
	"watch": optionsOf("bcCd::efghn:pq:rs:tvwx", "beep color no-color differences:: errexit follow chgexit help interval: precise equexit: "+
		"no-rerun shotsdir: no-title version no-wrap exec=x"),
	"chroot": optionsOf("u:g:G:hnV", "groups: userspec: skip-chdir help version"),
	"nsenter": optionsOf("aC::cehFG:::i::m::N:n::p::r::S:::T::t:U::u::VW:::w::Z", "all target: mount:: uts:: ipc:: net:: net-socket: pid:: user:: "+
		"user-parent cgroup:: time:: setuid::: setgid::: preserve-credentials keep-caps root:: wd:: wdns::: env no-fork join-cgroup "+
		"follow-context help version"),
	"unshare": optionsOf("CcfG:hil:mnpR:rS:TUuVw:", "mount:: uts:: ipc:: net:: pid:: user:: cgroup:: time:: fork forward-signals kill-child:: "+
		"mount-proc:: mount-binfmt:: map-user: map-users: map-group: map-groups: map-root-user map-current-user map-auto map-subids "+
		"owner: propagation: setgroups: keep-caps setuid: setgid: root: wd:=w monotonic: boottime: load-interp: help version"),
	"script": optionsOf("aB:c:dE:efF::hI:km:O:o:pqrT:t::V", "append command:=c echo: return flush force log-io: log-out: log-in: log-timing: "+
		"logging-format: output-limit: quiet timing:: help version"),
	"xargs": optionsOf("0a:d:E:e::I:i::J:L:l::n:oP:pR:rS:s:tx", "null=0 arg-file:=a delimiter:=d eof:: replace::=i max-lines::=l max-args: "+
		"open-tty interactive no-run-if-empty max-chars: verbose show-limits exit max-procs: process-slot-var: help version"),
	"parallel": optionsOf("0a:C:cd:E:e::hI:i::J:j:kL:l::MmN:n:P:pqrS:s:tU:uVvWwXx", "arg-file: arg-file-sep: arg-sep: bar basefile: bf: bg "+
		"block: block-size: cat citation cleanup colsep: compress compress-program: controlmaster csv delay: delimiter: dry-run dryrun env: "+
		"eof:: eta fg fifo filter: filter-hosts files group halt: halt-on-error: header: help hostgroups id: interactive jobs: joblog: "+
		"keep-order latest-line lb limit: line-buffer linebuffer load: max-args: max-chars: max-lines:: max-procs: max-replace-args: "+
		"memfree: memsuspend: nice: no-notice no-run-if-empty noswap null number-of-cores number-of-cpus number-of-threads onall "+
		"nonall open-tty pipe pipe-part pipepart plain plus profile: progress quote recend: recstart: regexp remove-rec-sep "+
		"replace:: results: resume resume-failed retries: retry-failed return: round-robin rpl: rrs semaphore semaphore-name: "+
		"semaphore-timeout: seqreplace: shebang shellquote shuf skip-first-line sql: sshdelay: ssh: sshlogin: sshloginfile: slf: st: tag "+
		"tagstring: tempdir: template: termseq: timeout: tmpdir: tmux tmuxpane total-jobs: total: tr transfer transferfile: trc: trim: "+
		"tty ungroup use-cpus-instead-of-cores use-cores-instead-of-threads use-sockets-instead-of-threads verbose version wait wd: "+
		"will-cite workdir: xargs"),
	"ssh": optionsOf("1246AaB:b:Cc:D:E:e:F:fGgI:i:J:KkL:l:Mm:NnO:o:P:p:Q:qR:S:sTtVvW:w:XxYy", ""),
	"devbox": optionsOf("c:e:hlq", "config: env: env-file: environment: help list all-projects omit-nix-env pure quiet recompute "+
		"trace"),
}

var suOptions = optionsOf("c:fG:g:hlmPps:Tu:Vw:", "preserve-environment whitelist-environment: group: supp-group: login=l command:=c "+
	"session-command:=c fast pty no-pty shell:=s user:=u help version")

// readOpt is an option found on a command line.
type readOpt struct {
	name string
	val  Word
}

// optReading is one way to read a wrapper's command line.
type optReading struct {
	opts []readOpt
	rest []Word // the words after the options
}

func (r optReading) has(name string) bool {
	_, ok := r.value(name)
	return ok
}

// value returns the value of the last option of that name.
func (r optReading) value(name string) (Word, bool) {
	for i := len(r.opts) - 1; i >= 0; i-- {
		if r.opts[i].name == name {
			return r.opts[i].val, true
		}
	}
	return Word{}, false
}

// maxReadings bounds the readings of a line with options that are not known.
const maxReadings = 8

// readOptions reads the options before a wrapper's first operand, or with
// permute all of them, leaving the operands. An option that is not listed
// may take the next word or not: both readings are returned. unclear is set
// when an option cannot be read at all.
func (s *optSpec) readOptions(words []Word, permute bool) (out []optReading, unclear bool) {
	var walk func(r optReading, ws []Word)
	walk = func(r optReading, ws []Word) {
		var operands []Word
		for len(ws) > 0 {
			w := ws[0]
			// Only the text before a part that is not known can be read.
			known := w.Text
			if !w.Resolved {
				known = w.Prefix
			}
			if known == "" || known[0] != '-' || known == "-" && w.Resolved {
				if !permute {
					break
				}
				operands = append(operands, w)
				ws = ws[1:]
				continue
			}
			ws = ws[1:]
			if known == "--" && w.Resolved {
				break
			}
			// A value is the rest of the word from n on, or the next word.
			value := func(arg optArg, n int, glued bool) (v Word) {
				switch {
				case arg != optNone && glued:
					v = Word{Text: w.Text[n:], Resolved: w.Resolved, Prefix: known[n:], Why: w.Why, why: w.why}
				case arg == optValue && len(ws) > 0:
					v, ws = ws[0], ws[1:]
				}
				return v
			}
			unknown, done := false, false // unknown: the next word may be a value
			if name, isLong := strings.CutPrefix(known, "--"); isLong {
				name, _, eq := strings.Cut(name, "=")
				o, ok := s.lookup(name)
				switch {
				case !w.Resolved && !eq:
					unclear = true
				case ok:
					r.opts = append(r.opts, readOpt{o.name, value(o.arg, len("--")+len(name)+1, eq)})
					unknown = o.arg == optEither && !eq
				default:
					unknown = !eq && !negativeNice(s, name)
				}
			} else {
				for k := 1; k < len(known) && !done; k++ {
					arg, ok := s.short[known[k]]
					if !ok {
						unknown = true
						break
					}
					glued := k+1 < len(known) || !w.Resolved
					done = arg == optValue || arg != optNone && glued
					r.opts = append(r.opts, readOpt{known[k : k+1], value(arg, k+1, glued)})
					unknown = arg == optEither && !glued
				}
				unclear = unclear || !w.Resolved && !done
			}
			if unknown && len(ws) > 0 && !strings.HasPrefix(ws[0].Text, "-") {
				if len(out) >= maxReadings {
					unclear = true
					continue
				}
				with := optReading{opts: append([]readOpt(nil), r.opts...)}
				walk(with, append(append([]Word(nil), operands...), ws[1:]...))
			}
		}
		r.rest = append(operands, ws...)
		out = append(out, r)
	}
	walk(optReading{}, words)
	return out, unclear
}

// negativeNice reports nice --5, the old form of nice -n -5.
func negativeNice(s *optSpec, name string) bool {
	return s == wrapperOptions["nice"] && strings.Trim(name, "0123456789") == ""
}

// unwrap reads the options of the wrapper in c and runs follow on what they
// leave, for each way to read them.
func (a *analyzer) unwrap(c *callCtx, follow func(optReading)) {
	readings, unclear := wrapperOptions[c.bn].readOptions(c.rest, false)
	if unclear {
		a.unclearOption(c)
	}
	for _, r := range readings {
		follow(r)
	}
}

func (a *analyzer) unclearOption(c *callCtx) {
	a.unbounded(c.st, c.via, joinWords(c.args), c.bn+" with an option that cannot be read, so what it runs is not certain")
}

// dropWords drops the first n words of ws.
func dropWords(ws []Word, n int) []Word { return ws[min(n, len(ws)):] }

// timeProgram gives a timed command whose first word is an option back its
// program: sh and bash in POSIX mode run time -f FMT CMD as the program time,
// where bash otherwise looks for a program named -f.
func timeProgram(s *syntax.Stmt) *syntax.Stmt {
	if s == nil {
		return s
	}
	call, ok := s.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) > 0 || len(call.Args) == 0 || !strings.HasPrefix(call.Args[0].Lit(), "-") {
		return s
	}
	timed, args := *s, *call
	args.Args = append([]*syntax.Word{{Parts: []syntax.WordPart{&syntax.Lit{Value: "time"}}}}, call.Args...)
	timed.Cmd = &args
	return &timed
}

var assignment = regexp.MustCompile(`^[^/=][^=]*=`)
