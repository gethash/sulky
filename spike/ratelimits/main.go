// Command ratelimits reads the event logs of the sessions under SULKY_HOME
// (default ~/.sulky), read-only, and lists what the hand test's
// rate-limit items wait for: every frame the fold classified as
// rate_limited (CLASSIFIED), every error that speaks of a limit, quota or
// HTTP 429 and that it did not (UNCLASSIFIED, the case that needs a fix
// in internal/attention) and every plan window a harness reported as
// rejected or close to its limit (WINDOW). Each line names the time, the
// harness, the adapter and its version and the session.
//
//	go run ./spike/ratelimits                  # all sessions of ~/.sulky
//	go run ./spike/ratelimits -since 720h      # only the last 30 days
//	go run ./spike/ratelimits -home /tmp/skdev
//
// It prints no prompts or answers, only the error text of the limit
// itself (cut to 160 characters), and writes nothing.
package main

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/paths"
)

// The kinds of a finding.
const (
	Classified   = "CLASSIFIED"   // the fold made it rate_limited
	Unclassified = "UNCLASSIFIED" // an error about a limit that the fold left alone
	Window       = "WINDOW"       // a plan window reported rejected or allowed_warning
)

// Finding is one line of the report.
type Finding struct {
	Kind    string
	At      time.Time
	Harness string
	Adapter string // name@version
	Session string
	Text    string
	Resets  time.Time // Classified: when the agent said the limit ends
}

// limitWords are what an error has to mention to be listed as
// UNCLASSIFIED: the fold's own words (attention.IsLimitError) and the
// others a provider uses.
var limitWords = regexp.MustCompile(`(?i)limit|quota|\b429\b|too many requests|exhausted|credits`)

func main() {
	home := flag.String("home", "", "the sulky home (default $SULKY_HOME or ~/.sulky)")
	since := flag.Duration("since", 0, "only frames this recent (0: all)")
	flag.Parse()
	dir := *home
	if dir == "" {
		l, err := paths.Default()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		dir = l.Home
	}
	var cutoff time.Time
	if *since > 0 {
		cutoff = time.Now().Add(-*since)
	}
	fs, err := Scan(paths.Layout{Home: dir}, cutoff)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	Report(os.Stdout, fs)
}

// Scan folds every session log under l and returns the findings, oldest
// first. Frames before cutoff (zero: none) are folded but not reported.
func Scan(l paths.Layout, cutoff time.Time) ([]Finding, error) {
	entries, err := os.ReadDir(l.SessionsDir())
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, d := range entries {
		if !d.IsDir() {
			continue
		}
		fs, err := scanSession(l, d.Name(), cutoff)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ratelimits: %s: %v\n", d.Name(), err)
		}
		out = append(out, fs...)
	}
	slices.SortStableFunc(out, func(a, b Finding) int { return a.At.Compare(b.At) })
	return out, nil
}

func scanSession(l paths.Layout, id string, cutoff time.Time) ([]Finding, error) {
	st := attention.New(id, 0)
	harness := harnessOf(l, id)
	var out []Finding
	seen := map[string]bool{}
	lastWindow := map[string]string{}
	add := func(f Finding, ts int64) {
		f.At = time.UnixMilli(ts)
		if f.At.Before(cutoff) {
			return
		}
		f.Session = id
		f.Harness = harness
		f.Adapter = cmp.Or(st.AdapterName, "?") + "@" + cmp.Or(st.AdapterVersion, "?")
		out = append(out, f)
	}
	err := eventlog.Read(l.Events(id), 0, func(e eventlog.Envelope) error {
		prev := st.Status
		r := st.Fold(e)
		if st.Status == attention.RateLimited && (r.StatusChanged || prev != attention.RateLimited) {
			f := Finding{Kind: Classified, Text: cut(st.LastError)}
			if st.RateLimitResetsAt > 0 {
				f.Resets = time.Unix(st.RateLimitResetsAt, 0)
			}
			add(f, e.TS)
			seen[oneLine(st.LastError)] = true
		}
		if rl := r.RateLimit; rl != nil {
			for _, w := range windowsOf(rl) {
				if w.status != "rejected" && w.status != "allowed_warning" {
					lastWindow[w.name] = w.status
					continue
				}
				if lastWindow[w.name] == w.status {
					continue
				}
				lastWindow[w.name] = w.status
				add(Finding{Kind: Window, Text: w.name + " " + w.status}, e.TS)
			}
		}
		if st.Status == attention.RateLimited {
			return nil
		}
		for _, t := range errorTexts(e, st) {
			if !limitWords.MatchString(t.text) || seen[t.key] {
				continue
			}
			seen[t.key] = true
			add(Finding{Kind: Unclassified, Text: cut(t.text)}, e.TS)
		}
		return nil
	})
	return out, err
}

type window struct{ name, status string }

// windowsOf is every window a rate_limit_event reports, the one of the
// event itself and those of unifiedWindows.
func windowsOf(rl *acp.RateLimit) []window {
	var ws []window
	if rl.Status != "" {
		ws = append(ws, window{cmp.Or(rl.Window, "window"), rl.Status})
	}
	for name, w := range rl.UnifiedWindows {
		if w.Status != "" {
			ws = append(ws, window{name, w.Status})
		}
	}
	slices.SortFunc(ws, func(a, b window) int { return cmp.Compare(a.name, b.name) })
	return ws
}

// errorTexts are the texts of the envelope that say something failed: a
// JSON-RPC error of the agent, the harness's exit error, and the error
// the fold took from the turn (a failed turn the agent reported on the
// side, as Codex does).
//
// text is what the limit words are looked for in (an error's data too);
// key identifies the error, so that the same one seen as a frame and as
// the session's last error is listed once.
func errorTexts(e eventlog.Envelope, st *attention.State) []errorText {
	var out []errorText
	switch e.Dir {
	case eventlog.DirIn:
		if m, err := acp.Parse(e.Frame); err == nil && m.Error != nil {
			msg := oneLine(m.Error.Message)
			out = append(out, errorText{key: msg, text: strings.TrimSpace(msg + " " + string(m.Error.Data))})
		}
	case eventlog.DirSys:
		if s, ok := eventlog.ParseSys(e.Frame); ok && s.Error != "" {
			out = append(out, errorText{key: oneLine(s.Error), text: s.Error})
		}
	}
	if st.Status == attention.Error && st.LastError != "" {
		out = append(out, errorText{key: oneLine(st.LastError), text: st.LastError})
	}
	return out
}

type errorText struct{ key, text string }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// harnessOf names the harness of a session from its spec's command (the
// daemon's database has the name, but opening it would migrate it).
func harnessOf(l paths.Layout, id string) string {
	b, err := os.ReadFile(l.Spec(id))
	if err != nil {
		return "?"
	}
	var spec struct {
		Command []string `json:"command"`
	}
	_ = json.Unmarshal(b, &spec)
	cmdline := strings.ToLower(strings.Join(spec.Command, " "))
	for _, h := range []struct{ word, name string }{
		{"claude", "claude"}, {"opencode", "opencode"}, {"codex", "codex"}, {"agy", "antigravity"}, {"antigravity", "antigravity"},
	} {
		if strings.Contains(cmdline, h.word) {
			return h.name
		}
	}
	if len(spec.Command) > 0 {
		return filepath.Base(spec.Command[0])
	}
	return "?"
}

func cut(s string) string {
	s = oneLine(s)
	if r := []rune(s); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return s
}

// Report prints the findings, one per line, and a summary.
func Report(w io.Writer, fs []Finding) {
	count := map[string]int{}
	for _, f := range fs {
		count[f.Kind]++
		line := fmt.Sprintf("%s  %-12s  %-11s  %-28s  %s  %s", f.At.Local().Format("2006-01-02 15:04:05"), f.Kind, f.Harness, f.Adapter, f.Session, f.Text)
		if !f.Resets.IsZero() {
			line += "  (resets " + f.Resets.Local().Format("2006-01-02 15:04") + ")"
		}
		fmt.Fprintln(w, line)
	}
	fmt.Fprintf(w, "\n%d classified as rate_limited, %d unclassified limit errors, %d plan windows rejected or near their limit\n",
		count[Classified], count[Unclassified], count[Window])
	if count[Classified]+count[Unclassified] == 0 {
		fmt.Fprintln(w, "no limit seen yet: the hand test's rate-limit items stay open")
	}
	if count[Unclassified] > 0 {
		fmt.Fprintln(w, "UNCLASSIFIED lines are what internal/attention (IsLimitError, limitText) misses: add their wording to the fold and to docs/spikes/<harness>.md")
	}
}
