package store

import (
	"database/sql"
	"errors"
	"time"
)

// Turn is one finished turn of a session (or a run its agent started
// itself), derived from events.jsonl by the index pass: when it ended and
// began (unix ms), the context and cost the agent reported after it, and
// the tool calls and edited files it made.
type Turn struct {
	Seq          int64   `json:"seq"`
	TS           int64   `json:"ts"`
	StartedAt    int64   `json:"started_at,omitempty"`
	StartSeq     int64   `json:"start_seq,omitempty"` // the envelope that began it (0 in rows recorded before it was)
	ContextUsed  int64   `json:"context_used,omitempty"`
	ContextSize  int64   `json:"context_size,omitempty"`
	Cost         float64 `json:"cost,omitempty"`
	CostCurrency string  `json:"cost_currency,omitempty"`
	Files        int     `json:"files,omitempty"`
	Tools        int     `json:"tools,omitempty"`
	// Tokens the turn spent, as the prompt's answer reported them (0:
	// none; runs the agent started itself report none).
	InputTokens      int64 `json:"input_tokens,omitempty"`
	OutputTokens     int64 `json:"output_tokens,omitempty"`
	CacheReadTokens  int64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int64 `json:"cache_write_tokens,omitempty"`
	// OutputTokens include the thinking for every harness; ThoughtTokens
	// are the part of it the agent reported as thinking (0: none
	// reported). Turns recorded before the column hold 0, and their
	// OutputTokens lack thinking an agent counted apart.
	ThoughtTokens int64 `json:"thought_tokens,omitempty"`
	// Shared: the turn's end snapshot was taken while another workspace
	// with a live session worked in the same folder, so the turn's diff
	// may hold that agent's edits too.
	Shared bool `json:"shared,omitempty"`
}

// AddTurns records finished turns of a session (again: a pass that is
// repeated writes the same rows). report, if set, is a context report
// that came after the last turn already recorded: it updates that turn.
func (s *Store) AddTurns(sessionID string, turns []Turn, report *Turn) error {
	if len(turns) == 0 && report == nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if report != nil {
		if _, err := tx.Exec(`UPDATE session_turn SET context_used=?, context_size=?, cost=?, cost_currency=?
			WHERE session_id=? AND seq=(SELECT MAX(seq) FROM session_turn WHERE session_id=?)`,
			report.ContextUsed, report.ContextSize, report.Cost, report.CostCurrency, sessionID, sessionID); err != nil {
			return err
		}
	}
	for _, t := range turns {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO session_turn(session_id, seq, ts, started_at, start_seq, context_used, context_size, cost, cost_currency, files, tools,
			input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, thought_tokens)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, sessionID, t.Seq, t.TS, t.StartedAt, t.StartSeq, t.ContextUsed, t.ContextSize, t.Cost, t.CostCurrency, t.Files, t.Tools,
			t.InputTokens, t.OutputTokens, t.CacheReadTokens, t.CacheWriteTokens, t.ThoughtTokens); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// turnsQuery is the statement Turns runs, a constant so the query-plan
// test explains exactly what the method executes. Its EXISTS subquery over
// snapshot is served by migration 042's snapshot_session_kind_seq index.
const turnsQuery = `SELECT seq, ts, started_at, start_seq, context_used, context_size, cost, cost_currency, files, tools,
	input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, thought_tokens,
	EXISTS(SELECT 1 FROM snapshot sn WHERE sn.session_id = t.session_id AND sn.kind = 'end' AND sn.seq = t.seq AND sn.shared = 1)
	FROM session_turn t WHERE session_id=? ORDER BY seq`

// Turns lists a session's finished turns, the oldest first.
func (s *Store) Turns(sessionID string) ([]Turn, error) {
	rows, err := s.db.Query(turnsQuery, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Turn{}
	for rows.Next() {
		var t Turn
		if err := rows.Scan(&t.Seq, &t.TS, &t.StartedAt, &t.StartSeq, &t.ContextUsed, &t.ContextSize, &t.Cost, &t.CostCurrency, &t.Files, &t.Tools,
			&t.InputTokens, &t.OutputTokens, &t.CacheReadTokens, &t.CacheWriteTokens, &t.ThoughtTokens, &t.Shared); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TurnCount is the number of turns that ended in a workspace since a time.
type TurnCount struct {
	WorkspaceID string
	Turns       int
	Files       int
}

// TurnsSince counts the turns that ended at or after since (unix ms), per
// workspace.
func (s *Store) TurnsSince(since int64) ([]TurnCount, error) {
	rows, err := s.db.Query(`SELECT s.workspace_id, COUNT(*), COALESCE(SUM(t.files),0) FROM session_turn t JOIN session s ON s.id = t.session_id
		WHERE t.ts >= ? GROUP BY 1 ORDER BY 1`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TurnCount
	for rows.Next() {
		var c TurnCount
		if err := rows.Scan(&c.WorkspaceID, &c.Turns, &c.Files); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// PolicyAnswersSince counts the approvals a policy answered at or after
// since (unix ms), per workspace.
func (s *Store) PolicyAnswersSince(since int64) (map[string]int, error) {
	rows, err := s.db.Query(`SELECT s.workspace_id, COUNT(*) FROM approval a JOIN session s ON s.id = a.session_id
		WHERE a.decided_by='policy' AND a.decided_at >= ? GROUP BY 1`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var ws string
		var n int
		if err := rows.Scan(&ws, &n); err != nil {
			return nil, err
		}
		out[ws] = n
	}
	return out, rows.Err()
}

// InboxHold is an inbox entry a person put aside: snoozed until an event
// or a time, or acknowledged until new activity. Since is the entry's
// since when it was put aside; a newer one is new activity and ends the
// hold.
type InboxHold struct {
	Entry     string `json:"entry"`
	Kind      string `json:"kind"` // snooze | acknowledge
	Since     int64  `json:"since"`
	UntilKind string `json:"until_kind,omitempty"` // reset | checks | session | time
	UntilRef  string `json:"until_ref,omitempty"`  // the session waited for
	UntilAt   int64  `json:"until_at,omitempty"`   // unix seconds
	CreatedAt int64  `json:"created_at"`
}

// Hold kinds.
const (
	HoldSnooze      = "snooze"
	HoldAcknowledge = "acknowledge"
)

// SetInboxHold puts an entry aside, replacing what held it before.
func (s *Store) SetInboxHold(h InboxHold) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO inbox_hold(entry, kind, since, until_kind, until_ref, until_at, created_at) VALUES(?,?,?,?,?,?,?)`,
		h.Entry, h.Kind, h.Since, h.UntilKind, h.UntilRef, h.UntilAt, now())
	return err
}

// InboxHolds returns every hold by entry.
func (s *Store) InboxHolds() (map[string]InboxHold, error) {
	rows, err := s.db.Query(`SELECT entry, kind, since, until_kind, until_ref, until_at, created_at FROM inbox_hold`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]InboxHold{}
	for rows.Next() {
		var h InboxHold
		if err := rows.Scan(&h.Entry, &h.Kind, &h.Since, &h.UntilKind, &h.UntilRef, &h.UntilAt, &h.CreatedAt); err != nil {
			return nil, err
		}
		out[h.Entry] = h
	}
	return out, rows.Err()
}

// PRChange is a pull request opened, or whose state last changed, at or
// after a time.
type PRChange struct {
	WorkspaceID string
	RepoID      string
	Number      int
	URL         string
	State       string
	Since       int64 // unix ms: its state or checks last changed
	OpenedAt    int64 // unix ms: sulky opened or found it
}

// PRsSince lists pull requests opened, or whose state or checks last
// changed, at or after since (unix ms).
func (s *Store) PRsSince(since int64) ([]PRChange, error) {
	rows, err := s.db.Query(`SELECT workspace_id, repo_id, pr_number, COALESCE(pr_url,''), COALESCE(pr_state,''), COALESCE(pr_since,0), COALESCE(pr_opened_at,0)
		FROM workspace_repo WHERE pr_number > 0 AND (pr_since >= ?1 OR pr_opened_at >= ?1) ORDER BY pr_since`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PRChange
	for rows.Next() {
		var c PRChange
		if err := rows.Scan(&c.WorkspaceID, &c.RepoID, &c.Number, &c.URL, &c.State, &c.Since, &c.OpenedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetPRChecks records the checks of pull request number (pending,
// success, failure, none) and whether it can be merged (nil: the forge
// does not know right now, which keeps what it said before); pr_since
// moves when either changes. Another pull request recorded meanwhile is
// left alone. It reports whether anything changed.
func (s *Store) SetPRChecks(wsID, repoID string, number int, checks string, mergeable *bool) (bool, error) {
	var m any
	if mergeable != nil {
		m = *mergeable
	}
	res, err := s.db.Exec(`UPDATE workspace_repo SET pr_checks=?1, pr_mergeable=COALESCE(?2, pr_mergeable), pr_since=?3
		WHERE workspace_id=?4 AND repo_id=?5 AND pr_number=?6 AND (COALESCE(pr_checks,'') IS NOT ?1 OR (?2 IS NOT NULL AND pr_mergeable IS NOT ?2))`,
		checks, m, now(), wsID, repoID, number)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// UpdatePRState records a new state of pull request number, unless
// another one was recorded meanwhile; it reports whether it did.
func (s *Store) UpdatePRState(wsID, repoID string, number int, state string) (bool, error) {
	res, err := s.db.Exec(`UPDATE workspace_repo SET pr_state=?1, pr_since=?2
		WHERE workspace_id=?3 AND repo_id=?4 AND pr_number=?5 AND COALESCE(pr_state,'') IS NOT ?1`, state, now(), wsID, repoID, number)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DropInboxHoldIf ends this hold, not one set again meanwhile; false if
// it is gone or was replaced.
func (s *Store) DropInboxHoldIf(h InboxHold) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM inbox_hold WHERE entry=? AND kind=? AND since=? AND created_at=?`, h.Entry, h.Kind, h.Since, h.CreatedAt)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// PassState is where the index pass last stopped in a session's log: the
// fold's status there and whether the agent marks the end of its runs
// (attention.TranscriptBuilder.Seed), and the agent's own ACP session
// there (empty: not known yet).
type PassState struct {
	ClosesRuns bool
	Status     string
	Root       string
}

// IndexPassState returns it (zero: the pass starts at the log's start).
func (s *Store) IndexPassState(sessionID string) (PassState, error) {
	var p PassState
	err := s.db.QueryRow(`SELECT closes_runs, status, root FROM session_turn_state WHERE session_id=?`, sessionID).Scan(&p.ClosesRuns, &p.Status, &p.Root)
	if errors.Is(err, sql.ErrNoRows) {
		return PassState{}, nil
	}
	return p, err
}

// SetIndexPassState records it.
func (s *Store) SetIndexPassState(sessionID string, p PassState) error {
	_, err := s.db.Exec(`INSERT INTO session_turn_state(session_id, closes_runs, status, root) VALUES(?,?,?,?)
		ON CONFLICT(session_id) DO UPDATE SET closes_runs=excluded.closes_runs, status=excluded.status, root=excluded.root`, sessionID, p.ClosesRuns, p.Status, p.Root)
	return err
}

// TurnTokens are the tokens of a group of turns, as the prompts' answers
// reported them.
type TurnTokens struct {
	Turns            int   `json:"turns"`
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
	// ThoughtTokens are the part of OutputTokens the agents reported as
	// thinking; not an addition to the totals above.
	ThoughtTokens int64 `json:"thought_tokens"`
}

// TurnSpeed is what the turns of a group measured of the model's speed
// and the context it filled.
//
// GenTokens and GenMS cover the turns that generated without a tool call
// in between (tools = 0, tool calls of the turn), that reported output
// tokens and whose start is known (started_at > 0 and ts > started_at):
// GenTokens is their output tokens (thinking included), GenMS the
// time they ran (ts - started_at) in milliseconds. A turn with tool calls
// would count the tools' run time as generating time. Throughput is
// GenTokens / GenMS * 1000 tokens a second. It includes the time to the
// first token, so a short sum is mostly latency: clients show it from
// GenMS >= 10000 (ten seconds; a handful of short answers is not a
// measurement) and otherwise show none.
//
// ContextPeak is the largest context the agent reported after one of the
// turns, ContextSize the window it reported with that report (both 0:
// none reported).
type TurnSpeed struct {
	GenTokens   int64 `json:"gen_tokens"`
	GenMS       int64 `json:"gen_ms"`
	ContextPeak int64 `json:"context_peak"`
	ContextSize int64 `json:"context_size"`
}

// UsageModel sums the turns of one model on one account: a turn counts
// for the model its session last reported (empty: none reported) and for
// the harness and billing mode of that session, so one model name served
// by two accounts makes two rows.
type UsageModel struct {
	Model    string `json:"model"`
	Harness  string `json:"harness"`
	AuthMode string `json:"auth_mode"` // subscription | api_key | provider
	TurnTokens
	TurnSpeed
}

// UsageWorkspace sums the turns of one workspace (also an archived one).
// TurnSeconds is the time its turns ran, of the turns whose start is
// known.
type UsageWorkspace struct {
	Workspace   string `json:"workspace"` // ref
	WorkspaceID string `json:"workspace_id"`
	TurnTokens
	TurnSeconds int64 `json:"turn_seconds"`
}

// UsageDay sums the turns that ended on one day (YYYY-MM-DD), a UTC day
// or a local one (see UsageByDay).
type UsageDay struct {
	Day string `json:"day"`
	TurnTokens
}

const turnTokenSums = `COUNT(*), COALESCE(SUM(t.input_tokens),0), COALESCE(SUM(t.output_tokens),0), COALESCE(SUM(t.cache_read_tokens),0), COALESCE(SUM(t.cache_write_tokens),0), COALESCE(SUM(t.thought_tokens),0)`

// turnSpeedSums fill TurnSpeed (see there for the turns that count). The
// bare t.context_size comes from the row that has the largest
// context_used: SQLite does that when a query holds a single MAX.
const turnSpeedSums = `COALESCE(SUM(CASE WHEN ` + generated + ` THEN t.output_tokens END),0),
		COALESCE(SUM(CASE WHEN ` + generated + ` THEN t.ts - t.started_at END),0), COALESCE(MAX(t.context_used),0), t.context_size`

const generated = `t.tools = 0 AND t.started_at > 0 AND t.ts > t.started_at AND t.output_tokens > 0`

// inProject limits a query joined with workspace w to the project ?1; an
// empty ?1 limits nothing (every project, archived workspaces included).
const inProject = `(?1 = '' OR w.project_id = ?1)`

// UsageAccount limits the usage sums to one account, so a person who
// looks at one subscription or API key sees only what it spent. Harness
// and AuthMode each match the session's; an empty field matches every
// value, so the zero value limits nothing.
type UsageAccount struct {
	Harness  string
	AuthMode string
}

// ofAccount limits a query joined with session s to the account ?3/?4
// (see UsageAccount).
const ofAccount = `(?3 = '' OR s.harness = ?3) AND (?4 = '' OR s.auth_mode = ?4)`

// projectTurns are the turns of project ?1 ("": of every project) and
// account ?3/?4 that ended since ?2.
const projectTurns = `FROM session_turn t JOIN session s ON s.id = t.session_id JOIN workspace w ON w.id = s.workspace_id
		WHERE ` + inProject + ` AND ` + ofAccount + ` AND t.ts>=?2`

// UsageByModel sums a project's turns ("": every project's) of acct that
// ended since since (unix ms) per model and account (harness and billing
// mode), the most tokens first.
func (s *Store) UsageByModel(projectID string, since int64, acct UsageAccount) ([]UsageModel, error) {
	rows, err := s.db.Query(`SELECT COALESCE(s.model_name,''), s.harness, s.auth_mode, `+turnTokenSums+`, `+turnSpeedSums+` `+projectTurns+`
		GROUP BY 1,2,3 ORDER BY SUM(t.input_tokens+t.output_tokens+t.cache_read_tokens+t.cache_write_tokens) DESC, 1,2,3`, projectID, since, acct.Harness, acct.AuthMode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UsageModel{}
	for rows.Next() {
		var u UsageModel
		if err := rows.Scan(&u.Model, &u.Harness, &u.AuthMode, &u.Turns, &u.InputTokens, &u.OutputTokens, &u.CacheReadTokens, &u.CacheWriteTokens, &u.ThoughtTokens,
			&u.GenTokens, &u.GenMS, &u.ContextPeak, &u.ContextSize); err != nil {
			return nil, err
		}
		if u.ContextPeak == 0 {
			u.ContextSize = 0
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UsageByWorkspace sums a project's turns ("": every project's) of acct
// that ended since since (unix ms) per workspace, the most tokens first.
func (s *Store) UsageByWorkspace(projectID string, since int64, acct UsageAccount) ([]UsageWorkspace, error) {
	rows, err := s.db.Query(`SELECT w.id, w.project_id || '/' || w.name, `+turnTokenSums+`,
		COALESCE(SUM(CASE WHEN t.started_at > 0 AND t.ts > t.started_at THEN t.ts - t.started_at ELSE 0 END),0)/1000 `+projectTurns+`
		GROUP BY w.id ORDER BY SUM(t.input_tokens+t.output_tokens+t.cache_read_tokens+t.cache_write_tokens) DESC, 2`, projectID, since, acct.Harness, acct.AuthMode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UsageWorkspace{}
	for rows.Next() {
		var u UsageWorkspace
		if err := rows.Scan(&u.WorkspaceID, &u.Workspace, &u.Turns, &u.InputTokens, &u.OutputTokens, &u.CacheReadTokens, &u.CacheWriteTokens, &u.ThoughtTokens, &u.TurnSeconds); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UsageByDay sums a project's turns ("": every project's) of acct per
// day of loc (nil: UTC), one entry for each day from the day of from to
// the day of to, the oldest first, days without turns included. A local
// day runs from one midnight to the next, so a day on which the clocks
// change has 23 or 25 hours.
//
// SQLite knows no time zones, so the query sums per quarter hour and Go
// adds the quarters up per day: every zone's offset is a whole number of
// quarter hours, so no quarter straddles two local days.
func (s *Store) UsageByDay(projectID string, from, to time.Time, loc *time.Location, acct UsageAccount) ([]UsageDay, error) {
	if loc == nil {
		loc = time.UTC
	}
	midnight := func(t time.Time) time.Time {
		y, m, d := t.In(loc).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, loc)
	}
	from, to = midnight(from), midnight(to)
	end := time.Date(to.Year(), to.Month(), to.Day()+1, 0, 0, 0, 0, loc)
	const quarter = int64(15 * time.Minute / time.Millisecond)
	rows, err := s.db.Query(`SELECT t.ts/?6, `+turnTokenSums+` `+projectTurns+` AND t.ts<?5
		GROUP BY 1`, projectID, from.UnixMilli(), acct.Harness, acct.AuthMode, end.UnixMilli(), quarter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byDay := map[string]UsageDay{}
	for rows.Next() {
		var q int64
		var u UsageDay
		if err := rows.Scan(&q, &u.Turns, &u.InputTokens, &u.OutputTokens, &u.CacheReadTokens, &u.CacheWriteTokens, &u.ThoughtTokens); err != nil {
			return nil, err
		}
		day := time.UnixMilli(q * quarter).In(loc).Format(time.DateOnly)
		sum := byDay[day]
		sum.Turns += u.Turns
		sum.InputTokens += u.InputTokens
		sum.OutputTokens += u.OutputTokens
		sum.CacheReadTokens += u.CacheReadTokens
		sum.CacheWriteTokens += u.CacheWriteTokens
		sum.ThoughtTokens += u.ThoughtTokens
		byDay[day] = sum
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []UsageDay{}
	for d := from; !d.After(to); d = time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, loc) {
		day := d.Format(time.DateOnly)
		u := byDay[day]
		u.Day = day
		out = append(out, u)
	}
	return out, nil
}
