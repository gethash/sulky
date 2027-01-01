package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SearchDoc is one transcript entry to index.
type SearchDoc struct {
	Seq  int64
	TS   int64
	Kind string
	Text string
}

// SearchProgress is how far a session's log is indexed: the last seq and
// the byte offset in events.jsonl after it (0, 0: nothing yet).
func (s *Store) SearchProgress(sessionID string) (seq, offset int64, err error) {
	err = s.db.QueryRow(`SELECT seq, byte_offset FROM search_progress WHERE session_id=?`, sessionID).Scan(&seq, &offset)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return seq, offset, err
}

// StateChange is a session entering a status (unix ms).
type StateChange struct {
	Seq   int64
	TS    int64
	State string
}

// AddSearchDocs indexes docs and status changes of a session and moves its
// progress to seq and offset, in one transaction: an interrupted run
// indexes the same part again, never half of it twice. Callers keep
// batches small: the store has one connection, and everyone else waits
// for it.
func (s *Store) AddSearchDocs(sessionID string, docs []SearchDoc, states []StateChange, seq, offset int64) error {
	return s.addSearch(sessionID, docs, states, nil, seq, offset)
}

// AddSearchPass is AddSearchDocs for an index pass that stopped at a point
// at rest: the pass state there (what the next pass seeds its builder with)
// is written in the same transaction as the docs and the progress, so the
// state never describes a later point than the progress says.
func (s *Store) AddSearchPass(sessionID string, docs []SearchDoc, states []StateChange, pass PassState, seq, offset int64) error {
	return s.addSearch(sessionID, docs, states, &pass, seq, offset)
}

func (s *Store) addSearch(sessionID string, docs []SearchDoc, states []StateChange, pass *PassState, seq, offset int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, d := range docs {
		if _, err := tx.Exec(`INSERT INTO search_doc(text, session_id, seq, kind, ts) VALUES(?,?,?,?,?)`,
			stripMarks(d.Text), sessionID, d.Seq, d.Kind, d.TS); err != nil {
			return err
		}
	}
	for _, c := range states {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO session_history(session_id, seq, ts, state) VALUES(?,?,?,?)`, sessionID, c.Seq, c.TS, c.State); err != nil {
			return err
		}
	}
	if pass != nil {
		if _, err := tx.Exec(passStateUpsert, sessionID, pass.ClosesRuns, pass.Status, pass.Root); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO search_progress(session_id, seq, byte_offset) VALUES(?,?,?)
		ON CONFLICT(session_id) DO UPDATE SET seq=excluded.seq, byte_offset=excluded.byte_offset`, sessionID, seq, offset); err != nil {
		return err
	}
	return tx.Commit()
}

// DropSearchSession removes a session's entries and progress, so its log
// is indexed again from the start (it no longer matches the progress).
func (s *Store) DropSearchSession(sessionID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM search_doc WHERE session_id=?`, sessionID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM session_history WHERE session_id=?`, sessionID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM session_turn WHERE session_id=?`, sessionID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM session_turn_state WHERE session_id=?`, sessionID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM search_progress WHERE session_id=?`, sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

// SearchBehind lists the sessions whose log has events not yet indexed.
func (s *Store) SearchBehind() ([]string, error) {
	rows, err := s.db.Query(`SELECT s.id FROM session s LEFT JOIN search_progress p ON p.session_id = s.id
		WHERE s.last_event_seq > COALESCE(p.seq, 0) ORDER BY s.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ResetSearch empties the index and the status history (with the
// progress: progress alone would index everything twice); the daemon
// builds them again from the session logs.
func (s *Store) ResetSearch() error {
	_, err := s.db.Exec(`DELETE FROM search_doc; DELETE FROM session_history; DELETE FROM session_turn; DELETE FROM session_turn_state; DELETE FROM search_progress`)
	return err
}

// SearchQuery filters a full-text search. Text is what the person typed:
// words (all must occur, each also as the start of a longer word) and
// "quoted phrases"; FTS5's own syntax is not passed through (FTSQuery).
type SearchQuery struct {
	Text         string
	ProjectID    string
	WorkspaceRef string // project/name: also archived workspaces of that name
	WorkspaceID  string // one workspace exactly, archived or not
	SessionID    string
	Limit        int
	// Kinds keeps entries of these kinds only (SearchHit.Kind). With Kinds
	// Text may be empty: the newest entries of those kinds.
	Kinds []string
}

// SearchHit is one transcript entry that matches.
type SearchHit struct {
	SessionID   string `json:"session_id"`
	Workspace   string `json:"workspace"` // ref; a name can come back after an archive, so see workspace_id
	WorkspaceID string `json:"workspace_id"`
	Archived    bool   `json:"archived,omitempty"` // the workspace is archived
	ProjectID   string `json:"project_id"`
	Title       string `json:"title,omitempty"` // the session's title, if the agent named it
	Seq         int64  `json:"seq"`             // of the entry: session.transcript/session.events around it
	TS          int64  `json:"ts"`
	Kind        string `json:"kind"` // transcript entry kind: prompt | message | tool_call | tool_failed | subagent | permission | error
	// Turn is the session's turn the entry belongs to, counted from 1 as
	// session.context_history lists the turns (runs the agent started
	// itself included): a prompt hit's "turn 7".
	Turn int `json:"turn,omitempty"`
	// Snippet is the matching part of the entry's text, on one line, with
	// "…" where it is cut; Highlights are the matches in it.
	Snippet    string        `json:"snippet"`
	Highlights []SearchRange `json:"highlights,omitempty"`
}

// SearchRange is a match in a snippet, as offsets in Unicode code points
// (from inclusive, to exclusive): in Swift, index String.unicodeScalars,
// not the String's characters.
type SearchRange struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// Marks around matches in snippet(); they cannot occur in indexed text.
const (
	markOpen  = "\x02"
	markClose = "\x03"
)

func stripMarks(s string) string {
	return strings.NewReplacer(markOpen, "", markClose, "").Replace(s)
}

// ErrEmptyQuery is a search without a word to look for.
var ErrEmptyQuery = errors.New("the search has no words")

// Search finds transcript entries, best matches first. It ranks every
// match but cuts snippets only for the hits it returns, and stops with
// ctx (the store's one connection is shared).
func (s *Store) Search(ctx context.Context, q SearchQuery) ([]SearchHit, error) {
	match := FTSQuery(q.Text)
	if match == "" && len(q.Kinds) == 0 {
		return nil, ErrEmptyQuery
	}
	if q.Limit <= 0 {
		q.Limit = 50
	}
	if match == "" {
		return s.latest(ctx, q)
	}
	from := ` FROM search_doc d JOIN session s ON s.id = d.session_id JOIN workspace w ON w.id = s.workspace_id
		WHERE search_doc MATCH ?`
	args := []any{match}
	f, a := q.filters()
	from += f
	args = append(args, a...)
	rows, err := s.db.QueryContext(ctx, `SELECT d.rowid`+from+` ORDER BY rank, d.ts DESC LIMIT ?`, append(args, q.Limit)...)
	if err != nil {
		return nil, err
	}
	var ids []any
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []SearchHit{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err = s.db.QueryContext(ctx, `SELECT d.session_id, w.project_id || '/' || w.name, w.id, w.archived_at IS NOT NULL, w.project_id,
		COALESCE(s.title,''), d.seq, d.ts, d.kind, (SELECT COUNT(*) FROM session_turn t WHERE t.session_id = d.session_id AND t.seq < d.seq) + 1, snippet(search_doc, 0, '`+markOpen+`', '`+markClose+`', '…', 24)`+from+
		` AND d.rowid IN (?`+strings.Repeat(",?", len(ids)-1)+`) ORDER BY rank, d.ts DESC`, append(args, ids...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h SearchHit
		var raw string
		if err := rows.Scan(&h.SessionID, &h.Workspace, &h.WorkspaceID, &h.Archived, &h.ProjectID, &h.Title, &h.Seq, &h.TS, &h.Kind, &h.Turn, &raw); err != nil {
			return nil, err
		}
		h.Snippet, h.Highlights = highlights(raw)
		out = append(out, h)
	}
	return out, rows.Err()
}

// filters are the conditions of a search besides its words.
func (q SearchQuery) filters() (string, []any) {
	var sql string
	var args []any
	for _, f := range []struct{ col, v string }{{"w.project_id", q.ProjectID}, {"w.project_id || '/' || w.name", q.WorkspaceRef}, {"w.id", q.WorkspaceID}, {"s.id", q.SessionID}} {
		if f.v != "" {
			sql += " AND " + f.col + " = ?"
			args = append(args, f.v)
		}
	}
	if len(q.Kinds) > 0 {
		sql += " AND d.kind IN (?" + strings.Repeat(",?", len(q.Kinds)-1) + ")"
		for _, k := range q.Kinds {
			args = append(args, k)
		}
	}
	return sql, args
}

// latest lists the newest entries of q's kinds, for a search not typed
// yet (the composer's prompt history). The rowids are picked first, with
// the cheap select list: the turn count and the snippet are cut only for
// the rows returned, not for every entry of the index.
func (s *Store) latest(ctx context.Context, q SearchQuery) ([]SearchHit, error) {
	f, args := q.filters()
	rows, err := s.db.QueryContext(ctx, `SELECT d.rowid FROM search_doc d JOIN session s ON s.id = d.session_id JOIN workspace w ON w.id = s.workspace_id WHERE 1`+f+`
		ORDER BY d.ts DESC, d.rowid DESC LIMIT ?`, append(args, q.Limit)...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []SearchHit{}
	if len(ids) == 0 {
		return out, nil
	}
	byID := map[int64]SearchHit{}
	in := make([]any, len(ids))
	for i, id := range ids {
		in[i] = id
	}
	rows, err = s.db.QueryContext(ctx, `SELECT d.rowid, d.session_id, w.project_id || '/' || w.name, w.id, w.archived_at IS NOT NULL, w.project_id,
		COALESCE(s.title,''), d.seq, d.ts, d.kind, (SELECT COUNT(*) FROM session_turn t WHERE t.session_id = d.session_id AND t.seq < d.seq) + 1, substr(d.text, 1, 400)
		FROM search_doc d JOIN session s ON s.id = d.session_id JOIN workspace w ON w.id = s.workspace_id WHERE d.rowid IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, in...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var h SearchHit
		var text string
		if err := rows.Scan(&id, &h.SessionID, &h.Workspace, &h.WorkspaceID, &h.Archived, &h.ProjectID, &h.Title, &h.Seq, &h.TS, &h.Kind, &h.Turn, &text); err != nil {
			rows.Close()
			return nil, err
		}
		h.Snippet, _ = highlights(text)
		if utf8.RuneCountInString(text) >= 400 {
			h.Snippet += "…"
		}
		byID[id] = h
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if h, ok := byID[id]; ok {
			out = append(out, h)
		}
	}
	return out, nil
}

// highlights turns the marks of snippet() into ranges and the text into
// one line.
func highlights(raw string) (string, []SearchRange) {
	var b strings.Builder
	var hs []SearchRange
	n := 0 // code points written
	from := -1
	for _, r := range raw {
		switch string(r) {
		case markOpen:
			from = n
			continue
		case markClose:
			if from >= 0 && n > from {
				hs = append(hs, SearchRange{From: from, To: n})
			}
			from = -1
			continue
		}
		if unicode.IsSpace(r) {
			r = ' '
		}
		b.WriteRune(r)
		n++
	}
	return b.String(), hs
}

// FTSQuery turns what a person typed into an FTS5 query: every word and
// "phrase" quoted (so - : * ( ) and keywords like OR are plain text), all
// required; a word of two letters or more also matches as the start of a
// longer one ("pay" finds "payment"), a phrase only as written. Empty if
// there is nothing to look for.
func FTSQuery(text string) string {
	var terms []string
	// Control characters are no words, and FTS5 reads a NUL as the end of
	// the query.
	rest := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	for {
		rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
		if rest == "" {
			break
		}
		var term string
		word := rest[0] != '"'
		if !word {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				term, rest = rest[1:], "" // an open quote runs to the end
			} else {
				term, rest = rest[1:end+1], rest[end+2:]
			}
		} else {
			end := strings.IndexFunc(rest, func(r rune) bool { return r == '"' || unicode.IsSpace(r) })
			if end < 0 {
				end = len(rest)
			}
			term, rest = rest[:end], rest[end:]
		}
		term = strings.TrimSpace(term)
		if !hasWordChar(term) {
			continue // only punctuation: FTS5 would find nothing, or fail
		}
		q := `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
		if word && utf8.RuneCountInString(term) > 1 { // one letter as a prefix matches nearly everything
			q += "*"
		}
		terms = append(terms, q)
	}
	return strings.Join(terms, " ")
}

func hasWordChar(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}

// HasWorkspaceRef reports whether a workspace, active or archived, has
// the ref project/name.
func (s *Store) HasWorkspaceRef(ref string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM workspace WHERE project_id || '/' || name = ?`, ref).Scan(&n)
	return n > 0, err
}

// StateSpan is a session's time in one status, From to To (unix ms).
type StateSpan struct {
	Session string `json:"session"`
	State   string `json:"state"`
	From    int64  `json:"from"`
	To      int64  `json:"to"`
}

// StateSpans are the status spans of a project's sessions that overlap
// [from, to), by workspace id, clipped to the window. A span ends at the
// next change; the last one at to. After a process ended (the history's
// "ended", or the session row's end where the history has none yet)
// there is no span until the next start: a stopped session or one that
// died in an error spends no time. The live session's current status
// (overlays like stalled included) comes from the session row when it is
// newer than the history, which follows turns. Only the window and the
// last change before it are read.
func (s *Store) StateSpans(projectID string, from, to int64) (map[string][]StateSpan, error) {
	rows, err := s.db.Query(`SELECT s.id, s.workspace_id, COALESCE(s.ended_at,0), s.state, s.state_since, COALESCE(h.ts,0), COALESCE(h.state,'')
		FROM session s JOIN workspace w ON w.id = s.workspace_id
		LEFT JOIN session_history h ON h.session_id = s.id AND h.ts < ?1
			AND (h.ts >= ?2 OR h.seq >= (SELECT MAX(x.seq) FROM session_history x WHERE x.session_id = s.id AND x.ts < ?2))
		WHERE w.project_id = ?3 AND (s.ended_at IS NULL OR s.ended_at > ?2)
		ORDER BY s.id, h.ts, h.seq, h.state = 'ended'`, to, from, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type sess struct {
		ws      string
		ended   int64
		state   string
		since   int64
		changes []StateChange
	}
	var order []string
	byID := map[string]*sess{}
	for rows.Next() {
		var id string
		var x sess
		var c StateChange
		if err := rows.Scan(&id, &x.ws, &x.ended, &x.state, &x.since, &c.TS, &c.State); err != nil {
			return nil, err
		}
		cur, ok := byID[id]
		if !ok {
			cur = &x
			byID[id] = cur
			order = append(order, id)
		}
		if c.State != "" {
			cur.changes = append(cur.changes, c)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[string][]StateSpan{}
	for _, id := range order {
		x := byID[id]
		changes := x.changes
		n := len(changes)
		switch {
		case x.ended == 0 && x.since < to && (n == 0 || x.since > changes[n-1].TS):
			changes = append(changes, StateChange{TS: x.since, State: x.state}) // live, newer than the history
		case x.ended > 0 && (n == 0 || changes[n-1].State != "ended"):
			changes = append(changes, StateChange{TS: x.ended, State: "ended"}) // the history is behind
		}
		for i, c := range changes {
			end := to
			if i+1 < len(changes) {
				end = changes[i+1].TS
			}
			f, t := max(c.TS, from), min(end, to)
			if t <= f || c.State == "stopped" || c.State == "ended" {
				continue
			}
			out[x.ws] = append(out[x.ws], StateSpan{Session: id, State: c.State, From: f, To: t})
		}
	}
	return out, nil
}
