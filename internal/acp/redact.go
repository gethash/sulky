package acp

import (
	"bytes"
	"encoding/json"
	"slices"
)

// Redacted replaces a secret's value in what is logged.
const Redacted = "[redacted]"

// redactedMethods are the requests that carry the MCP servers' definitions.
var redactedMethods = []string{MethodSessionNew, MethodSessionLoad, MethodSessionResume, MethodSessionFork}

// RedactSecrets returns frame as it may be logged: in the requests that
// pass MCP servers (session/new, load, resume and fork), the values of the
// servers' env and headers (tokens) become Redacted. ok is false when there
// is nothing to hide; the frame then goes into the log as it is. Names
// stay, and so does everything else.
//
// It runs on every frame sulky sends, prompts of megabytes included, so a
// frame that names none of those methods is let through undecoded. The
// frames come from Conn, encoded by encoding/json, which writes a method
// name as it is (it escapes only quotes, backslashes, control characters,
// < > & and U+2028/U+2029, none of which a method name holds).
func RedactSecrets(frame []byte) (logged []byte, ok bool) {
	named := false
	for _, method := range redactedMethods {
		if bytes.Contains(frame, []byte(`"`+method+`"`)) {
			named = true
			break
		}
	}
	if !named {
		return nil, false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(frame, &m) != nil {
		return nil, false
	}
	var method string
	if json.Unmarshal(m["method"], &method) != nil || !slices.Contains(redactedMethods, method) {
		return nil, false
	}
	var params map[string]json.RawMessage
	if json.Unmarshal(m["params"], &params) != nil {
		return nil, false
	}
	var servers []map[string]json.RawMessage
	if json.Unmarshal(params["mcpServers"], &servers) != nil {
		return nil, false
	}
	changed := false
	for _, srv := range servers {
		for _, key := range []string{"env", "headers"} {
			var vars []map[string]json.RawMessage
			if json.Unmarshal(srv[key], &vars) != nil || len(vars) == 0 {
				continue
			}
			for _, v := range vars {
				if _, has := v["value"]; has {
					v["value"], changed = json.RawMessage(`"`+Redacted+`"`), true
				}
			}
			srv[key], _ = json.Marshal(vars)
		}
	}
	if !changed {
		return nil, false
	}
	params["mcpServers"], _ = json.Marshal(servers)
	m["params"], _ = json.Marshal(params)
	out, err := json.Marshal(m)
	return out, err == nil
}

// MetaFrom is the _meta key of a session/prompt that an agent sent
// through sulky (a planning agent prompting a workspace it started):
// {"sulky/from": {"session", "workspace", "title"}}. Only the log has it
// (LogOnly), so the transcript shows who wrote the prompt.
const MetaFrom = "sulky/from"

// LogOnly returns the frame the agent gets when frame carries marks for
// the log alone (MetaFrom in a session/prompt's _meta): the same frame
// without them. ok is false when there are none; the frame then goes out
// as it is. The agent need not know sulky's marks, and an adapter that
// checked _meta strictly would refuse the prompt.
func LogOnly(frame []byte) (agent []byte, ok bool) {
	if !bytes.Contains(frame, []byte(`"`+MetaFrom+`"`)) {
		return nil, false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(frame, &m) != nil {
		return nil, false
	}
	var method string
	if json.Unmarshal(m["method"], &method) != nil || method != MethodSessionPrompt {
		return nil, false
	}
	var params map[string]json.RawMessage
	if json.Unmarshal(m["params"], &params) != nil {
		return nil, false
	}
	var meta map[string]json.RawMessage
	if json.Unmarshal(params["_meta"], &meta) != nil {
		return nil, false
	}
	if _, has := meta[MetaFrom]; !has {
		return nil, false
	}
	delete(meta, MetaFrom)
	if len(meta) == 0 {
		delete(params, "_meta")
	} else {
		params["_meta"], _ = json.Marshal(meta)
	}
	m["params"], _ = json.Marshal(params)
	out, err := json.Marshal(m)
	return out, err == nil
}
