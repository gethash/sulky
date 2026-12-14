// Package acp implements the small subset of the Agent Client Protocol
// (JSON-RPC 2.0 over newline-delimited JSON) that sulky needs as a client.
//
// The connection is transport-agnostic: outgoing frames go to a Transport,
// incoming frames are pushed in via Conn.Feed. This lets the daemon talk to a
// harness through a shim and replay logged frames after a restart.
package acp

import (
	"encoding/json"
	"fmt"
)

// JSON-RPC error codes used by ACP.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
	CodeAuthRequired   = -32000
)

// Message is a raw JSON-RPC 2.0 message of any kind.
type Message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Kind classifies a message.
type Kind int

const (
	KindInvalid Kind = iota
	KindRequest
	KindNotification
	KindResponse
)

func (k Kind) String() string {
	switch k {
	case KindRequest:
		return "request"
	case KindNotification:
		return "notification"
	case KindResponse:
		return "response"
	}
	return "invalid"
}

// Kind reports whether m is a request, notification or response.
func (m *Message) Kind() Kind {
	hasID := len(m.ID) > 0 && string(m.ID) != "null"
	switch {
	case m.Method != "" && hasID:
		return KindRequest
	case m.Method != "":
		return KindNotification
	case hasID && (m.Result != nil || m.Error != nil):
		return KindResponse
	}
	return KindInvalid
}

// IDKey returns a canonical string form of the message ID, usable as a map key
// for both numeric and string IDs.
func (m *Message) IDKey() string { return IDKey(m.ID) }

// IDKey canonicalises a raw JSON-RPC id.
func IDKey(id json.RawMessage) string {
	var s string
	if err := json.Unmarshal(id, &s); err == nil {
		return "s:" + s
	}
	return "n:" + string(id)
}

// Parse decodes a single frame.
func Parse(frame []byte) (*Message, error) {
	var m Message
	if err := json.Unmarshal(frame, &m); err != nil {
		return nil, fmt.Errorf("acp: parse frame: %w", err)
	}
	return &m, nil
}

// Error is a JSON-RPC error object.
type Error struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string {
	if len(e.Data) > 0 {
		return fmt.Sprintf("acp error %d: %s (%s)", e.Code, e.Message, e.Data)
	}
	return fmt.Sprintf("acp error %d: %s", e.Code, e.Message)
}

// ErrorKind extracts data.errorKind as emitted by claude-agent-acp
// (e.g. "rate_limited", "quota_exhausted", "auth_required").
func (e *Error) ErrorKind() string {
	if e == nil || len(e.Data) == 0 {
		return ""
	}
	var d struct {
		ErrorKind string `json:"errorKind"`
	}
	_ = json.Unmarshal(e.Data, &d)
	return d.ErrorKind
}

// Reason extracts data.reason, with which Codex's adapter says why it
// refused (e.g. "thread_active_writer": another client holds the session).
func (e *Error) Reason() string {
	if e == nil || len(e.Data) == 0 {
		return ""
	}
	var d struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(e.Data, &d)
	return d.Reason
}

// ResetsAt returns when a rate limit ends (unix seconds), from Claude's
// data.rateLimit.resetsAt; 0 when the error gives no time.
func (e *Error) ResetsAt() int64 {
	if e == nil || len(e.Data) == 0 {
		return 0
	}
	var d struct {
		RateLimit struct {
			ResetsAt int64 `json:"resetsAt"`
		} `json:"rateLimit"`
	}
	_ = json.Unmarshal(e.Data, &d)
	return d.RateLimit.ResetsAt
}

// NewRequest builds a request frame.
func NewRequest(id, method string, params any) ([]byte, error) {
	p, err := marshalParams(params)
	if err != nil {
		return nil, err
	}
	idb, _ := json.Marshal(id)
	return json.Marshal(Message{JSONRPC: "2.0", ID: idb, Method: method, Params: p})
}

// NewNotification builds a notification frame.
func NewNotification(method string, params any) ([]byte, error) {
	p, err := marshalParams(params)
	if err != nil {
		return nil, err
	}
	return json.Marshal(Message{JSONRPC: "2.0", Method: method, Params: p})
}

// NewResponse builds a success response frame.
func NewResponse(id json.RawMessage, result any) ([]byte, error) {
	r, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return json.Marshal(Message{JSONRPC: "2.0", ID: id, Result: r})
}

// NewErrorResponse builds an error response frame.
func NewErrorResponse(id json.RawMessage, code int, msg string) ([]byte, error) {
	return json.Marshal(Message{JSONRPC: "2.0", ID: id, Error: &Error{Code: code, Message: msg}})
}

func marshalParams(params any) (json.RawMessage, error) {
	if params == nil {
		return nil, nil
	}
	if raw, ok := params.(json.RawMessage); ok {
		return raw, nil
	}
	return json.Marshal(params)
}
