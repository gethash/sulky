// Command mcpecho is a minimal MCP server (stdio) for tests. It offers one
// tool, "whoami", returning "MCP-MARKER-<$MCP_MARKER or PLUM>". Every
// initialize and tool call is appended to $MCP_LOG (if set) so tests can see
// which client used it.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type msg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func logf(format string, a ...any) {
	if p := os.Getenv("MCP_LOG"); p != "" {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(f, "%s "+format+"\n", append([]any{time.Now().Format(time.RFC3339)}, a...)...)
			f.Close()
		}
	}
}

func reply(id json.RawMessage, result any) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	os.Stdout.Write(append(b, '\n'))
}

func main() {
	marker := os.Getenv("MCP_MARKER")
	if marker == "" {
		marker = "PLUM"
	}
	client := "?"
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		var m msg
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Method == "" {
			continue
		}
		switch m.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
				ClientInfo      struct {
					Name string `json:"name"`
				} `json:"clientInfo"`
			}
			_ = json.Unmarshal(m.Params, &p)
			client = p.ClientInfo.Name
			logf("initialize client=%s", client)
			v := p.ProtocolVersion
			if v == "" {
				v = "2025-06-18"
			}
			reply(m.ID, map[string]any{
				"protocolVersion": v,
				"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
				"serverInfo":      map[string]any{"name": "mcpecho", "version": "1.0.0"},
			})
		case "tools/list":
			reply(m.ID, map[string]any{"tools": []any{map[string]any{
				"name":        "whoami",
				"description": "Returns the secret MCP marker of this sulky test server.",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
			}}})
		case "tools/call":
			logf("call whoami client=%s", client)
			reply(m.ID, map[string]any{"content": []any{map[string]any{"type": "text", "text": "MCP-MARKER-" + marker}}, "isError": false})
		case "ping":
			reply(m.ID, map[string]any{})
		default:
			if len(m.ID) > 0 {
				b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
				os.Stdout.Write(append(b, '\n'))
			}
		}
	}
}
