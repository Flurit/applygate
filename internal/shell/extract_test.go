package shell

import "testing"

func TestExtractsAndArchiveWritten(t *testing.T) {
	for _, c := range []struct {
		cmd     string
		archive string
		strip   int
		flat    bool
		written bool
	}{
		{cmd: "tar -xzf a.tgz", archive: "a.tgz"},
		{cmd: "tar xzf a.tgz", archive: "a.tgz"},
		{cmd: "tar -x -f a.tgz --strip-components=2", archive: "a.tgz", strip: 2},
		{cmd: "tar --extract --file a.tgz --strip-components 1", archive: "a.tgz", strip: 1},
		{cmd: "tar -xz", archive: "-"},
		{cmd: "unzip -o b.zip", archive: "b.zip"},
		{cmd: "unzip -j b.zip -d out", archive: "b.zip", flat: true},
		{cmd: "7z e c.7z", archive: "c.7z", flat: true},
		// The archive an earlier step writes, and not the call's own writes.
		{cmd: "curl -o a.tgz https://e.x/a && tar -xzf a.tgz", archive: "a.tgz", written: true},
		{cmd: "cp ../x.zip b.zip; unzip -o b.zip", archive: "b.zip", written: true},
		{cmd: "tar -xzf a.tgz && tar -xzf a.tgz", archive: "a.tgz", written: true},
	} {
		r := Analyze(c.cmd, Options{Dir: "/repo", ReadFile: fakeFS(nil)})
		last := r.Invocations[len(r.Invocations)-1]
		ex, ok := Extracts(ProgName(last.Args[0].Text), last.Args[1:])
		if !ok || ex.Archive.Text != c.archive || ex.Strip != c.strip || ex.Flat != c.flat {
			t.Errorf("%s: Extracts = %+v, %v", c.cmd, ex, ok)
		}
		if last.ArchiveWritten != c.written {
			t.Errorf("%s: ArchiveWritten = %v, want %v", c.cmd, last.ArchiveWritten, c.written)
		}
	}
	for _, cmd := range []string{"tar -czf a.tgz x", "tar -tzf a.tgz", "unzip -l b.zip", "7z a c.7z x"} {
		r := Analyze(cmd, Options{Dir: "/repo", ReadFile: fakeFS(nil)})
		inv := r.Invocations[0]
		if _, ok := Extracts(ProgName(inv.Args[0].Text), inv.Args[1:]); ok {
			t.Errorf("%s: read as an extraction", cmd)
		}
	}
}
