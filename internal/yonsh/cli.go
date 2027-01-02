package yonsh

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/tyPhoon-collab/yonsh/internal/display"
	"github.com/tyPhoon-collab/yonsh/internal/history"
)

// Version is set at build time via -ldflags.
var Version = "dev"

const prefixHelp = `Use a single prefix for the entire Bash script.
Output is saved to history and can be re-read via @ <id>.
Prefer ! when you only need pass/fail (tests, builds, lint, git commit/push).
  ! make test     Hide output on success (returns ID); show on failure
  ? pwd           Show command output (one purpose per call)
  & npm run dev   Run in background
  @               List history
  @ <id>          Read or filter saved output (e.g. @ <id> | grep fail)
Run '? yonsh guide' for the full guide.`

const helpText = `yonsh - non-interactive shell for AI coding agents

Usage:
  yonsh -c '<prefix> <script>'          Run a Bash script with a leading prefix (!, ?, &, @)
  yonsh mcp                             Start the stdio MCP server
  yonsh history                         Print raw history (unformatted, no budget)
  yonsh read <id> [--stdout|--stderr]   Print raw saved output (unformatted, no budget)
  yonsh guide                           Print the agent usage guide
  yonsh version | --version             Print version
  yonsh help | --help | -h              Print this help`

const guideText = `yonsh - non-interactive shell for AI coding agents

Command output is saved to history and can be re-read anytime via @ ID.
Separate command execution from output inspection so you only read what you need.

Prefixes (place one prefix at the start of the entire script; inner ! and & belong to Bash):
  ! <cmd>     Prefer this when you only need pass/fail (tests, builds, lint, git commit/push).
              Hides output on success and returns an ID if there was output; shows output on failure.
  ? <cmd>     Show output. Large output is omitted with an ID.
              Keep each ? call to one purpose; separate status checks from reads (! make test, then ? git diff).
  & <cmd>     Run in background and return an ID. Check readiness via @ ID; stop with ! stop ID.
              If stop returns "stop requested", confirm exit with @ ID.
  @           List history.
  @ <id>      Read saved output (--stdout / --stderr, or pipe to filter).

Replaying saved output:
  Run large fetches (CI logs, test runs) without head/tail/grep, then filter via @ ID instead of re-running:
    @ ID | grep -i fail | head
    @ ID --stderr | tail -30
  Judge pass/fail from the original run, not the filter command.
  If a log is marked incomplete, output may be missing; do not assume "no match".

History:
  Commands and output are stored in plaintext and shared across projects for the same OS user.
  Keep secrets out of commands/output, and only inspect or stop runs from your own task.`

var direct = regexp.MustCompile(`^@[ \t]+([a-zA-Z0-9_-]+)(?:[ \t]+(--stdout|--stderr))?[ \t]*$`)
var stopCommand = regexp.MustCompile(`^stop[ \t]+([a-zA-Z0-9_-]+)[ \t]*$`)

func Main() int {
	args := os.Args[1:]
	switch os.Args[0] {
	case "yonsh:guard":
		if len(args) == 2 {
			return guard(args[0], args[1])
		}
	case "yonsh:monitor":
		if len(args) == 1 {
			return run('&', args[0], os.NewFile(3, "ready"))
		}
	}
	if len(args) > 0 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		if len(args) != 1 {
			return fail("Not executed: invalid arguments. Usage: yonsh --help")
		}
		fmt.Println(helpText)
		return 0
	}
	if len(args) > 0 && args[0] == "guide" {
		if len(args) != 1 {
			return fail("Not executed: invalid arguments. Usage: yonsh guide")
		}
		fmt.Println(guideText)
		return 0
	}
	if len(args) > 0 && (args[0] == "version" || args[0] == "--version") {
		if len(args) != 1 {
			return fail("Not executed: invalid arguments. Usage: yonsh version")
		}
		fmt.Println("yonsh " + Version)
		return 0
	}
	if len(args) > 0 && (args[0] == "history" || args[0] == "read") {
		return raw(args[0], args[1:])
	}
	if len(args) > 0 && args[0] == "mcp" {
		return serveMCP(args[1:])
	}
	if len(args) != 2 || args[0] != "-c" {
		return fail("Not executed: invalid arguments. Usage: yonsh -c '<input>'")
	}
	input := strings.TrimLeft(args[1], " \t\n")
	switch {
	case input == "":
		return fail("Not executed: empty input.\n" + prefixHelp)
	case !strings.ContainsRune("?!&@", rune(input[0])):
		return fail("Not executed: missing prefix.\n" + prefixHelp)
	case len(input) > 1 && !strings.ContainsRune(" \t\n", rune(input[1])):
		return fail("Not executed: missing space after prefix.\nExample: ? git status")
	}
	mode := input[0]
	command := strings.TrimLeft(input[1:], " \t\n")
	if mode == '@' {
		if command == "" {
			return lookup(nil)
		}
		if match := direct.FindStringSubmatch(input); match != nil {
			return lookup(match[1:])
		}
		command = input
	} else if command == "" {
		return fail("Not executed: missing command after prefix.\nExample: ? git status")
	}
	if mode == '&' {
		return launch(command)
	}
	if mode == '!' {
		if match := stopCommand.FindStringSubmatch(command); match != nil {
			return stop(match[1])
		}
	}
	return run(mode, command, nil)
}

func fail(message string) int {
	message = "yonsh: " + message
	fmt.Fprintln(os.Stderr, message[:min(len(message), display.Budget-1)])
	return 2
}

const stopWait = 3 * time.Second

func stop(id string) int {
	h, err := history.Open()
	if err != nil {
		return fail(err.Error())
	}
	defer h.Close()
	if err = h.Stop(id); err != nil {
		return fail(err.Error())
	}
	deadline := time.Now().Add(stopWait)
	for {
		if o, err := h.Outcome(id); err == nil && o.State != "running" {
			fmt.Println(formatOutcome(o))
			return 0
		}
		if time.Now().After(deadline) {
			fmt.Println("stop requested")
			return 0
		}
		time.Sleep(50 * time.Millisecond)
	}
}
