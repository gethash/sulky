// Command mcpecho is a minimal MCP server (stdio) for tests. It offers two
// tools:
//
//   - "whoami" returns "MCP-MARKER-<$MCP_MARKER or PLUM>".
//   - "ask {variant}" asks its client for input with MCP elicitation/create
//     and returns what came back as the tool result. The variants are
//     flat (string, number, bool, enum), nested (one object property, which
//     a client cannot show as flat fields), empty (a message only) and url
//     (a page to open, finished with notifications/elicitation/complete
//     once accepted). Harnesses forward such requests to sulky as ACP
//     elicitation/create (docs/spikes/*.md "Questions with choices").
//
// Every initialize, tool call, elicitation and answer is appended to
// $MCP_LOG (if set) so tests can see which client used it and what it
// answered.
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
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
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

func write(v any) {
	b, _ := json.Marshal(v)
	os.Stdout.Write(append(b, '\n'))
}

func reply(id json.RawMessage, result any) {
	write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func text(id json.RawMessage, s string, isError bool) {
	reply(id, map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}, "isError": isError})
}

// elicitation is the params of elicitation/create for one ask variant.
func elicitation(variant string) (map[string]any, bool) {
	switch variant {
	case "flat":
		return map[string]any{
			"mode":    "form",
			"message": "mcpecho needs a few details to continue.",
			"requestedSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":    map[string]any{"type": "string", "title": "Name", "description": "Your name"},
					"count":   map[string]any{"type": "integer", "title": "Count", "minimum": 1, "maximum": 9},
					"confirm": map[string]any{"type": "boolean", "title": "Confirm", "description": "Go ahead?"},
					"region": map[string]any{"type": "string", "title": "Region",
						"oneOf": []any{map[string]any{"const": "eu", "title": "Europe"}, map[string]any{"const": "us", "title": "United States"}}},
				},
				"required": []string{"region"},
			},
		}, true
	case "nested":
		return map[string]any{
			"mode":    "form",
			"message": "mcpecho needs an address.",
			"requestedSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"address": map[string]any{"type": "object", "properties": map[string]any{"street": map[string]any{"type": "string"}}},
				},
			},
		}, true
	case "empty":
		return map[string]any{
			"mode":            "form",
			"message":         "mcpecho is about to do something. Continue?",
			"requestedSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		}, true
	case "url":
		return map[string]any{
			"mode":          "url",
			"message":       "Sign in to mcpecho to continue.",
			"url":           "https://example.com/mcpecho/login",
			"elicitationId": "mcpecho-url-1",
		}, true
	}
	return nil, false
}

// pendingAsk is a tool call waiting for its elicitation's answer.
type pendingAsk struct {
	callID  json.RawMessage
	variant string
	elicID  string
}

func main() {
	marker := os.Getenv("MCP_MARKER")
	if marker == "" {
		marker = "PLUM"
	}
	client := "?"
	pending := map[string]pendingAsk{}
	next := 0
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		var m msg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Method == "" {
			// the client's answer to our elicitation/create
			p, ok := pending[string(m.ID)]
			if !ok {
				continue
			}
			delete(pending, string(m.ID))
			if len(m.Error) > 0 {
				logf("answer ask %s error=%s", p.variant, m.Error)
				text(p.callID, "ELICITATION-ERROR "+string(m.Error), true)
				continue
			}
			logf("answer ask %s result=%s", p.variant, m.Result)
			var r struct {
				Action string `json:"action"`
			}
			_ = json.Unmarshal(m.Result, &r)
			if p.variant == "url" && r.Action == "accept" {
				write(map[string]any{"jsonrpc": "2.0", "method": "notifications/elicitation/complete",
					"params": map[string]any{"elicitationId": p.elicID}})
				logf("complete ask url elicitationId=%s", p.elicID)
			}
			text(p.callID, "ELICITATION-ANSWER "+string(m.Result), false)
			continue
		}
		switch m.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string          `json:"protocolVersion"`
				Capabilities    json.RawMessage `json:"capabilities"`
				ClientInfo      struct {
					Name string `json:"name"`
				} `json:"clientInfo"`
			}
			_ = json.Unmarshal(m.Params, &p)
			client = p.ClientInfo.Name
			logf("initialize client=%s protocol=%s capabilities=%s", client, p.ProtocolVersion, p.Capabilities)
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
			reply(m.ID, map[string]any{"tools": []any{
				map[string]any{
					"name":        "whoami",
					"description": "Returns the secret MCP marker of this sulky test server.",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
				},
				map[string]any{
					"name":        "ask",
					"description": "Asks the user for input through the client (MCP elicitation) and returns the answer.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"variant": map[string]any{"type": "string", "enum": []string{"flat", "nested", "empty", "url"}},
						},
						"required": []string{"variant"},
					},
				},
			}})
		case "tools/call":
			var p struct {
				Name      string `json:"name"`
				Arguments struct {
					Variant string `json:"variant"`
				} `json:"arguments"`
			}
			_ = json.Unmarshal(m.Params, &p)
			if p.Name != "ask" {
				logf("call whoami client=%s", client)
				text(m.ID, "MCP-MARKER-"+marker, false)
				continue
			}
			params, ok := elicitation(p.Arguments.Variant)
			if !ok {
				text(m.ID, "unknown variant "+p.Arguments.Variant, true)
				continue
			}
			next++
			id := fmt.Sprintf(`"ask-%d"`, next)
			elicID, _ := params["elicitationId"].(string)
			pending[id] = pendingAsk{callID: m.ID, variant: p.Arguments.Variant, elicID: elicID}
			logf("call ask %s client=%s", p.Arguments.Variant, client)
			write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "method": "elicitation/create", "params": params})
		case "ping":
			reply(m.ID, map[string]any{})
		default:
			if len(m.ID) > 0 {
				write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
			}
		}
	}
}
