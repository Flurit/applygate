package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Flurit/applygate/internal/config"
)

// trust approves the bytes it showed, and refuses a file changed before the
// person confirmed (finding 3S3).
type swapAfterShow struct {
	path, swapped string
	done          bool
}

func (s *swapAfterShow) Read(p []byte) (int, error) {
	if s.done {
		return 0, io.EOF
	}
	s.done = true
	os.WriteFile(s.path, []byte(s.swapped), 0o644)
	return copy(p, "trust\n"), nil
}

func TestTrustRefusesASwappedConfig(t *testing.T) {
	config.TrustAll = false
	t.Cleanup(func() { config.TrustAll = true })
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	old := isTerminal
	isTerminal = func(io.Reader) bool { return true }
	t.Cleanup(func() { isTerminal = old })
	repo := t.TempDir()
	p := filepath.Join(repo, config.FileName)
	os.WriteFile(p, []byte("version: 1\nenvironments:\n  - {name: core, tier: protected, match: {paths: [\"infra/**\"]}}\n"), 0o644)
	var out, errb bytes.Buffer
	rc := cmdTrust([]string{"--cwd", repo}, &swapAfterShow{path: p, swapped: "version: 1\n"}, &out, &errb)
	b, _ := os.ReadFile(p)
	if rc == 0 || config.Trusted(p, b) || !strings.Contains(errb.String(), "changed while it was shown") {
		t.Fatalf("a swapped config was trusted: rc %d %s", rc, errb.String())
	}
	if !strings.Contains(out.String(), "environments:\n") {
		t.Fatalf("the config is not shown with its line breaks:\n%s", out.String())
	}
}
