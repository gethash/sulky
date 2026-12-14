package store

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestFTSQuery(t *testing.T) {
	for in, want := range map[string]string{
		"payment gateway":        `"payment"* "gateway"*`,
		`"retry logic" flaky`:    `"retry logic" "flaky"*`,
		`fix "retry logic"`:      `"fix"* "retry logic"`,
		"OR NOT foo-bar":         `"OR"* "NOT"* "foo-bar"*`,
		`say "hi`:                `"say"* "hi"`,
		`a"b`:                    `"a" "b"`,
		"foo\u00a0bar\u3000baz":  `"foo"* "bar"* "baz"*`,
		"x y2":                   `"x" "y2"*`,
		"- * ( )":                "",
		"  ":                     "",
		"Größe":                  `"Größe"*`,
		"col:val NEAR(x y)":      `"col:val"* "NEAR(x"* "y)"*`,
		"quote\"\"inside":        `"quote"* "inside"*`,
		"tab\tand\nnewline here": `"tab"* "and"* "newline"* "here"*`,
	} {
		if got := FTSQuery(in); got != want {
			t.Errorf("FTSQuery(%q) = %s, want %s", in, got, want)
		}
	}
}

// Search finds entries by words and prefixes, ignores accents, narrows by
// project and session, marks the matches and never fails on what a person
// types.
func TestSearch(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1),('q','Q','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','feat','worktree','/w1',1),('w2','q','main','main','/w2',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,last_event_seq) VALUES('s1','w1','claude','subscription','sulky','stopped',1,1,9),('s2','w2','claude','subscription','sulky','stopped',1,1,4)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if behind, _ := s.SearchBehind(); !slices.Equal(behind, []string{"s1", "s2"}) && !slices.Equal(behind, []string{"s2", "s1"}) {
		t.Fatalf("behind: %v", behind)
	}
	if err := s.AddSearchDocs("s1", []SearchDoc{
		{Seq: 3, TS: 100, Kind: "prompt", Text: "Please fix the payment gateway retries"},
		{Seq: 5, TS: 200, Kind: "message", Text: "Die Größe der Puffer war falsch;\nich habe sie angepasst. \x02marks\x03 stay out"},
	}, nil, 9, 900); err != nil {
		t.Fatal(err)
	}
	if err := s.AddSearchDocs("s2", []SearchDoc{{Seq: 2, TS: 50, Kind: "message", Text: "payment provider docs"}}, nil, 4, 400); err != nil {
		t.Fatal(err)
	}
	if behind, _ := s.SearchBehind(); len(behind) != 0 {
		t.Fatalf("still behind: %v", behind)
	}
	if seq, off, _ := s.SearchProgress("s1"); seq != 9 || off != 900 {
		t.Fatalf("progress: %d %d", seq, off)
	}
	hits := func(q SearchQuery) []SearchHit {
		t.Helper()
		h, err := s.Search(context.Background(), q)
		if err != nil {
			t.Fatalf("%+v: %v", q, err)
		}
		return h
	}
	if h := hits(SearchQuery{Text: "payment"}); len(h) != 2 {
		t.Fatalf("payment: %+v", h)
	}
	h := hits(SearchQuery{Text: "pay gate", ProjectID: "p"})
	if len(h) != 1 || h[0].SessionID != "s1" || h[0].Workspace != "p/feat" || h[0].Seq != 3 || h[0].Kind != "prompt" {
		t.Fatalf("prefix in p: %+v", h)
	}
	if got := []rune(h[0].Snippet); len(h[0].Highlights) != 2 || string(got[h[0].Highlights[1].From:h[0].Highlights[1].To]) != "gateway" {
		t.Fatalf("highlights: %q %+v", h[0].Snippet, h[0].Highlights)
	}
	// accents fold (ö → o), words match by their start, the snippet is one line
	h = hits(SearchQuery{Text: "Grö puff"})
	if len(h) != 1 || h[0].Seq != 5 || containsRune(h[0].Snippet, '\n') || containsRune(h[0].Snippet, '\x02') {
		t.Fatalf("umlauts, one line: %+v", h)
	}
	if h := hits(SearchQuery{Text: "angepaßt angepasst"}); len(h) != 0 {
		t.Fatalf("all words must occur: %+v", h)
	}
	if h := hits(SearchQuery{Text: "GROSSE angepasst"}); len(h) != 0 {
		t.Fatalf("ß is not ss for the tokenizer, so this finds nothing: %+v", h)
	}
	if h := hits(SearchQuery{Text: "Puffer grösse"}); len(h) != 0 {
		t.Fatalf("ö folds to o, but grösse is not größe: %+v", h)
	}
	if h := hits(SearchQuery{Text: "grosze"}); len(h) != 0 {
		t.Fatal("nonsense matched")
	}
	if h := hits(SearchQuery{Text: "GRÖSSE"}); len(h) != 0 {
		t.Fatal("ss matched ß")
	}
	if h := hits(SearchQuery{Text: "große"}); len(h) != 1 {
		t.Fatalf("case and accent: %+v", h)
	}
	if h := hits(SearchQuery{Text: "puffer", SessionID: "s2"}); len(h) != 0 {
		t.Fatalf("session filter: %+v", h)
	}
	if h := hits(SearchQuery{Text: "marks"}); len(h) != 1 {
		t.Fatalf("text around stripped marks: %+v", h)
	}
	for _, odd := range []string{`"unclosed`, "a OR", "NEAR(", "x*", `"" ""x`, "col:x"} {
		if _, err := s.Search(context.Background(), SearchQuery{Text: odd}); err != nil {
			t.Errorf("%q: %v", odd, err)
		}
	}
	if _, err := s.Search(context.Background(), SearchQuery{Text: " -- "}); err != ErrEmptyQuery {
		t.Fatalf("empty: %v", err)
	}
	if err := s.ResetSearch(); err != nil {
		t.Fatal(err)
	}
	if behind, _ := s.SearchBehind(); len(behind) != 2 {
		t.Fatalf("after reset: %v", behind)
	}
}

func containsRune(s string, r rune) bool {
	for _, c := range s {
		if c == r {
			return true
		}
	}
	return false
}

// FuzzSearchQuery: whatever a person types, a search either runs or says
// it has no words; FTS5 never sees syntax it could fail on.
func FuzzSearchQuery(f *testing.F) {
	s, err := Open(filepath.Join(f.TempDir(), "s.db"))
	if err != nil {
		f.Fatal(err)
	}
	defer s.Close()
	for _, seed := range []string{"payment gateway", `"retry logic" x`, `say "hi`, "a OR b", "NEAR(a b)", "col:x", `""`, "-x", "x*", "^foo", "größe", "\x00", `"a""b"`} {
		f.Add(seed)
	}
	// an index with text, so snippets and highlights are cut too
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/w',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s','w','claude','subscription','sulky','stopped',1,1)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			f.Fatal(err)
		}
	}
	if err := s.AddSearchDocs("s", []SearchDoc{
		{Seq: 1, Kind: "message", Text: "payment gateway retry logic größe 日本語のテキスト 🙂 emoji"},
		{Seq: 2, Kind: "prompt", Text: "col:x NEAR or AND not \"quoted\" a-b c*d"},
	}, nil, 2, 1); err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, text string) {
		hits, err := s.Search(context.Background(), SearchQuery{Text: text})
		if err != nil && err != ErrEmptyQuery {
			t.Fatalf("%q (%s): %v", text, FTSQuery(text), err)
		}
		for _, h := range hits {
			n := len([]rune(h.Snippet))
			for _, r := range h.Highlights {
				if r.From < 0 || r.To > n || r.From >= r.To {
					t.Fatalf("highlight %+v outside %q", r, h.Snippet)
				}
			}
		}
	})
}

// StateSpans: each change lasts until the next, the last until the
// session's end or the window's; the live row adds a newer status; spans
// are clipped to the window; stopped time is none.
func TestStateSpans(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','a','worktree','/a',1),('w2','p','b','worktree','/b',1),('w3','p','c','worktree','/c',1)`,
		// s1 ended at 500; s2 still runs, its row newer than its history
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at,ended_at) VALUES('s1','w1','claude','subscription','sulky','stopped',500,1,500)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s2','w2','claude','subscription','sulky','stalled',700,1)`,
		// s3 died in an error at 400 and was reclaimed at 800
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s3','w3','claude','subscription','sulky','awaiting_input',900,1)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s.AddSearchDocs("s1", nil, []StateChange{{1, 100, "running"}, {5, 300, "awaiting_input"}, {9, 500, "stopped"}, {9, 500, "ended"}}, 9, 1)
	s.AddSearchDocs("s3", nil, []StateChange{{1, 100, "running"}, {4, 400, "error"}, {4, 400, "ended"}, {6, 800, "running"}, {8, 900, "awaiting_input"}}, 8, 1)
	s.AddSearchDocs("s2", nil, []StateChange{{1, 50, "running"}, {3, 600, "needs_approval"}}, 3, 1)
	got, err := s.StateSpans("p", 200, 1000)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]StateSpan{
		"w1": {{"s1", "running", 200, 300}, {"s1", "awaiting_input", 300, 500}},
		"w2": {{"s2", "running", 200, 600}, {"s2", "needs_approval", 600, 700}, {"s2", "stalled", 700, 1000}},
		"w3": {{"s3", "running", 200, 400}, {"s3", "running", 800, 900}, {"s3", "awaiting_input", 900, 1000}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("spans\n got %v\nwant %v", got, want)
	}
	if got, _ := s.StateSpans("p", 600, 650); len(got["w1"]) != 0 || len(got["w2"]) != 1 || len(got["w3"]) != 0 {
		t.Fatalf("after s1 ended: %v", got)
	}
}
