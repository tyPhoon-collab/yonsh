package yonsh

import (
	"os"
	"os/exec"
	"strings"
)

const shellName = "bash"

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Only expand the first token. Leave all shell syntax, including later @s, alone.
func expandReference(command, path string) string {
	if !strings.HasPrefix(command, "@") || len(command) > 1 && !strings.ContainsRune(" \t\n", rune(command[1])) {
		return command
	}
	rest := strings.TrimLeft(command[1:], " \t\n")
	action := "read"
	if rest == "" || strings.ContainsRune("|;&<>", rune(rest[0])) {
		action = "history"
	}
	return quote(path) + " " + action + command[1:]
}

func shell(command, id string) (*exec.Cmd, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(shellName, "-c", "--", expandReference(command, path))
	cmd.Env = append(os.Environ(), "YONSH_RUN_ID="+id)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.ExtraFiles = []*os.File{os.NewFile(3, "notice")}
	return cmd, nil
}
