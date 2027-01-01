package yonsh

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"

	"github.com/tyPhoon-collab/yonsh/internal/display"
	"github.com/tyPhoon-collab/yonsh/internal/history"
)

func issues(o history.Outcome) string {
	var reasons []string
	if o.State == "unknown" {
		reasons = append(reasons, "monitor lost")
	}
	if o.SourceIssue != "" {
		reasons = append(reasons, strings.ReplaceAll(o.SourceIssue, "_", " "))
	}
	if o.OutputIssue == "output_limit" {
		reasons = append(reasons, "64 MiB limit")
	} else if o.OutputIssue != "" {
		reasons = append(reasons, strings.ReplaceAll(o.OutputIssue, "_", " "))
	}
	return strings.Join(reasons, "; ")
}

func formatOutcome(o history.Outcome) string {
	status := strings.ReplaceAll(o.State, "_", " ")
	if o.ExitCode != nil {
		status = fmt.Sprintf("exit %d", *o.ExitCode)
	}
	if o.StopRequested {
		status += " [stop requested]"
	}
	return status + display.Incomplete(issues(o))
}

func read(h *history.Store, exclude string, args []string, w io.Writer, header func(history.Outcome)) error {
	if len(args) == 0 {
		return h.List(exclude, func(e history.Entry) error {
			_, err := fmt.Fprintf(w, "%s %s %s %s %s\n", e.ID, e.Started, formatOutcome(e.Outcome), e.Mode, e.Command)
			return err
		})
	}
	stream := 0
	if len(args) > 2 {
		return errors.New("expected ID [--stdout|--stderr]")
	}
	if len(args) == 2 {
		switch args[1] {
		case "--stdout":
			stream = 1
		case "--stderr":
			stream = 2
		case "":
		default:
			return errors.New("unknown stream")
		}
	}
	return h.Replay(args[0], stream, w, header)
}

func lookup(args []string) int {
	h, err := history.Open()
	if err != nil {
		return fail(err.Error())
	}
	defer h.Close()
	var d display.Buffer
	var status string
	err = read(h, "", args, &d, func(o history.Outcome) { status = formatOutcome(o) })
	if err != nil {
		return fail("History unavailable: " + err.Error())
	}
	d.Show(os.Stdout, status, strings.TrimSpace(strings.Join(args, " ")), false, len(args) == 0)
	return 0
}

// FD 3 bypasses Bash's pipeline and stdout/stderr redirections.
func raw(action string, args []string) int {
	exclude, nested := os.LookupEnv("YONSH_RUN_ID")
	// A child can inherit the environment but close FD 3 before invoking yonsh.
	var stat syscall.Stat_t
	nested = nested && syscall.Fstat(3, &stat) == nil && stat.Mode&syscall.S_IFMT == syscall.S_IFIFO
	report := func(kind string, detail any) {
		if nested {
			if _, err := syscall.Write(3, []byte(kind+"\n")); err == nil {
				return
			}
		}
		fmt.Fprintln(os.Stderr, "yonsh:", kind+":", detail)
	}
	if action == "history" && len(args) != 0 || action == "read" && len(args) == 0 {
		report("reference failed", "expected yonsh history or yonsh read ID [--stdout|--stderr]")
		return 2
	}
	h, err := history.Open()
	if err == nil {
		defer h.Close()
		err = read(h, exclude, args, os.Stdout, func(o history.Outcome) {
			if reason := issues(o); reason != "" {
				report("source incomplete", reason)
			}
		})
	}
	if err != nil {
		report("reference failed", err)
		return 1
	}
	return 0
}
