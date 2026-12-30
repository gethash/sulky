package daemon

import (
	"slices"
	"strings"
	"testing"
)

func TestRedactLog(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		// Token shapes, wherever they stand.
		{`level=WARN msg="key sk-ant-api03-AbCdEf_12-xyz rejected"`, `level=WARN msg="key [redacted] rejected"`},
		{`using sk-proj-ABCDEFGHIJKLMNOPQRSTUVWX now`, `using [redacted] now`},
		{`push with ghp_ABCDEFGHIJKLMNOPQRSTuvwx1234 failed`, `push with [redacted] failed`},
		{`gho_ABCDEFGHIJKLMNOPQRSTUV ghs_ABCDEFGHIJKLMNOPQRSTUV ghu_ABCDEFGHIJKLMNOPQRSTUV ghr_ABCDEFGHIJKLMNOPQRSTUV`, `[redacted] [redacted] [redacted] [redacted]`},
		{`url=https://x/?t=github_pat_11ABCDEFG_abcdefghijklmnop`, `url=https://x/?t=[redacted]`},
		{`glpat-abcdefghijKLMNOPQRST12 seen`, `[redacted] seen`},
		{`hook xoxb-1234567890-abcdef ok`, `hook [redacted] ok`},
		{`header="Bearer eyJhbGciOi.abc.def" next=1`, `header="Bearer [redacted]" next=1`},
		{`sent Authorization: Basic dXNlcjpwYXNz extra words`, `sent Authorization: [redacted]`},
		{`authorization:token abc`, `Authorization: [redacted]`},
		// slog attributes named for a secret.
		{`level=INFO msg=start api_key=abc123 harness=claude`, `level=INFO msg=start api_key=[redacted] harness=claude`},
		{`token="two words" ok=true`, `token="[redacted]" ok=true`},
		{`client_secret=s3cr3t password=hunter2 passwd=x`, `client_secret=[redacted] password=[redacted] passwd=[redacted]`},
		{`apiKey=x accessToken=y APIKey=z refresh-token=w`, `apiKey=[redacted] accessToken=[redacted] APIKey=[redacted] refresh-token=[redacted]`},
		{`env ANTHROPIC_API_KEY=abc GITHUB_TOKEN=def`, `env ANTHROPIC_API_KEY=[redacted] GITHUB_TOKEN=[redacted]`},
		{`req.auth.token=abc`, `req.auth.token=[redacted]`},
		{`apikey=a privatekey=b mysecret=c dbpassword=d`, `apikey=[redacted] privatekey=[redacted] mysecret=[redacted] dbpassword=[redacted]`},
		{`msg="calling gh with token=abc" err=nil`, `msg="calling gh with token=[redacted]" err=nil`},
		{`token="esc \" quote" x=1`, `token="[redacted]" x=1`},
		// JSON keys, plain and escaped inside a quoted slog value.
		{`body={"api_key":"abc","model":"haiku"}`, `body={"api_key":"[redacted]","model":"haiku"}`},
		{`{"token" : "a b c", "secret":"x\"y"}`, `{"token" : "[redacted]", "secret":"[redacted]"}`},
		{`msg="frame {\"password\":\"hunter2\",\"user\":\"me\"}"`, `msg="frame {\"password\":\"[redacted]\",\"user\":\"me\"}"`},
		// Redacting twice changes nothing.
		{`token=[redacted] {"key":"[redacted]"}`, `token=[redacted] {"key":"[redacted]"}`},
	} {
		if got := redactLog(tc.in); got != tc.want {
			t.Errorf("redactLog(%q)\n got  %q\n want %q", tc.in, got, tc.want)
		}
		if got := redactLog(redactLog(tc.in)); got != tc.want {
			t.Errorf("redactLog twice (%q) = %q", tc.in, got)
		}
	}
}

// TestRedactLogLeavesOrdinaryText: words that merely contain a token
// prefix or a secret word stay as they are.
func TestRedactLogLeavesOrdinaryText(t *testing.T) {
	for _, in := range []string{
		`time=2026-12-31T10:00:00.000+01:00 level=INFO msg="sulky daemon ready" home=/Users/me/.sulky version=v0.4.0`,
		`disk-usage=12 task-runner=go risk-assessment-tool-with-a-long-name=1`,
		`ask-me-anything-about-the-long-weekend kiosk-mode-enabled-for-the-whole-day`,
		`monkey=banana turkey=1 hockey=2 donkey=3 whiskey=4 jockey=5`,
		`keychain="sulky: claude" keyed=1 keys=3 tokens=1500 input_tokens=12 output_tokens=7`,
		`{"tokens":12,"monkey":"banana","keychain":"item","model":"haiku"}`,
		`msg="Bearer"`, `ghp_short sk-short sk-ant-short glpat-short xoxb-short`,
		`sk_ABCDEFGHIJKLMNOPQRSTUVWXYZ ghx_ABCDEFGHIJKLMNOPQRSTUVWXYZ`,
		`the bearer of news`, `msg="authorization required"`,
		`token= x`, `msg="no key here"`,
	} {
		if got := redactLog(in); got != in {
			t.Errorf("redactLog(%q) changed it to %q", in, got)
		}
	}
}

func TestSecretName(t *testing.T) {
	yes := []string{"key", "KEY", "api_key", "apiKey", "APIKey", "x-api-key", "token", "GH_TOKEN", "accessToken", "authtoken",
		"secret", "clientSecret", "password", "Password", "db.password", "passwd", "passphrase", "apikey", "secrets"}
	no := []string{"monkey", "turkey", "keychain", "keyed", "keys", "tokens", "input_tokens", "tokenizer", "secretary_name",
		"passport", "disk", "task", "author", "keyword", "hockey_score"}
	for _, n := range yes {
		if !secretName(n) {
			t.Errorf("secretName(%q) = false", n)
		}
	}
	for _, n := range no {
		if secretName(n) {
			t.Errorf("secretName(%q) = true", n)
		}
	}
	if got, want := nameSegments("APIKey.refresh-token_x2Value"), []string{"api", "key", "refresh", "token", "x2", "value"}; !slices.Equal(got, want) {
		t.Errorf("nameSegments = %q, want %q", got, want)
	}
}

func TestLogLine(t *testing.T) {
	if got := logLine([]byte("a token=abc\r")); got != "a token=[redacted]" {
		t.Errorf("logLine = %q", got)
	}
	long := strings.Repeat("é", logMaxLine) // two bytes each: the cut must not split one
	got := logLine([]byte(long))
	if !strings.HasSuffix(got, "…") || len(got) > logMaxLine+len("…") || !strings.HasPrefix(got, "éé") {
		t.Fatalf("cut line: %d bytes, ends %q", len(got), got[len(got)-8:])
	}
	if strings.ContainsRune(strings.TrimSuffix(got, "…"), '�') {
		t.Error("cut inside a rune")
	}
	// A secret right at the cut is redacted before cutting, so no part of it shows.
	line := strings.Repeat("x", logMaxLine-10) + " sk-ant-" + strings.Repeat("A", 40)
	if got := logLine([]byte(line)); strings.Contains(got, "sk-ant") || strings.Contains(got, "AAAA") {
		t.Errorf("secret at the cut leaked: %q", got[len(got)-30:])
	}
}
