package harness

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/config"
)

// PlanLimit is one window of a subscription's plan as the harness's own
// server names it, in the words of plan_window.
type PlanLimit struct {
	// Limit is the limit the window belongs to: "" for the account's main
	// one, else the harness's id for it (Codex' limitId, an Antigravity
	// group); LimitName says it for people.
	Limit       string
	LimitName   string
	Window      string  // five_hour | one_day | seven_day
	WindowSecs  int64   // the window's length
	Status      string  // allowed | rejected
	Utilization float64 // share used, 0–1
	ResetsAt    int64   // unix seconds; 0: not named
}

// LimitsTimeout bounds one question to a harness's server: it starts,
// says hello and asks the account service once (1–2 s on a warm npx cache).
const LimitsTimeout = 20 * time.Second

// ReadCodexLimits asks a Codex app-server, started as h.Command plus
// h.LimitsArgs in dir, for the account's plan windows
// (account/rateLimits/read): no model call, no tokens. Its environment is
// the harness's own (BuildEnv), so a CODEX_HOME in [harness.*] env picks
// the account. Codex reports none over ACP (docs/spikes/codex.md).
func ReadCodexLimits(ctx context.Context, h config.Harness, environ []string, dir string) ([]PlanLimit, error) {
	if len(h.Command) == 0 || len(h.LimitsArgs) == 0 {
		return nil, errors.New("no limits_args")
	}
	ctx, cancel := context.WithTimeout(ctx, LimitsTimeout)
	defer cancel()
	args := append(append([]string{}, h.Command[1:]...), h.LimitsArgs...)
	cmd := exec.CommandContext(ctx, h.Command[0], args...)
	cmd.Env, _ = BuildEnv(h, environ, nil)
	cmd.Dir = dir // not a repo: npx would read its .npmrc
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr strings.Builder
	cmd.Stderr = &limitWriter{w: &stderr, n: 4096}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	result, err := askAppServer(in, out)
	// The server ends with its stdin; a kill of the group catches what npx
	// started beneath it should it not.
	in.Close()
	if cmd.Wait() != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("no answer within %s", LimitsTimeout)
		}
		if s := lastLine(stderr.String()); s != "" {
			err = fmt.Errorf("%w: %s", err, s)
		}
		return nil, err
	}
	return ParseCodexLimits(result)
}

// askAppServer says hello and asks for the rate limits, as the app-server
// protocol wants it: initialize, its answer, initialized, then the request.
// Notifications and requests of the server in between are skipped.
func askAppServer(in io.Writer, out io.Reader) (json.RawMessage, error) {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	answer := func(id string) (json.RawMessage, error) {
		for sc.Scan() {
			var m struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(sc.Bytes(), &m) != nil || m.Method != "" || string(m.ID) != id {
				continue
			}
			if m.Error != nil {
				return nil, errors.New(m.Error.Message)
			}
			return m.Result, nil
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("the server ended without an answer")
	}
	send := func(lines ...string) error {
		_, err := io.WriteString(in, strings.Join(lines, "\n")+"\n")
		return err
	}
	if err := send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"sulky","version":"0"}}}`); err != nil {
		return nil, err
	}
	if _, err := answer("1"); err != nil {
		return nil, err
	}
	if err := send(`{"jsonrpc":"2.0","method":"initialized"}`, `{"jsonrpc":"2.0","id":2,"method":"account/rateLimits/read"}`); err != nil {
		return nil, err
	}
	return answer("2")
}

// codexWindow is one window of a Codex limit.
type codexWindow struct {
	UsedPercent        float64 `json:"usedPercent"`
	WindowDurationMins *int64  `json:"windowDurationMins"`
	ResetsAt           *int64  `json:"resetsAt"`
}

// codexLimit is one limit in account/rateLimits/read.
type codexLimit struct {
	LimitID              *string      `json:"limitId"`
	LimitName            *string      `json:"limitName"`
	Primary              *codexWindow `json:"primary"`
	Secondary            *codexWindow `json:"secondary"`
	RateLimitReachedType *string      `json:"rateLimitReachedType"`
}

// ParseCodexLimits reads the result of account/rateLimits/read: the main
// limit (rateLimits) as the limit "", and every other one in
// rateLimitsByLimitId (model-specific limits) under its limitId, each
// with its primary and secondary window. A window is known by its length
// (300 minutes: five_hour, 10080: seven_day), others are left out. It is
// rejected when used up; when Codex says a limit was reached without a
// window of it at 100 %, its fuller window is the one reached.
func ParseCodexLimits(result []byte) ([]PlanLimit, error) {
	var r struct {
		RateLimits *codexLimit            `json:"rateLimits"`
		ByID       map[string]*codexLimit `json:"rateLimitsByLimitId"`
	}
	if err := json.Unmarshal(result, &r); err != nil {
		return nil, err
	}
	var raw struct {
		ByID json.RawMessage `json:"rateLimitsByLimitId"`
	}
	_ = json.Unmarshal(result, &raw)
	if r.RateLimits == nil && len(r.ByID) == 0 {
		return nil, errors.New("no rate limits (not a ChatGPT login?)")
	}
	var out []PlanLimit
	main := ""
	if l := r.RateLimits; l != nil {
		if l.LimitID != nil {
			main = *l.LimitID
		}
		name := ""
		if l.LimitName != nil {
			name = *l.LimitName
		}
		out = append(out, codexWindows(l, "", name)...)
	}
	// After the main limit, the others in the order Codex lists them
	// (a Go map has none, so the keys are read off the JSON); keys the
	// scan missed follow by id.
	ids := jsonKeys(raw.ByID)
	ids = slices.DeleteFunc(ids, func(id string) bool { _, ok := r.ByID[id]; return !ok })
	ids = slices.Compact(ids)
	var rest []string
	for id := range r.ByID {
		if !slices.Contains(ids, id) {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	ids = append(ids, rest...)
	// Two keys can name the same limit through limitId, and a key can
	// repeat in the JSON: each limit counts once, under its first key.
	done := map[string]bool{}
	for _, key := range ids {
		l := r.ByID[key]
		if l == nil {
			continue
		}
		id := key
		if l.LimitID != nil && *l.LimitID != "" {
			id = *l.LimitID
		}
		// The main limit comes again under its id; "" is the main one's.
		if id == "" || (r.RateLimits != nil && (key == main || id == main)) || done[id] {
			continue
		}
		done[id] = true
		name := id
		if l.LimitName != nil && *l.LimitName != "" {
			name = *l.LimitName
		}
		out = append(out, codexWindows(l, id, name)...)
	}
	if len(out) == 0 {
		return nil, errors.New("no known plan window")
	}
	return out, nil
}

// jsonKeys are the keys of the JSON object raw in document order; nil when
// raw is not an object.
func jsonKeys(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return keys
		}
		k, _ := t.(string)
		keys = append(keys, k)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return keys
		}
	}
	return keys
}

// codexWindows are the known windows of one Codex limit, one per window.
func codexWindows(c *codexLimit, id, name string) []PlanLimit {
	var out []PlanLimit
	fullest := -1
	for _, w := range []*codexWindow{c.Primary, c.Secondary} {
		if w == nil || w.WindowDurationMins == nil {
			continue
		}
		window := map[int64]string{300: "five_hour", 10080: "seven_day"}[*w.WindowDurationMins]
		if window == "" || w.UsedPercent < 0 {
			continue
		}
		l := PlanLimit{Limit: id, LimitName: name, Window: window, WindowSecs: *w.WindowDurationMins * 60,
			Status: "allowed", Utilization: w.UsedPercent / 100}
		if w.ResetsAt != nil && *w.ResetsAt > 0 {
			l.ResetsAt = *w.ResetsAt
		}
		if w.UsedPercent >= 100 {
			l.Status = "rejected"
		}
		if i := slices.IndexFunc(out, func(o PlanLimit) bool { return o.Window == window }); i >= 0 {
			if l.Utilization > out[i].Utilization {
				out[i] = l
			}
		} else {
			out = append(out, l)
		}
	}
	for i := range out {
		if fullest < 0 || out[i].Utilization > out[fullest].Utilization {
			fullest = i
		}
	}
	if t := c.RateLimitReachedType; t != nil && *t != "" && fullest >= 0 {
		if !slices.ContainsFunc(out, func(l PlanLimit) bool { return l.Status == "rejected" }) {
			out[fullest].Status = "rejected"
		}
	}
	return out
}

// ReadUsageLimits runs h.LimitsCommand in dir and reads the plan windows
// it prints the way Antigravity's `agy usage --json` does: no model call,
// no tokens. Its environment is the harness's own (BuildEnv).
func ReadUsageLimits(ctx context.Context, h config.Harness, environ []string, dir string) ([]PlanLimit, error) {
	if len(h.LimitsCommand) == 0 {
		return nil, errors.New("no limits_command")
	}
	ctx, cancel := context.WithTimeout(ctx, LimitsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.LimitsCommand[0], h.LimitsCommand[1:]...)
	cmd.Env, _ = BuildEnv(h, environ, nil)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var stdout, stderr strings.Builder
	cmd.Stdout = &limitWriter{w: &stdout, n: 1 << 20}
	cmd.Stderr = &limitWriter{w: &stderr, n: 4096}
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	return ParseAntigravityLimits([]byte(stdout.String()))
}

// agyWindows are the bucket windows of `agy usage` sulky knows, by the
// names sulky gives windows of their length.
var agyWindows = map[string]struct {
	name string
	secs int64
}{
	"weekly": {"seven_day", 7 * 24 * 3600},
	"daily":  {"one_day", 24 * 3600},
}

// ParseAntigravityLimits reads `agy usage --json`: buckets in groups of
// models, each with a window, the share remaining and when it resets
// (docs/spikes/antigravity.md). Every group is a limit of its own (its id
// from its name: "Gemini Models" is gemini-models), with a window per
// bucket: weekly is seven_day, daily one_day; buckets of other windows
// are left out. A bucket with nothing left is rejected.
func ParseAntigravityLimits(out []byte) ([]PlanLimit, error) {
	var r struct {
		Status  string `json:"status"`
		Command struct {
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						Window    string   `json:"window"`
						Remaining *float64 `json:"remaining_fraction"`
						ResetTime string   `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, err
	}
	if r.Status != "" && r.Status != "SUCCESS" {
		return nil, fmt.Errorf("agy usage: %s", r.Status)
	}
	var ls []PlanLimit
	for i, g := range r.Command.Data.Groups {
		id := strings.Join(strings.Fields(strings.ToLower(g.Name)), "-")
		if id == "" {
			id = fmt.Sprintf("group-%d", i+1)
		}
		name := cmp.Or(strings.TrimSpace(g.Name), id)
		for _, b := range g.Buckets {
			w, ok := agyWindows[b.Window]
			if !ok || b.Remaining == nil || *b.Remaining < 0 {
				continue
			}
			l := PlanLimit{Limit: id, LimitName: name, Window: w.name, WindowSecs: w.secs,
				Status: "allowed", Utilization: max(0, min(1, 1-*b.Remaining))}
			if t, err := time.Parse(time.RFC3339, b.ResetTime); err == nil {
				l.ResetsAt = t.Unix()
			}
			if *b.Remaining <= 0 {
				l.Status = "rejected"
			}
			// Two buckets of one window in a group (or two groups of
			// one name): the fuller stops work first.
			if j := slices.IndexFunc(ls, func(o PlanLimit) bool { return o.Limit == id && o.Window == w.name }); j >= 0 {
				if l.Utilization > ls[j].Utilization {
					ls[j] = l
				}
				continue
			}
			ls = append(ls, l)
		}
	}
	if len(ls) == 0 {
		return nil, errors.New("no known plan window")
	}
	return ls, nil
}

// limitWriter keeps the first n bytes written to it.
type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSpace(s)
}
