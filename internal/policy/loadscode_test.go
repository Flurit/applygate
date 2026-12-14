package policy

import "testing"

func TestLoadsCodeVar(t *testing.T) {
	for cmd, want := range map[string]bool{
		"BASH_ENV=/tmp/s.sh bash -c true":                      true,
		"export BASH_ENV=/tmp/s.sh; bash -c true":              true,
		"env BASH_ENV=/tmp/s.sh bash -c true":                  true,
		"cd x && LD_PRELOAD=/tmp/x.so ls":                      true,
		"ENV=/tmp/s.sh sh -c true":                             true,
		"NODE_OPTIONS='--require /tmp/x.js' npm test":          true,
		"PYTHONSTARTUP=/tmp/x.py python3 -i":                   true,
		"ENV=prod ./deploy.sh":                                 false,
		"NODE_OPTIONS=--max-old-space-size=4096 npm run build": false,
		"NODE_ENV=production npm run build":                    false,
		"MY_BASH_ENV=1 ls":                                     false,
		"echo $LD_PRELOAD":                                     false,
		"grep -r BASH_ENV docs":                                false,
		"LD_LIBRARY_PATH=/opt/lib ./app":                       false,
	} {
		if got := loadsCodeVar.MatchString(cmd); got != want {
			t.Errorf("%s: %v, want %v", cmd, got, want)
		}
	}
}
