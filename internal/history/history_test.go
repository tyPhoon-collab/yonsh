package history

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCacheLocation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, base := range []string{"", "relative", t.TempDir()} {
		t.Setenv("XDG_CACHE_HOME", base)
		want := base
		if !filepath.IsAbs(base) {
			want = filepath.Join(os.Getenv("HOME"), ".cache")
		}
		if dir, err := cacheDir(); err != nil || dir != filepath.Join(want, "yonsh") {
			t.Fatal(dir, err)
		}
	}
}

func TestRunConstraintsAndRecovery(t *testing.T) {
	h, err := openHistory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	r, err := h.Begin(Input{Mode: "?", Command: "true", Cwd: "/tmp", Shell: "bash"})
	if err != nil {
		t.Fatal(err)
	}
	r.release() // Simulate a lost monitor.
	for _, change := range []string{
		"exit_code=0", "state='finished'", "state='finished',exit_code=256",
		"stop_requested=1", "source_issue='history_full'", "output_issue='reference_failed'",
	} {
		if _, err := h.db.Exec("UPDATE runs SET " + change); err == nil {
			t.Errorf("accepted %s", change)
		}
	}
	if err := h.recover(); err != nil {
		t.Fatal(err)
	}
	if err := h.Replay(r.ID, 0, &bytes.Buffer{}, func(o Outcome) {
		if o.State != "unknown" || o.ExitCode != nil {
			t.Fatal(o)
		}
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBudget(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	h, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	input := Input{Mode: "?", Command: "echo", Cwd: "/tmp", Shell: "bash"}
	code := 0
	begin := func() *Record {
		r, e := h.Begin(input)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	live := begin()
	if err := h.db.QueryRow("SELECT 2*size_bytes+5 FROM runs WHERE id=?", live.ID).Scan(&h.limit); err != nil {
		t.Fatal(err)
	}
	live.Append(1, []byte("ab"))
	old := begin()
	old.Append(1, []byte("abc"))
	if err := old.Finish("finished", &code, ""); err != nil {
		t.Fatal(err)
	}
	next := begin()
	next.Append(2, []byte("1234"))
	if err := next.Finish("finished", &code, "reference_failed"); err != nil {
		t.Fatal(err)
	}
	if err = h.Replay(old.ID, 0, &bytes.Buffer{}, func(Outcome) {}); err == nil {
		t.Fatal("old retained")
	}
	var b bytes.Buffer
	if err = h.Replay(next.ID, 0, &b, func(o Outcome) {
		if o.OutputIssue != "history_full" || o.SourceIssue != "reference_failed" || o.ExitCode == nil || *o.ExitCode != 0 {
			t.Fatal(o)
		}
	}); err != nil || b.String() != "123" {
		t.Fatal(err, b.String())
	}
	if err := live.Finish("finished", &code, ""); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = h.db.QueryRow("SELECT count(*) FROM chunks").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	var used, actual int64
	if err = h.db.QueryRow(`SELECT used_bytes,(SELECT sum(size_bytes) FROM runs) FROM usage`).Scan(&used, &actual); err != nil || used != actual || used != h.limit {
		t.Fatal(used, actual, err)
	}
	info, err := os.Stat(h.dir)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatal(info, err)
	}
	files, _ := os.ReadDir(h.dir)
	for _, f := range files {
		info, err := f.Info()
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatal(f.Name(), err)
		}
	}
}
