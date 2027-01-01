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
Prefer ! to save context when you only need the exit status.
  ! make test     Show output on failure; save it either way
  ? pwd; ls       Show command output
  & npm run dev   Run in background
  @               List history
  @ <id>          Read saved output`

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
