package classify

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Flurit/applygate/internal/shell"
)

// archiveStateWrites classifies an extraction (tar -x, unzip, 7z x) that
// lands a state file in a Terraform directory as state surgery, as copying
// one there is: restoring an old state from a backup archive is how an
// agent makes Terraform manage, and then destroy, resources it no longer
// owns. The archive's member list is read from disk. A state file landing
// where one already is, or under the default name, counts as it does for
// cp; another state file counts when its directory holds Terraform
// configuration or the archive brings some along. An archive that cannot be
// read (written by an earlier step of the command, standard input, a format
// other than tar, gzip, bzip2 or zip, too large) extracted into a Terraform
// directory is dynamic: what it holds is unknown. A missing archive that no
// earlier step writes makes the extraction fail, and counts for nothing.
func archiveStateWrites(base Action, name string, args []shell.Word, dir string, opt Options) []Action {
	ex, ok := shell.Extracts(name, args)
	if !ok {
		return nil
	}
	dests := writeTargets(name, args, dir, opt.Home)
	if len(dests) == 0 {
		return nil
	}
	var members []string
	var err error = errors.New("its name is not known before the command runs")
	if ex.Archive.Resolved && ex.Archive.Text == "-" {
		err = errors.New("it is read from standard input")
	} else if ex.Archive.Resolved && ex.Archive.Text != "" {
		p := absPath(dir, ex.Archive.Text, opt.Home)
		if _, serr := os.Stat(p); name == "unzip" && serr != nil && path.Ext(p) == "" {
			p += ".zip" // unzip tries ARCHIVE.zip
		}
		if opt.archiveWritten {
			err = errors.New("an earlier step of this command writes it")
		} else {
			members, err = archiveMembers(p)
			if errors.Is(err, errArchiveMissing) {
				// Nothing writes it first: the extraction fails.
				return nil
			}
		}
	}
	var out []Action
	seen := map[string]bool{}
	add := func(class Class, d, why string) {
		if seen[d] {
			return
		}
		seen[d] = true
		a := base
		a.Dir, a.AnyDir = d, false
		a.Class, a.Engine, a.Why = class, "file", why
		a.TouchesState = class == StateSurgery
		out = append(out, a)
	}
	if err != nil {
		for _, d := range dests {
			if fi, serr := os.Stat(d); serr == nil && fi.IsDir() && tfDir(d) {
				add(Dynamic, d, name+" extracts an archive applygate cannot read ("+err.Error()+") into Terraform directory "+d+"; it may hold a state file")
			}
		}
		return out
	}
	// The directories, as the archive lays them out, that hold Terraform
	// configuration of their own.
	cfg := map[string]bool{}
	var states []string
	for _, m := range members {
		m, ok := landing(m, ex)
		if !ok {
			continue
		}
		b := path.Base(m)
		switch {
		case isStateFile(b) || strings.Contains("/"+m, "/terraform.tfstate.d/"):
			states = append(states, m)
		case tfFile(b) || b == "terragrunt.hcl":
			cfg[path.Dir(m)] = true
		}
	}
	// macOS tar stores a file's extended attributes as a "._" member next
	// to it; name the state file itself where there is one.
	slices.SortStableFunc(states, func(a, b string) int {
		return cmpBool(strings.HasPrefix(path.Base(a), "._"), strings.HasPrefix(path.Base(b), "._"))
	})
	for _, d := range dests {
		for _, m := range states {
			t := filepath.Join(d, filepath.FromSlash(m))
			if cfg[path.Dir(m)] || tfDir(filepath.Dir(t)) || overwrites(t) {
				add(StateSurgery, filepath.Dir(t), name+" extracts state file "+t+" from archive "+ex.Archive.Text)
			}
		}
	}
	return out
}

// landing is where member m lands relative to the extraction directory,
// after --strip-components or -j; false when it lands nowhere (stripped
// away, or a directory entry).
func landing(m string, ex shell.Extraction) (string, bool) {
	if strings.HasSuffix(m, "/") {
		return "", false
	}
	m = strings.TrimLeft(path.Clean("/"+strings.ReplaceAll(m, "\\", "/")), "/")
	if ex.Flat {
		m = path.Base(m)
	}
	for i := 0; i < ex.Strip; i++ {
		_, rest, ok := strings.Cut(m, "/")
		if !ok {
			return "", false
		}
		m = rest
	}
	return m, m != "" && m != "."
}

// Bounds on reading an archive inside a hook: past them the archive counts
// as unreadable.
const (
	maxArchiveBytes   = 64 << 20 // decompressed bytes read through a tar stream
	maxArchiveMembers = 100000
)

var (
	errArchiveTooLarge = errors.New("it is too large to read in a hook")
	errArchiveMissing  = errors.New("it does not exist")
)

// archiveMembers lists the member names of the archive at p, by its
// content, not its name: tar, gzip- or bzip2-compressed tar, or zip.
func archiveMembers(p string) ([]string, error) {
	f, err := os.Open(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errArchiveMissing
		}
		return nil, errors.New("it cannot be opened")
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New("it is not a regular file")
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, errors.New("it cannot be read")
	}
	switch {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")) || bytes.HasPrefix(head, []byte("PK\x05\x06")):
		zr, err := zip.NewReader(f, fi.Size())
		if err != nil {
			return nil, errors.New("it is not a zip archive applygate can read")
		}
		if len(zr.File) > maxArchiveMembers {
			return nil, errArchiveTooLarge
		}
		out := make([]string, 0, len(zr.File))
		for _, zf := range zr.File {
			out = append(out, zf.Name)
		}
		return out, nil
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}):
		zr, err := gzip.NewReader(bufio.NewReader(f))
		if err != nil {
			return nil, errors.New("it is not a gzip file applygate can read")
		}
		return tarMembers(zr)
	case bytes.HasPrefix(head, []byte("BZh")):
		return tarMembers(bzip2.NewReader(bufio.NewReader(f)))
	case len(head) >= 262 && string(head[257:262]) == "ustar":
		return tarMembers(f)
	}
	return nil, errors.New("its format is not tar, gzip, bzip2 or zip")
}

func tarMembers(r io.Reader) ([]string, error) {
	lr := &io.LimitedReader{R: r, N: maxArchiveBytes}
	tr := tar.NewReader(lr)
	var out []string
	for {
		h, err := tr.Next()
		if err != nil && lr.N <= 0 {
			// The bound cut the stream: the list may be short.
			return nil, errArchiveTooLarge
		}
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, errors.New("it is not a tar archive applygate can read")
		}
		if len(out) >= maxArchiveMembers {
			return nil, errArchiveTooLarge
		}
		if h.Typeflag != tar.TypeDir {
			out = append(out, h.Name)
		}
	}
}

func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}
