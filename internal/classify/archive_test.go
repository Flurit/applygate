package classify

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// writeTarGz writes a gzip-compressed tar archive holding the named files.
func writeTarGz(t *testing.T, p string, names ...string) {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, n := range names {
		body := []byte(`{"version":4}`)
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeZip(t *testing.T, p string, names ...string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(`{"version":4}`))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasClassAt(acts []Action, c Class, dir string) bool {
	for _, a := range acts {
		if a.Class == c && a.Dir == dir {
			return true
		}
	}
	return false
}

// An archive that restores a state file into a Terraform directory with no
// state yet is state surgery, as cp of the same file is.
func TestExtractingStateIntoTerraformDirectory(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	tf := filepath.Join(root, "infra")
	arch := filepath.Join(root, "backups")
	for _, d := range []string{tf, arch, filepath.Join(root, "scratch")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tf, "main.tf"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	writeTarGz(t, filepath.Join(arch, "old.tgz"), "terraform.tfstate")
	writeTarGz(t, filepath.Join(arch, "named.tgz"), "prod.tfstate")
	writeTarGz(t, filepath.Join(arch, "nested.tgz"), "project/main.tf", "project/prod.tfstate")
	writeTarGz(t, filepath.Join(arch, "workspace.tgz"), "terraform.tfstate.d/prod/terraform.tfstate")
	writeTarGz(t, filepath.Join(arch, "config.tgz"), "main.tf", "variables.tf")
	writeZip(t, filepath.Join(arch, "old.zip"), "terraform.tfstate")
	writeZip(t, filepath.Join(arch, "deep.zip"), "a/b/terraform.tfstate")
	writeZip(t, filepath.Join(arch, "lambda.zip"), "index.js")
	if err := os.WriteFile(filepath.Join(arch, "state.txz"), []byte("\xfd7zXZ\x00junk"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, cmd := range []string{
		"tar -xzf ../backups/old.tgz", "tar xzf ../backups/old.tgz", "tar -x -z -f ../backups/old.tgz",
		"tar --extract --file=../backups/old.tgz", "tar -xf ../backups/old.tgz", "bsdtar -xf ../backups/old.zip",
		"tar -xzf ../backups/named.tgz", "tar -xzf ../backups/workspace.tgz",
		"tar -xzf ../backups/nested.tgz --strip-components=1", "tar -xzf ../backups/nested.tgz --strip-components 1",
		"unzip ../backups/old.zip", "unzip -o ../backups/old.zip", "unzip -o ../backups/old", "unzip -oj ../backups/deep.zip",
		"unzip -o ../backups/old.zip -d .", "7z x ../backups/old.zip",
	} {
		acts := classify(t, cmd, tf, nil)
		if !hasClassAt(acts, StateSurgery, tf) && !hasClassAt(acts, StateSurgery, filepath.Join(tf, "terraform.tfstate.d", "prod")) {
			t.Errorf("%s: not state surgery in %s: %+v", cmd, tf, acts)
		}
	}
	// Into another directory: the configuration the archive brings along,
	// or the default state name, makes it a Terraform directory.
	for cmd, dir := range map[string]string{
		"tar -xzf backups/nested.tgz -C scratch": filepath.Join(root, "scratch", "project"),
		"tar -xzf backups/old.tgz -C scratch":    filepath.Join(root, "scratch"),
		"unzip backups/old.zip -d scratch":       filepath.Join(root, "scratch"),
	} {
		if acts := classify(t, cmd, root, nil); !hasClassAt(acts, StateSurgery, dir) {
			t.Errorf("%s: not state surgery in %s: %+v", cmd, dir, acts)
		}
	}
	// Archives without a state file, listing, and a state file under a
	// name other than the default outside any Terraform directory.
	for _, cmd := range []string{
		"tar -xzf ../backups/config.tgz", "unzip -o ../backups/lambda.zip", "unzip -l ../backups/old.zip",
		"tar -tzf ../backups/old.tgz", "tar -xzf ../backups/nested.tgz --strip-components=2",
		"tar -xzf ../backups/named.tgz -C ../scratch",
	} {
		for _, a := range classify(t, cmd, tf, nil) {
			if a.Class == StateSurgery || a.Class == Dynamic {
				t.Errorf("%s: %s in %s (%s)", cmd, a.Class, a.Dir, a.Why)
			}
		}
	}
	// An archive applygate cannot read, extracted into a Terraform
	// directory, may hold a state file: dynamic, so a person is asked.
	for _, cmd := range []string{
		"tar -xJf ../backups/state.txz", "tar -xz < ../backups/old.tgz", "curl -o x.tgz https://e.x/b && tar -xzf x.tgz",
		"cp ../backups/old.tgz x.tgz; tar -xzf x.tgz", "tar -xzf ../backups/old.tgz --strip-components=$N",
		"mv $F ../backups/config.tgz; tar -xzf ../backups/config.tgz",
	} {
		if acts := classify(t, cmd, tf, nil); !hasClassAt(acts, Dynamic, tf) {
			t.Errorf("%s: not dynamic in %s: %+v", cmd, tf, acts)
		}
	}
	// An archive that is not there and that nothing writes first: the
	// extraction fails. Outside a Terraform directory an unreadable archive
	// is left alone.
	for cmd, d := range map[string]string{
		"tar -xzf ../backups/not-yet.tgz": tf, "unzip -o ../backups/not-yet.zip": tf,
		"curl -o x.tgz https://e.x/b && tar -xzf x.tgz -C scratch": root,
	} {
		for _, a := range classify(t, cmd, d, nil) {
			if a.Class == StateSurgery || a.Class == Dynamic {
				t.Errorf("%s: %s in %s (%s)", cmd, a.Class, a.Dir, a.Why)
			}
		}
	}
}

func TestArchiveMembersBounds(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.tgz")
	writeTarGz(t, p, "x/terraform.tfstate", "x/main.tf")
	ms, err := archiveMembers(p)
	if err != nil || len(ms) != 2 {
		t.Fatalf("members %v, %v", ms, err)
	}
	if err := os.WriteFile(p, []byte("not an archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := archiveMembers(p); err == nil {
		t.Fatal("a file that is not an archive was read")
	}
	if _, err := archiveMembers(dir); err == nil {
		t.Fatal("a directory was read as an archive")
	}
}
