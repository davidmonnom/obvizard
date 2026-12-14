package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"obvizard/internal/agent"
	"obvizard/internal/github"
)

// flag, as the first argument, starts Obvizard as the tool server.
const flag = "--obvizard-tools"

// ServerName is how assistants name the server: Claude Code calls its tools
// mcp__obvizard__<name>.
const ServerName = "obvizard"

// callTimeout bounds one call.
const callTimeout = 2 * time.Minute

// protocolVersion is the MCP version the server speaks when the client asks
// for one it doesn't know.
const protocolVersion = "2025-06-18"

// Registry returns every tool a check of these pull requests may offer: the
// generic ones and those of the addons that recognise the pull requests.
type Registry func(pulls []github.PullRequest) []Tool

// Launcher starts the tool server of a check.
type Launcher struct {
	// Executable is Obvizard's own program.
	Executable string
	// Git is the Git executable the tools run, or "" without Git.
	Git      string
	Registry Registry
}

// Offer writes the manifest of a check whose code is in dir, and returns the
// tools for its assistant, or nil when there are none.
func (l Launcher) Offer(dir string, sources []Source) (*agent.Tools, error) {
	m := Manifest{Git: l.Git, Sources: sources}
	all := l.Registry(m.Pulls())
	m.Tools = Names(all)
	if err := WriteManifest(dir, m); err != nil {
		return nil, err
	}
	return l.tools(dir, all), nil
}

// Reopen returns the tools of a check prepared earlier, for a conversation
// about it, or nil when it offered none.
func (l Launcher) Reopen(dir string) *agent.Tools {
	m, err := ReadManifest(dir)
	if err != nil || len(m.Tools) == 0 {
		return nil
	}
	return l.tools(dir, Select(l.Registry(m.Pulls()), m.Tools))
}

func (l Launcher) tools(dir string, offered []Tool) *agent.Tools {
	if l.Executable == "" || len(offered) == 0 {
		return nil
	}
	return &agent.Tools{
		Name:    ServerName,
		Server:  []string{l.Executable, flag, "serve", dir},
		Call:    []string{l.Executable, flag, "call", dir},
		Names:   Names(offered),
		Catalog: Catalog(offered),
	}
}

// RunIfRequested turns the process into the tool server when it was started
// as one, and never returns then. main calls it before anything else.
func RunIfRequested(registry Registry) {
	if len(os.Args) < 4 || os.Args[1] != flag {
		return
	}
	os.Exit(run(os.Args[2:], registry, os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, registry Registry, stdin io.Reader, stdout, stderr io.Writer) int {
	command, dir := args[0], args[1]
	w, err := Open(dir)
	if err != nil {
		fmt.Fprintln(stderr, "obvizard tools:", err)
		return 2
	}
	offered := Select(registry(w.Pulls()), w.Tools)
	switch command {
	case "serve":
		if err := serve(w, offered, stdin, stdout); err != nil {
			fmt.Fprintln(stderr, "obvizard tools:", err)
			return 1
		}
		return 0
	case "call":
		if len(args) < 3 {
			fmt.Fprintln(stderr, "obvizard tools: name a tool")
			return 2
		}
		input := "{}"
		if len(args) > 3 {
			input = args[3]
		}
		text, err := call(context.Background(), w, offered, args[2], json.RawMessage(input))
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprint(stdout, text)
		return 0
	}
	fmt.Fprintln(stderr, "obvizard tools: unknown command", command)
	return 2
}

// call runs one tool with arguments as a JSON object.
func call(ctx context.Context, w *Workspace, offered []Tool, name string, input json.RawMessage) (string, error) {
	for _, t := range offered {
		if t.Name != name {
			continue
		}
		args := Arguments{}
		if len(bytes.TrimSpace(input)) > 0 {
			decoder := json.NewDecoder(bytes.NewReader(input))
			if err := decoder.Decode(&args); err != nil {
				return "", fmt.Errorf("The arguments of %s must be a JSON object: %v", name, err)
			}
		}
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		text, err := t.Run(ctx, w, args)
		if err != nil {
			return "", err
		}
		return limit(text), nil
	}
	return "", fmt.Errorf("Unknown tool %q. Tools: %s.", name, strings.Join(Names(offered), ", "))
}

// request is a JSON-RPC message from the client. A notification has no ID.
type request struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// serve answers MCP requests, one JSON-RPC message per line, until stdin ends.
func serve(w *Workspace, offered []Tool, stdin io.Reader, stdout io.Writer) error {
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 64<<10), 8<<20)
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			if err := encoder.Encode(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}}); err != nil {
				return err
			}
			continue
		}
		if len(req.ID) == 0 {
			// Notifications, such as notifications/initialized, need no answer.
			continue
		}
		result, failure := answer(w, offered, req)
		if err := encoder.Encode(response{JSONRPC: "2.0", ID: req.ID, Result: result, Error: failure}); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func answer(w *Workspace, offered []Tool, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &params)
		version := params.ProtocolVersion
		if version == "" {
			version = protocolVersion
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": ServerName, "version": "1"},
			"instructions": "Read-only tools about the pull requests of this check, run by Obvizard. " +
				"Prefer them to reading whole diffs or rebuilding old code from them.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		list := make([]map[string]any, len(offered))
		for i, t := range offered {
			list[i] = map[string]any{
				"name": t.Name, "description": t.Description, "inputSchema": t.schema(),
				"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
			}
		}
		return map[string]any{"tools": list}, nil
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, &rpcError{-32602, "invalid params"}
		}
		text, err := call(context.Background(), w, offered, params.Name, params.Arguments)
		if err != nil {
			return toolResult(err.Error(), true), nil
		}
		return toolResult(text, false), nil
	}
	return nil, &rpcError{-32601, "method not found: " + req.Method}
}

func toolResult(text string, failed bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": failed}
}
