package harness

import (
	"context"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/config"
)

// The answer of Codex' app-server as it came
// (docs/spikes/codex.md, "Plan limits via the app-server").
const codexLimits = `{"ordinaryUsageAllowed":true,"rateLimits":{"limitId":"codex","limitName":null,
"primary":{"usedPercent":8,"windowDurationMins":300,"resetsAt":1796865063},
"secondary":{"usedPercent":2,"windowDurationMins":10080,"resetsAt":1797106686},
"credits":{"hasCredits":false,"unlimited":false,"balance":"0"},"planType":"plus","rateLimitReachedType":null},
"rateLimitsByLimitId":{"codex":{"limitId":"codex"}}}`

// codexLimitsByID has a model-specific limit beside the main one, in the
// shape of rateLimitsByLimitId (docs/spikes/codex.md), and one that was
// reached without a window at 100 %.
const codexLimitsByID = `{"rateLimits":{"limitId":"codex","limitName":null,
"primary":{"usedPercent":8,"windowDurationMins":300,"resetsAt":1796865063},
"secondary":{"usedPercent":2,"windowDurationMins":10080,"resetsAt":1797106686}},
"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":8,"windowDurationMins":300}},
"codex_bengalfox":{"limitId":"codex_bengalfox","limitName":"GPT-5.3-Codex-Spark",
"primary":{"usedPercent":50,"windowDurationMins":300,"resetsAt":1796865063},
"secondary":{"usedPercent":25,"windowDurationMins":10080,"resetsAt":1797106686}},
"other":{"limitName":null,"primary":{"usedPercent":97,"windowDurationMins":300},"rateLimitReachedType":"rate_limit_reached"}}}`

func TestParseCodexLimits(t *testing.T) {
	for _, c := range []struct {
		name, in, want string
	}{
		{"as it came", codexLimits, "five_hour allowed 0.08 1796865063|seven_day allowed 0.02 1797106686"},
		{"used up", `{"rateLimits":{"primary":{"usedPercent":100,"windowDurationMins":300,"resetsAt":5},"secondary":{"usedPercent":40,"windowDurationMins":10080}}}`,
			"five_hour rejected 1 5|seven_day allowed 0.4 0"},
		// Reached without a window at 100 %: the fuller one is.
		{"reached", `{"rateLimits":{"primary":{"usedPercent":30,"windowDurationMins":300},"secondary":{"usedPercent":99.5,"windowDurationMins":10080},"rateLimitReachedType":"rate_limit_reached"}}`,
			"five_hour allowed 0.3 0|seven_day rejected 0.995 0"},
		{"unknown length", `{"rateLimits":{"primary":{"usedPercent":30,"windowDurationMins":60},"secondary":{"usedPercent":10,"windowDurationMins":10080}}}`,
			"seven_day allowed 0.1 0"},
		// A model-specific limit beside the main one, which comes again
		// under its own id; a name is the id when Codex names none.
		{"limits by id", codexLimitsByID,
			"five_hour allowed 0.08 1796865063|seven_day allowed 0.02 1797106686|codex_bengalfox(GPT-5.3-Codex-Spark)/five_hour allowed 0.5 1796865063|codex_bengalfox(GPT-5.3-Codex-Spark)/seven_day allowed 0.25 1797106686|other(other)/five_hour rejected 0.97 0"},
		{"only limits by id", `{"rateLimits":null,"rateLimitsByLimitId":{"x":{"primary":{"usedPercent":10,"windowDurationMins":300}}}}`, "x(x)/five_hour allowed 0.1 0"},
		// Codex' own order of the limits after the main one, not by id.
		{"order kept", `{"rateLimits":{"primary":{"usedPercent":1,"windowDurationMins":300}},"rateLimitsByLimitId":{"zz":{"primary":{"usedPercent":10,"windowDurationMins":300}},"aa":{"primary":{"usedPercent":20,"windowDurationMins":300}},"mm":{"primary":{"usedPercent":30,"windowDurationMins":300}}}}`,
			"five_hour allowed 0.01 0|zz(zz)/five_hour allowed 0.1 0|aa(aa)/five_hour allowed 0.2 0|mm(mm)/five_hour allowed 0.3 0"},
		{"no limits", `{"rateLimits":null}`, "error"},
		{"no window", `{"rateLimits":{"primary":null,"secondary":{"usedPercent":10}}}`, "error"},
		{"not json", `{`, "error"},
	} {
		ls, err := ParseCodexLimits([]byte(c.in))
		got := "error"
		if err == nil {
			var parts []string
			for _, l := range ls {
				w := l.Window
				if l.Limit != "" {
					w = l.Limit + "(" + l.LimitName + ")/" + w
				}
				parts = append(parts, strings.Join([]string{w, l.Status, strconv.FormatFloat(l.Utilization, 'f', -1, 64), strconv.FormatInt(l.ResetsAt, 10)}, " "))
			}
			got = strings.Join(parts, "|")
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func FuzzParseCodexLimits(f *testing.F) {
	f.Add([]byte(codexLimits))
	f.Add([]byte(codexLimitsByID))
	f.Add([]byte(`{"rateLimits":{"primary":{"usedPercent":100,"windowDurationMins":300},"rateLimitReachedType":"x"}}`))
	f.Add([]byte(`{"rateLimits":{"secondary":{"usedPercent":-1,"windowDurationMins":10080}}}`))
	f.Add([]byte(`{"rateLimitsByLimitId":{"a":{"limitId":"00","primary":{"usedPercent":1,"windowDurationMins":300}},"00":{"primary":{"usedPercent":2,"windowDurationMins":300}}}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		ls, err := ParseCodexLimits(b)
		if err == nil && len(ls) == 0 {
			t.Fatal("no windows without an error")
		}
		seen := map[[2]string]bool{}
		for _, l := range ls {
			if (l.Window != "five_hour" && l.Window != "seven_day") || (l.Status != "allowed" && l.Status != "rejected") || l.Utilization < 0 ||
				l.WindowSecs == 0 || (l.Limit != "" && l.LimitName == "") || seen[[2]string{l.Limit, l.Window}] {
				t.Fatalf("%+v", l)
			}
			seen[[2]string{l.Limit, l.Window}] = true
		}
	})
}

// The question runs as the protocol wants it, against a stand-in that
// answers only in order, skips a notification in between, and ends.
func TestReadCodexLimits(t *testing.T) {
	answer := strings.ReplaceAll(codexLimits, "\n", "")
	script := `read l; case "$l" in *'"initialize"'*) ;; *) exit 1;; esac
echo '{"jsonrpc":"2.0","id":1,"result":{}}'
read l; case "$l" in *'"initialized"'*) ;; *) exit 1;; esac
read l; case "$l" in *'account/rateLimits/read'*) ;; *) exit 1;; esac
echo '{"jsonrpc":"2.0","method":"account/updated","params":{}}'
echo '{"jsonrpc":"2.0","id":2,"result":` + answer + `}'
read l`
	h := config.Harness{Command: []string{"sh", "-c", script, "sh"}, LimitsArgs: []string{"cli", "app-server"}, Auth: "subscription"}
	ls, err := ReadCodexLimits(context.Background(), h, os.Environ(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 2 || ls[0].Window != "five_hour" || ls[0].Utilization != 0.08 {
		t.Fatalf("%+v", ls)
	}

	h.Command = []string{"sh", "-c", `echo '{"jsonrpc":"2.0","id":1,"result":{}}'; read l; read l; read l; echo '{"jsonrpc":"2.0","id":2,"error":{"code":-32603,"message":"not logged in"}}'`, "sh"}
	if _, err := ReadCodexLimits(context.Background(), h, os.Environ(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Errorf("an error answer: %v", err)
	}

	// A server that never answers is killed with its group at the deadline.
	h.Command = []string{"sh", "-c", `echo started >&2; sleep 30`, "sh"}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = ReadCodexLimits(ctx, h, os.Environ(), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "started") || time.Since(start) > 5*time.Second {
		t.Errorf("a silent server: %v after %s", err, time.Since(start))
	}

	if _, err := ReadCodexLimits(context.Background(), config.Harness{Command: []string{"x"}}, nil, t.TempDir()); err == nil {
		t.Error("a harness without limits_args is asked")
	}
}

// agyUsage is what `agy usage --json` printed on a Starter account
// (docs/spikes/antigravity.md).
const agyUsage = `{"conversation_id":"","status":"SUCCESS","response":"Gemini Models\tWeekly Limit Remaining\t90%\t2026-12-17T14:13:25Z\n","duration_seconds":0,"num_turns":0,"usage":{"input_tokens":0,"output_tokens":0,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":0},"command":{"name":"usage","data":{"description":"Within each group, models share a weekly limit.","groups":[{"name":"Gemini Models","description":"Models within this group: Gemini 4 Hydrogen","buckets":[{"id":"gemini-weekly","name":"Weekly Limit Remaining","description":"You have used some of your weekly limit, it will fully refresh in 6 days, 23 hours.","window":"weekly","remaining_fraction":0.8999199867248535,"reset_time":"2026-12-17T14:13:25Z"}]}]}}}`

func TestParseAntigravityLimits(t *testing.T) {
	bucket := func(window string, left float64) string {
		return fmt.Sprintf(`{"window":%q,"remaining_fraction":%g,"reset_time":"1970-01-01T00:00:05Z"}`, window, left)
	}
	group := func(name string, buckets ...string) string {
		return fmt.Sprintf(`{"name":%q,"buckets":[%s]}`, name, strings.Join(buckets, ","))
	}
	groups := func(gs ...string) string {
		return `{"status":"SUCCESS","command":{"data":{"groups":[` + strings.Join(gs, ",") + `]}}}`
	}
	for _, c := range []struct {
		name, in, want string
	}{
		{"as it came", agyUsage, "gemini-models(Gemini Models)/seven_day allowed 0.10008 1797516805"},
		{"used up", groups(group("Gemini Models", bucket("weekly", 0))), "gemini-models(Gemini Models)/seven_day rejected 1 5"},
		// Every group is a limit of its own.
		{"two groups", groups(group("Gemini Models", bucket("weekly", 0.7)), group("Claude  Models", bucket("weekly", 0.2))),
			"gemini-models(Gemini Models)/seven_day allowed 0.3 5|claude-models(Claude  Models)/seven_day allowed 0.8 5"},
		{"a day and a week", groups(group("Gemini Models", bucket("daily", 0.5), bucket("hourly", 0.1), bucket("weekly", 0.75))),
			"gemini-models(Gemini Models)/one_day allowed 0.5 5|gemini-models(Gemini Models)/seven_day allowed 0.25 5"},
		{"a group without a name", groups(`{"buckets":[` + bucket("weekly", 0.9) + `,` + bucket("weekly", 0.6) + `]}`), "group-1(group-1)/seven_day allowed 0.4 5"},
		{"no window", groups(group("Gemini Models", bucket("hourly", 0.5))), "error"},
		{"failed", `{"status":"ERROR","command":{"data":{"groups":[]}}}`, "error"},
		{"not json", `{`, "error"},
	} {
		ls, err := ParseAntigravityLimits([]byte(c.in))
		got := "error"
		if err == nil {
			var parts []string
			for _, l := range ls {
				parts = append(parts, fmt.Sprintf("%s(%s)/%s %s %.10g %d", l.Limit, l.LimitName, l.Window, l.Status, math.Round(l.Utilization*1e6)/1e6, l.ResetsAt))
			}
			got = strings.Join(parts, "|")
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func FuzzParseAntigravityLimits(f *testing.F) {
	f.Add([]byte(agyUsage))
	f.Add([]byte(`{"status":"SUCCESS","command":{"data":{"groups":[{"name":"A","buckets":[{"window":"weekly","remaining_fraction":0}]},{"name":"a","buckets":[{"window":"daily","remaining_fraction":2},{"window":"weekly","remaining_fraction":0.5}]}]}}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		ls, err := ParseAntigravityLimits(b)
		if err == nil && len(ls) == 0 {
			t.Fatal("no windows without an error")
		}
		seen := map[[2]string]bool{}
		for _, l := range ls {
			if (l.Window != "one_day" && l.Window != "seven_day") || (l.Status != "allowed" && l.Status != "rejected") ||
				l.Utilization < 0 || l.Utilization > 1 || l.Limit == "" || l.LimitName == "" || seen[[2]string{l.Limit, l.Window}] {
				t.Fatalf("%+v", l)
			}
			seen[[2]string{l.Limit, l.Window}] = true
		}
	})
}

func TestReadUsageLimits(t *testing.T) {
	h := config.Harness{LimitsCommand: []string{"sh", "-c", `[ "$1 $2" = "usage --json" ] || exit 2; printf '%s\n' "$AGY_ANSWER"`, "sh", "usage", "--json"},
		Auth: "subscription", Env: map[string]string{"AGY_ANSWER": agyUsage}}
	ls, err := ReadUsageLimits(context.Background(), h, os.Environ(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 1 || ls[0].Window != "seven_day" || ls[0].Status != "allowed" {
		t.Fatalf("%+v", ls)
	}

	h.LimitsCommand = []string{"sh", "-c", `echo "not logged in" >&2; exit 1`}
	if _, err := ReadUsageLimits(context.Background(), h, os.Environ(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Errorf("a failing command: %v", err)
	}

	// A command that hangs is killed with its group at the deadline.
	h.LimitsCommand = []string{"sh", "-c", `sleep 30`}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := ReadUsageLimits(ctx, h, os.Environ(), t.TempDir()); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("a hanging command: %v after %s", err, time.Since(start))
	}

	if _, err := ReadUsageLimits(context.Background(), config.Harness{Command: []string{"x"}}, nil, t.TempDir()); err == nil {
		t.Error("a harness without limits_command is asked")
	}
}
