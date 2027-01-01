package yonsh

import (
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/tyPhoon-collab/yonsh/internal/display"
	"github.com/tyPhoon-collab/yonsh/internal/history"
)

type capture struct {
	sync.Mutex
	display.Buffer
	record *history.Record
}

type sink struct {
	c      *capture
	stream int
}

func (s sink) Write(p []byte) (int, error) {
	s.c.Lock()
	defer s.c.Unlock()
	if s.c.record != nil {
		s.c.record.Append(s.stream, p)
	}
	return s.c.Buffer.Write(p)
}

func run(mode byte, command string, ready *os.File) int {
	background := ready != nil
	abort := func(err error) int {
		if background {
			fmt.Fprint(ready, "Not started: ", err)
			ready.Close()
			return 125
		}
		return fail("Not executed: " + err.Error())
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	var c capture
	h, err := history.Open()
	if err == nil {
		defer h.Close()
		var cwd string
		cwd, err = os.Getwd()
		if err == nil {
			if mode == '@' {
				mode = '?'
			}
			c.record, err = h.Begin(history.Input{Mode: string(mode), Command: command, Cwd: cwd, Shell: shellName})
		}
	}
	if err != nil && background {
		return abort(err)
	}
	r := c.record
	res, err := execute(command, &c, signals, ready)
	if err != nil {
		if r != nil {
			r.Finish("not_started", nil, "")
		}
		return abort(err)
	}
	code := res.code
	outcome := history.Outcome{State: "finished", ExitCode: &code, SourceIssue: res.warning}
	if code < 0 {
		outcome.State, outcome.ExitCode = "unknown", nil
		code = 125
	}
	id := ""
	if r == nil {
		outcome.OutputIssue = "history_unavailable"
	} else if r.Finish(outcome.State, outcome.ExitCode, outcome.SourceIssue) != nil {
		outcome.OutputIssue = "storage_error"
	} else {
		id = r.ID
		outcome.OutputIssue = r.OutputIssue
	}
	status := formatOutcome(outcome)
	if !background {
		c.Show(os.Stdout, status, id, mode == '!' && code == 0, false)
	} else if res.earlyExit {
		if id != "" {
			status += " [" + id + "]"
		}
		c.Show(ready, status, id, code == 0, false)
		ready.Close()
	}
	return code
}
