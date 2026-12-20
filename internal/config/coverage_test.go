package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Database coverage is on by default. Only the user or system config may
// turn it off: a repository config, which an agent can edit, may only turn
// it on, and under a managed install only the system config decides.
func TestCoverageDatabases(t *testing.T) {
	oldSys, oldTrust := SystemDir, TrustAll
	SystemDir, TrustAll = "", true
	defer func() { SystemDir, TrustAll = oldSys, oldTrust }()
	base := t.TempDir()
	write := func(path, body string) string {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	bare := filepath.Join(base, "work", "app")
	off := filepath.Join(base, "off", "svc")
	on := filepath.Join(base, "on", "svc")
	os.MkdirAll(bare, 0o755)
	os.MkdirAll(off, 0o755)
	os.MkdirAll(on, 0o755)
	write(filepath.Join(base, "off", FileName), "coverage:\n  databases: false\n")
	write(filepath.Join(base, "on", FileName), "coverage:\n  databases: true\n")
	userOff := write(filepath.Join(base, "user", "off.yaml"), "coverage: {databases: false}\n")
	userOn := write(filepath.Join(base, "user", "on.yaml"), "coverage: {databases: true}\n")
	load := func(user, dir string) *Config {
		t.Helper()
		c, err := Load(user, dir)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	if !Default().DatabasesOn() || !load("", bare).DatabasesOn() {
		t.Error("no setting: database coverage is off; want on")
	}
	if load(userOff, bare).DatabasesOn() {
		t.Error("coverage.databases: false in the user config: on; want off")
	}
	if load(userOn, bare).DatabasesOn() != true {
		t.Error("coverage.databases: true in the user config: off; want on")
	}
	c := load("", off)
	if !c.DatabasesOn() {
		t.Error("coverage.databases: false in a repository config turned coverage off")
	}
	if !strings.Contains(strings.Join(c.Deprecations, "\n"), "coverage.databases: false") {
		t.Errorf("the ignored setting is not reported: %q", c.Deprecations)
	}
	if !load(userOff, on).DatabasesOn() {
		t.Error("a repository config's coverage.databases: true did not turn coverage back on")
	}

	// Under a managed install the user config may not turn it off; the
	// system config may.
	SystemDir = filepath.Join(base, "etc")
	write(SystemPath(), "mode: enforce\n")
	if !load(userOff, bare).DatabasesOn() {
		t.Error("managed install: the user config turned database coverage off")
	}
	// The system file's ownership check fails under a temporary directory,
	// so its layer is merged directly.
	sys := Default()
	if err := mergeBytes(sys, SystemPath(), []byte("coverage: {databases: false}\n"), layerSystem); err != nil || sys.DatabasesOn() {
		t.Errorf("the system config's coverage.databases: false was not applied (%v)", err)
	}
}
