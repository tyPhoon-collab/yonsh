package yonsh

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpInput struct {
	Mode    string `json:"mode"`
	Command string `json:"command,omitempty"`
	Cwd     string `json:"cwd,omitempty"`
}

var yonshToolSchema = &jsonschema.Schema{
	Type:     "object",
	Required: []string{"mode"},
	Properties: map[string]*jsonschema.Schema{
		"mode": {
			Type:        "string",
			Enum:        []any{"!", "?", "&", "@"},
			Description: "'!': status only (output on failure; also 'stop <id>'), '?': show output, '&': background job, '@': history or replay/filter by ID.",
		},
		"command": {
			Type:        "string",
			Description: "Plain Bash script without the leading mode prefix (e.g. 'go test ./...', 'stop <id>' with '!', or '<id> [--stdout|--stderr]' / '<id> | grep fail' / '| head' with '@'; omit with '@' to list history).",
		},
		"cwd": {
			Type:        "string",
			Description: "Working directory (defaults to the MCP server's startup directory).",
		},
	},
}

func serveMCP(args []string) int {
	if len(args) != 0 {
		return fail("Not executed: invalid arguments. Usage: yonsh mcp")
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(err.Error())
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := newMCPServer(exe).Run(ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		return fail(err.Error())
	}
	return 0
}

func newMCPServer(exe string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "yonsh",
		Version: Version,
	}, &mcp.ServerOptions{
		Instructions: guideText,
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "yonsh",
		Description: "Run commands through yonsh, separating execution from output inspection. Prefer '!' for tests, builds, and lint; run commands without truncating with head/tail and filter saved output via '@'.",
		InputSchema: yonshToolSchema,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpInput) (*mcp.CallToolResult, any, error) {
		input := in.Mode
		if strings.TrimSpace(in.Command) != "" {
			input += " " + in.Command
		}
		cmd := exec.CommandContext(ctx, exe, "-c", input)
		if in.Cwd != "" {
			cmd.Dir = in.Cwd
		}
		cmd.Cancel = func() error {
			return cmd.Process.Signal(syscall.SIGTERM)
		}
		cmd.WaitDelay = 2 * time.Second
		out, err := cmd.CombinedOutput()
		text := strings.TrimRight(string(out), "\n")
		isError := false
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				isError = strings.HasPrefix(text, "yonsh: ")
			} else {
				isError = true
				if text == "" {
					text = "yonsh: Not executed: " + err.Error()
				}
			}
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: text}},
			IsError: isError,
		}, nil, nil
	})
	return server
}
