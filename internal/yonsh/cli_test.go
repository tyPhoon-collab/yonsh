package yonsh

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/tyPhoon-collab/yonsh/internal/display"
	"github.com/tyPhoon-collab/yonsh/internal/history"
)

var binary string

func TestMain(m *testing.M) {
	// Test standalone calls even when the suite itself runs under yonsh.
	os.Unsetenv("YONSH_RUN_ID")
	dir, err := os.MkdirTemp("", "yonsh-test")
	if err != nil {
		panic(err)
	}
	binary = filepath.Join(dir, "yonsh")
	build := exec.Command("go", "build", "-o", binary, "github.com/tyPhoon-collab/yonsh")
	build.Stderr = os.Stderr
	if err = build.Run(); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func isolate(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("BASH_ENV", "")
}

func call(t *testing.T, input string, code int) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-c", input)
	cmd.Stdin = strings.NewReader("not inherited")
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || len(out) > display.Budget {
		t.Fatalf("%s: %v, %d bytes: %.300s", input, err, len(out), out)
	}
	return string(out)
}

func idOf(t *testing.T, out string) string {
	t.Helper()
	id := regexp.MustCompile(`[a-f0-9]{16}`).FindString(out)
	if id == "" {
		t.Fatalf("missing ID: %q", out)
	}
	return id
}

func TestHelpAndGuide(t *testing.T) {
	for _, arg := range []string{"help", "--help", "-h"} {
		out, err := exec.Command(binary, arg).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "Usage:") || len(out) >= display.Budget {
			t.Fatalf("%s: %v, %d bytes: %q", arg, err, len(out), out)
		}
	}
	out, err := exec.Command(binary, "guide").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Prefixes") || strings.Contains(string(out), "yonsh -c") || len(out) >= display.Budget {
		t.Fatalf("guide: %v, %d bytes: %q", err, len(out), out)
	}
	for _, args := range [][]string{{"--help", "extra"}, {"guide", "extra"}} {
		if out, err := exec.Command(binary, args...).CombinedOutput(); err == nil || !bytes.HasPrefix(out, []byte("yonsh: Not executed:")) {
			t.Fatalf("%v: %v, %q", args, err, out)
		}
	}
}

func TestVersion(t *testing.T) {
	for _, arg := range []string{"version", "--version"} {
		out, err := exec.Command(binary, arg).CombinedOutput()
		if err != nil || string(out) != "yonsh dev\n" {
			t.Fatalf("%s: %v, %q", arg, err, out)
		}
	}
	if out, err := exec.Command(binary, "version", "extra").CombinedOutput(); err == nil || !bytes.HasPrefix(out, []byte("yonsh: Not executed:")) {
		t.Fatalf("extra arg: %v, %q", err, out)
	}
}

func TestPrefixAndBash(t *testing.T) {
	isolate(t)
	t.Setenv("BASH_ENV", "init")
	os.WriteFile("init", []byte("echo init >> count\n"), 0600)
	for input, reason := range map[string]string{
		"touch marker":  "missing prefix",
		"!touch marker": "missing space",
		"?":             "missing command",
		" ":             "empty input",
	} {
		out := call(t, input, 2)
		if !strings.HasPrefix(out, "yonsh: Not executed: "+reason) || strings.Contains(out, "marker") || strings.Contains(out, "yonsh -c") {
			t.Fatalf("%q: %s", input, out)
		}
		if reason == "missing prefix" {
			for _, hint := range []string{"Bash", "? ", "! ", "& ", "@ ", "@ <id>", "? yonsh guide"} {
				if !strings.Contains(out, hint) {
					t.Errorf("missing %q in %q", hint, out)
				}
			}
		}
	}
	for _, name := range []string{"count", "marker"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatal(name)
		}
	}
	if out := call(t, "! touch marker", 0); out != "exit 0\n" {
		t.Fatal(out)
	}
	if b, _ := os.ReadFile("count"); string(b) != "init\n" {
		t.Fatal(string(b))
	}
	if _, err := os.Stat("marker"); err != nil {
		t.Fatal(err)
	}
	if out := call(t, "! cat; printf hello | cat; exit 23", 23); out != "exit 23\nhello" {
		t.Fatal(out)
	}
	call(t, "? false | true", 0)
	for _, input := range []string{"@ missing | wc -l", "! @ missing 2>/dev/null | wc -l"} {
		if out := call(t, input, 0); !strings.Contains(out, "reference failed") {
			t.Fatal(out)
		}
	}
}

func TestRunFacts(t *testing.T) {
	isolate(t)
	call(t, "@ missing | wc -l", 0)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", filepath.Join(os.Getenv("XDG_CACHE_HOME"), "yonsh", "history.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	err = db.QueryRow(`SELECT count(*) FROM runs WHERE mode='?' AND command='@ missing | wc -l'
		AND cwd=? AND shell='bash' AND state='finished' AND exit_code=0
		AND source_issue='reference_failed' AND output_issue IS NULL`, cwd).Scan(&count)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
	t.Setenv("PATH", t.TempDir())
	call(t, "? true", 2)
	err = db.QueryRow(`SELECT count(*) FROM runs WHERE state='not_started' AND exit_code IS NULL`).Scan(&count)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestReplay(t *testing.T) {
	isolate(t)
	out := call(t, `! printf '\033[31mhello\r\n'; printf error >&2`, 0)
	if strings.Contains(out, "hello") {
		t.Fatal(out)
	}
	ref := "@ " + idOf(t, out)
	for range 2 {
		if out = call(t, ref+" --stdout", 0); out != "exit 0\nhello\n" {
			t.Fatal(out)
		}
		if out = call(t, ref+" --stderr", 0); out != "exit 0\nerror" {
			t.Fatal(out)
		}
		if out = call(t, ref, 0); !strings.Contains(out, "hello") || !strings.Contains(out, "error") {
			t.Fatal(out)
		}
		if out = call(t, "@", 0); strings.Count(out, "\n") != 1 {
			t.Fatal(out)
		}
	}
	if out = call(t, ref+" --stdout | wc -c", 0); !strings.HasSuffix(strings.TrimSpace(out), "12") {
		t.Fatal(out)
	}
	if out = call(t, "@", 0); strings.Count(out, "\n") != 2 {
		t.Fatal(out)
	}
}

func TestRawReferences(t *testing.T) {
	isolate(t)
	t.Setenv("PATH", filepath.Dir(binary)+":"+os.Getenv("PATH"))
	id := idOf(t, call(t, `! printf '\033[31mhello\r\n'; printf error >&2`, 0))
	for _, tc := range []struct{ stream, want string }{
		{"--stdout", "\x1b[31mhello\r\n"}, {"--stderr", "error"},
	} {
		out, err := exec.Command(binary, "read", id, tc.stream).CombinedOutput()
		if err != nil || string(out) != tc.want {
			t.Fatal(err, string(out))
		}
	}
	entries, err := exec.Command(binary, "history").Output()
	if err != nil || string(entries) != call(t, "@", 0) || strings.Count(string(entries), "\n") != 1 {
		t.Fatal(err, string(entries))
	}
	if out := call(t, "@ | wc -l", 0); strings.TrimSpace(strings.TrimPrefix(out, "exit 0\n")) != "1" {
		t.Fatal(out)
	}
	if out := call(t, "! @ "+id+" --stdout | grep -q hello", 0); out != "exit 0\n" {
		t.Fatal(out)
	}
	if out := call(t, "? printf '@ '; yonsh read "+id+" --stderr", 0); out != "exit 0\n@ error" {
		t.Fatal(out)
	}
	if out := call(t, "! yonsh read missing 2>/dev/null | wc -l", 0); !strings.Contains(out, "reference failed") {
		t.Fatal(out)
	}
	if out := call(t, "? declare -F @ || echo absent", 0); out != "exit 0\nabsent\n" {
		t.Fatal(out)
	}
	for _, args := range [][]string{{"read"}, {"read", "missing"}, {"history", "extra"}} {
		if out, err := exec.Command(binary, args...).CombinedOutput(); err == nil || !bytes.HasPrefix(out, []byte("yonsh: reference failed")) {
			t.Fatal(args, err, string(out))
		}
	}
}

func TestDisplayBoundaries(t *testing.T) {
	isolate(t)
	n := display.Budget - len("exit 0\n")
	generate := func(n int) string { return call(t, fmt.Sprintf(`? printf '\033[32m%%0%dd' 1`, n), 0) }
	if out := generate(n); len(out) != display.Budget || !strings.HasSuffix(out, "1") {
		t.Fatal(len(out))
	}
	out := generate(n + 1)
	if strings.Contains(out, "00000000000000000000") {
		t.Fatal("preview leaked")
	}
	id := idOf(t, out)
	if !strings.Contains(out, "\n@ "+id+" | head\n") {
		t.Fatal(out)
	}
	if stream := call(t, "@ "+id+" --stdout", 0); !strings.Contains(stream, "@ "+id+" --stdout | head\n") {
		t.Fatal(stream)
	}
	if again := call(t, "@ "+id, 0); again != out {
		t.Fatal(again)
	}
	if out := call(t, "@ "+id+" | tail -c 1", 0); out != "exit 0\n1" {
		t.Fatal(out)
	}
}

func TestOutputLimitAndConcurrentReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("64 MiB boundary")
	}
	isolate(t)
	out := call(t, fmt.Sprintf("? head -c %d /dev/zero", history.OutputLimit), 0)
	if strings.Contains(out, "incomplete") {
		t.Fatal(out)
	}
	copied := call(t, "@ "+idOf(t, out)+" | head -c 1048576", 0)
	if !strings.Contains(copied, "1048576 bytes") || strings.Contains(copied, "incomplete") {
		t.Fatal(copied)
	}
	out = call(t, fmt.Sprintf("? head -c %d /dev/zero; printf x >&2; exit 19", history.OutputLimit), 19)
	if !strings.Contains(out, "incomplete: 64 MiB") {
		t.Fatal(out)
	}
	ref := "@ " + idOf(t, out)
	if out = call(t, ref, 0); !strings.Contains(out, "incomplete: 64 MiB") {
		t.Fatal(out)
	}
	if out = call(t, ref+" | wc -c", 0); !strings.Contains(out, strconv.Itoa(history.OutputLimit)) || !strings.Contains(out, "incomplete") {
		t.Fatal(out)
	}
}

func eventually(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timeout")
		}
		time.Sleep(30 * time.Millisecond)
	}
}

func TestLifecycle(t *testing.T) {
	isolate(t)
	id := idOf(t, call(t, "& cat; echo ready; sleep 30", 0))
	ref := "@ " + id
	t.Cleanup(func() { exec.Command(binary, "-c", "! stop "+id).Run() })
	eventually(t, func() bool { return call(t, ref, 0) == "running\nready\n" })
	fg := exec.Command(binary, "-c", "? sleep 30 & echo $! > child; wait")
	if err := fg.Start(); err != nil {
		t.Fatal(err)
	}
	defer fg.Process.Kill()
	var pid int
	eventually(t, func() bool {
		b, _ := os.ReadFile("child")
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return pid > 0
	})
	if err := fg.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	fg.Wait()
	if fg.ProcessState.ExitCode() != 143 {
		t.Fatal(fg.ProcessState)
	}
	eventually(t, func() bool { return syscall.Kill(pid, 0) == syscall.ESRCH })
	if out := call(t, ref, 0); out != "running\nready\n" {
		t.Fatal(out)
	}
	if out := call(t, "! stop "+id, 0); out != "exit 143 [stop requested]\n" {
		t.Fatal(out)
	}
	call(t, "! stop "+id, 2)
	if out := call(t, ref, 0); out != "exit 143 [stop requested]\nready\n" {
		t.Fatal(out)
	}
	stubborn := idOf(t, call(t, "& trap '' TERM; echo stubborn; sleep 30", 0))
	t.Cleanup(func() { exec.Command(binary, "-c", "! stop "+stubborn).Run() })
	eventually(t, func() bool { return call(t, "@ "+stubborn, 0) == "running\nstubborn\n" })
	if out := call(t, "! stop "+stubborn, 0); out != "exit 137 [stop requested]\n" {
		t.Fatal(out)
	}
	if list := call(t, "@", 0); strings.Count(list, "\n") != 3 || strings.Contains(list, "! stop") || !strings.Contains(list, "[stop requested]") {
		t.Fatal(list)
	}
}

func TestStorageFailure(t *testing.T) {
	isolate(t)
	os.WriteFile("file", nil, 0600)
	cwd, _ := os.Getwd()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(cwd, "file"))
	out := call(t, "! echo changed; exit 7", 7)
	if !strings.Contains(out, "changed") || !strings.Contains(out, "history unavailable") || strings.Contains(out, "@ ") {
		t.Fatal(out)
	}
	call(t, "& touch marker", 2)
	if _, err := os.Stat("marker"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestConcurrentHistory(t *testing.T) {
	isolate(t)
	const workers = 8
	done := make(chan error, workers)
	for i := range workers {
		go func() {
			cmd := exec.Command(binary, "-c", fmt.Sprintf("? echo %d", i))
			out, err := cmd.CombinedOutput()
			if err == nil && string(out) != fmt.Sprintf("exit 0\n%d\n", i) {
				err = fmt.Errorf("unexpected response: %s", out)
			}
			done <- err
		}()
	}
	for range workers {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if out := call(t, "@", 0); strings.Count(out, "\n") != workers {
		t.Fatal(out)
	}
	path := filepath.Join(os.Getenv("XDG_CACHE_HOME"), "yonsh", "history.sqlite3")
	h, err := sql.Open("sqlite3", path+"?_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	tx, err := h.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	out := call(t, "! echo saved-elsewhere; exit 13", 13)
	if !strings.Contains(out, "history unavailable") || strings.Contains(out, "@ ") {
		t.Fatal(out)
	}
}
