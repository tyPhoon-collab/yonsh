package yonsh

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/tyPhoon-collab/yonsh/internal/display"
	"github.com/tyPhoon-collab/yonsh/internal/history"
)

func self(role string, args ...string) (*exec.Cmd, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(path, args...)
	cmd.Args[0] = "yonsh:" + role
	return cmd, nil
}

func launch(command string) int {
	cmd, err := self("monitor", command)
	if err != nil {
		return fail(err.Error())
	}
	r, w, err := os.Pipe()
	if err != nil {
		return fail(err.Error())
	}
	defer r.Close()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.ExtraFiles = []*os.File{w}
	err = cmd.Start()
	w.Close()
	if err != nil {
		return fail("Not started: " + err.Error())
	}
	cmd.Process.Release()
	msg, err := io.ReadAll(io.LimitReader(r, display.Budget))
	if err != nil || len(msg) == 0 {
		return fail("Monitor disconnected; check @ before retrying")
	}
	if !strings.HasPrefix(string(msg), "running ") && !strings.HasPrefix(string(msg), "exit 0 ") {
		return fail(string(msg))
	}
	os.Stdout.Write(msg)
	return 0
}

const stopGrace = 2 * time.Second

// The guard owns its process group until it kills it. EOF also fires if
// the monitor dies, without a lookup or a race against PID reuse.
func guard(command, id string) int {
	if syscall.Getpgrp() != os.Getpid() {
		return 125
	}
	// Catch SIGTERM in guard so signaling the process group does not kill guard;
	// Go's registered handler resets to SIG_DFL across exec in child processes.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGTERM)
	syscall.CloseOnExec(4)
	control := os.NewFile(4, "control")
	cmd, err := shell(command, id)
	if err != nil {
		return 125
	}
	if err = cmd.Start(); err != nil {
		fmt.Fprintln(control, err)
		return 125
	}
	fmt.Fprintln(control, "started")
	done := make(chan struct{})
	go func() {
		io.Copy(io.Discard, os.Stdin)
		syscall.Kill(0, syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(stopGrace):
			syscall.Kill(0, syscall.SIGKILL)
		}
	}()
	cmd.Wait()
	close(done)
	code := cmd.ProcessState.ExitCode()
	if code < 0 {
		code = 128 + int(cmd.ProcessState.Sys().(syscall.WaitStatus).Signal())
	}
	fmt.Fprintln(control, code)
	syscall.Kill(0, syscall.SIGKILL)
	return code
}

func wait(done <-chan int, signals <-chan os.Signal, cancel io.Closer, r *history.Record, ready *os.File) (code int, earlyExit bool) {
	var poll <-chan time.Time
	if ready != nil {
		// Catch immediate Bash failures without waiting for service readiness.
		select {
		case code := <-done:
			return code, true
		case <-time.After(50 * time.Millisecond):
			fmt.Fprintf(ready, "running [%s]\n", r.ID)
			ready.Close()
		}
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		poll = ticker.C
	}
	for {
		select {
		case code := <-done:
			return code, false
		case sig := <-signals:
			cancel.Close()
			<-done
			return 128 + int(sig.(syscall.Signal)), false
		case <-poll:
			if r.StopRequested() {
				cancel.Close()
				if code := <-done; code >= 0 {
					return code, false
				}
				return 128 + int(syscall.SIGKILL), false
			}
		}
	}
}

type result struct {
	code      int
	earlyExit bool
	warning   string
}

func execute(command string, c *capture, signals <-chan os.Signal, ready *os.File) (result, error) {
	owner := ""
	if c.record != nil {
		owner = c.record.ID
	}
	group, err := self("guard", command, owner)
	if err != nil {
		return result{}, err
	}
	group.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cancel, err := group.StdinPipe()
	if err != nil {
		return result{}, err
	}
	defer cancel.Close()
	notices, nw, err := os.Pipe()
	if err != nil {
		return result{}, err
	}
	defer notices.Close()
	defer nw.Close()
	control, cw, err := os.Pipe()
	if err != nil {
		return result{}, err
	}
	defer control.Close()
	defer cw.Close()
	group.ExtraFiles = []*os.File{nw, cw}
	group.Stdout = sink{c, 1}
	group.Stderr = sink{c, 2}
	if err = group.Start(); err != nil {
		return result{}, err
	}
	nw.Close()
	cw.Close()
	warnings := make(chan string, 1)
	go func() {
		warnings <- readWarnings(notices)
	}()
	reader := bufio.NewReader(control)
	msg, _ := reader.ReadString('\n')
	if msg != "started\n" {
		group.Wait()
		if msg == "" {
			msg = "guard unavailable"
		}
		return result{}, errors.New(strings.TrimSpace(msg))
	}
	done := make(chan int, 1)
	go func() {
		var code int
		if _, err := fmt.Fscan(reader, &code); err != nil {
			code = -1
		}
		group.Wait()
		done <- code
	}()
	code, earlyExit := wait(done, signals, cancel, c.record, ready)
	return result{code: code, earlyExit: earlyExit, warning: <-warnings}, nil
}

func readWarnings(notices io.Reader) string {
	var warning string
	scanner := bufio.NewScanner(notices)
	for scanner.Scan() {
		line := scanner.Text()
		switch line {
		case "reference failed":
			warning = "reference_failed"
		case "source incomplete":
			if warning == "" {
				warning = "source_incomplete"
			}
		}
	}
	return warning
}
