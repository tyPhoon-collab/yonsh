package yonsh

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"yonsh/internal/display"
	"yonsh/internal/history"
)

const usage = `Not executed: missing prefix or invalid arguments. Use ? for output, ! for status, & to start, @ for history.
Example: yonsh -c '? git status'`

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
	if len(args) > 0 && (args[0] == "history" || args[0] == "read") {
		return raw(args[0], args[1:])
	}
	if len(args) != 2 || args[0] != "-c" {
		return fail(usage)
	}
	input := strings.TrimLeft(args[1], " \t\n")
	if len(input) == 0 || !strings.ContainsRune("?!&@", rune(input[0])) || len(input) > 1 && !strings.ContainsRune(" \t\n", rune(input[1])) {
		return fail(usage)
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
		return fail(usage)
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
	fmt.Fprintln(os.Stderr, message[:min(len(message), display.Budget-1)])
	return 2
}

func stop(id string) int {
	h, err := history.Open()
	if err != nil {
		return fail(err.Error())
	}
	defer h.Close()
	if err = h.Stop(id); err != nil {
		return fail(err.Error())
	}
	fmt.Println("stop requested")
	return 0
}
