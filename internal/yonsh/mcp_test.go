package yonsh

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func mcpText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("unexpected content count: %d", len(res.Content))
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("unexpected content type: %T", res.Content[0])
	}
	return tc.Text
}

func TestMCPServer(t *testing.T) {
	isolate(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{
		Command: exec.Command(binary, "mcp"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	if init := session.InitializeResult(); init == nil || !strings.Contains(init.Instructions, "Prefixes") || strings.Contains(init.Instructions, "yonsh -c") {
		t.Fatalf("unexpected MCP instructions: %+v", init)
	}

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "yonsh" {
		t.Fatalf("unexpected tools: %+v", tools.Tools)
	}

	callTool := func(args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "yonsh",
			Arguments: args,
		})
		if err != nil {
			t.Fatalf("CallTool(%v): %v", args, err)
		}
		return res
	}

	// ! hides output on success and returns ID for replay.
	res := callTool(map[string]any{"mode": "!", "command": "printf 'line1\\nmatch\\n'"})
	if res.IsError {
		t.Fatalf("unexpected isError: %s", mcpText(t, res))
	}
	text := mcpText(t, res)
	if !strings.Contains(text, "bytes omitted (@ ") {
		t.Fatalf("expected omitted summary: %q", text)
	}
	id := idOf(t, text)

	// @ replays and filters saved output.
	res = callTool(map[string]any{"mode": "@", "command": id + " | grep match"})
	if res.IsError || mcpText(t, res) != "exit 0\nmatch" {
		t.Fatalf("replay mismatch: isError=%v text=%q", res.IsError, mcpText(t, res))
	}

	// @ without command lists history, and leading pipe filters history.
	res = callTool(map[string]any{"mode": "@"})
	if res.IsError || !strings.Contains(mcpText(t, res), id) {
		t.Fatalf("history missing id: isError=%v text=%q", res.IsError, mcpText(t, res))
	}
	res = callTool(map[string]any{"mode": "@", "command": "| head -n 1"})
	if res.IsError || !strings.HasPrefix(mcpText(t, res), "exit 0\n") || strings.Count(mcpText(t, res), "\n") != 1 {
		t.Fatalf("filtered history mismatch: isError=%v text=%q", res.IsError, mcpText(t, res))
	}

	// ? with cwd runs in the specified directory.
	sub := t.TempDir()
	realSub, err := filepath.EvalSymlinks(sub)
	if err != nil {
		t.Fatal(err)
	}
	res = callTool(map[string]any{"mode": "?", "command": "pwd -P", "cwd": sub})
	if res.IsError || mcpText(t, res) != "exit 0\n"+realSub {
		t.Fatalf("cwd mismatch: isError=%v text=%q", res.IsError, mcpText(t, res))
	}

	// Non-zero command exit is a normal tool result, not a yonsh error.
	res = callTool(map[string]any{"mode": "!", "command": "echo boom; exit 1"})
	if res.IsError || mcpText(t, res) != "exit 1\nboom" {
		t.Fatalf("failed command mismatch: isError=%v text=%q", res.IsError, mcpText(t, res))
	}

	// & starts a background job and ! stop terminates it.
	res = callTool(map[string]any{"mode": "&", "command": "echo bg; sleep 30"})
	if res.IsError || !strings.HasPrefix(mcpText(t, res), "running [") {
		t.Fatalf("background start mismatch: isError=%v text=%q", res.IsError, mcpText(t, res))
	}
	bgID := idOf(t, mcpText(t, res))
	res = callTool(map[string]any{"mode": "!", "command": "stop " + bgID})
	if res.IsError || mcpText(t, res) != "exit 143 [stop requested]" {
		t.Fatalf("stop mismatch: isError=%v text=%q", res.IsError, mcpText(t, res))
	}
	res = callTool(map[string]any{"mode": "@", "command": bgID})
	if res.IsError || mcpText(t, res) != "exit 143 [stop requested]\nbg" {
		t.Fatalf("stopped replay mismatch: isError=%v text=%q", res.IsError, mcpText(t, res))
	}

	// yonsh-level refusal and invalid cwd set isError=true.
	res = callTool(map[string]any{"mode": "?"})
	if !res.IsError || !strings.HasPrefix(mcpText(t, res), "yonsh: Not executed: missing command") {
		t.Fatalf("expected missing command error: isError=%v text=%q", res.IsError, mcpText(t, res))
	}
	res = callTool(map[string]any{"mode": "?", "command": "pwd", "cwd": filepath.Join(sub, "no-such-dir")})
	if !res.IsError || !strings.HasPrefix(mcpText(t, res), "yonsh: Not executed:") {
		t.Fatalf("expected invalid cwd error: isError=%v text=%q", res.IsError, mcpText(t, res))
	}
}

func TestMCPInvalidArgs(t *testing.T) {
	out, err := exec.Command(binary, "mcp", "extra").CombinedOutput()
	if err == nil || !strings.HasPrefix(string(out), "yonsh: Not executed: invalid arguments.") {
		t.Fatalf("expected invalid arguments error: err=%v out=%q", err, out)
	}
}
