package store

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// PlanWindow is one window of a subscription's plan limits as a harness
// last reported it (Claude: five_hour, seven_day, …): how much of it is
// used and when it resets. An account can have several limits, each with
// its windows: Codex' main limit and its model-specific ones, Antigravity's
// model groups, Claude's weeks for Opus and Sonnet.
type PlanWindow struct {
	Harness string `json:"harness"`
	// Limit names the limit the window belongs to: "" for the account's
	// main one (the only one before limits had ids), else the harness's
	// id for it (Codex' limitId, Antigravity's group, Claude's "opus").
	Limit string `json:"limit,omitempty"`
	// LimitName is the limit's name for people ("Gemini Models", "Opus").
	LimitName string `json:"limit_name,omitempty"`
	// LimitPos is the limit's place in the harness's own order (0 first),
	// for clients to list limits as the harness does.
	LimitPos int    `json:"limit_pos,omitempty"`
	Window   string `json:"window"`
	// WindowSecs is the window's length (five_hour: 18000); 0: unknown.
	WindowSecs int64  `json:"window_secs,omitempty"`
	Status     string `json:"status"` // allowed | allowed_warning | rejected
	// Utilization as the harness reports it; nil when it reported none
	// (Claude leaves it out while a window is far from its limit).
	Utilization   *float64 `json:"utilization,omitempty"`
	ResetsAt      int64    `json:"resets_at,omitempty"` // unix seconds
	OverageStatus string   `json:"overage_status,omitempty"`
	UsingOverage  bool     `json:"using_overage,omitempty"`
	Surpassed     float64  `json:"surpassed_threshold,omitempty"`
	TS            int64    `json:"updated_at"` // when it was reported (unix ms)
	SessionID     string   `json:"session_id"`
	// Readings of the current window, oldest first, for its pace: every
	// report with a utilization whose reset lies within readingSlack of
	// this one's (a later window resets hours or days later).
	Readings []PlanReading `json:"readings,omitempty"`
}

// PlanWindowRef names one window of an account: its limit and window.
type PlanWindowRef struct {
	Limit  string `json:"limit,omitempty"`
	Window string `json:"window"`
}

// PlanReading is one report of a window's utilization.
type PlanReading struct {
	TS          int64   `json:"ts"` // unix ms
	Utilization float64 `json:"utilization"`
}

// WindowLength is the length in seconds of a window sulky knows by name
// (five_hour, one_day, seven_day and Claude's weeks per model); 0 for the
// rest.
func WindowLength(window string) int64 {
	switch {
	case window == "five_hour":
		return 5 * 3600
	case window == "one_day":
		return 24 * 3600
	case window == "seven_day" || strings.HasPrefix(window, "seven_day_"):
		return 7 * 24 * 3600
	}
	return 0
}

// readingSlack is how far apart two reports' reset times may be and still
// describe the same window; the harness rounds them, a window lasts hours.
const readingSlack = 10 * 60

// readingsKept is how long readings stay: longer than the longest window
// (seven days).
const readingsKept = 8 * 24 * time.Hour

// setPlanWindows records reports of a session's harness; an older report
// (a log folded again) never replaces a newer one.
func setPlanWindows(tx *sql.Tx, sessionID string, ws []PlanWindow) error {
	if len(ws) == 0 {
		return nil
	}
	var harness string
	switch err := tx.QueryRow(`SELECT harness FROM session WHERE id=?`, sessionID).Scan(&harness); {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	return writePlanWindows(tx, harness, sessionID, ws)
}

// limitResets fills in when a rate-limited session's limit ends, when
// its error gave no time (Codex, Antigravity): the earliest end of a
// window of its harness that is used up, by the rule Binding puts first.
// The fold cannot know it, the plan windows the daemon reads can; a
// session whose error named a time keeps it. scope narrows the sessions
// ("id=?" or "harness=?").
const limitResets = `UPDATE session SET rate_limit_resets_at = (
		SELECT MIN(w.resets_at) FROM plan_window w WHERE w.harness=session.harness
			AND (w.status='rejected' OR w.utilization>=1) AND w.resets_at>?1)
	WHERE state='rate_limited' AND rate_limit_resets_at IS NULL AND %s AND EXISTS (
		SELECT 1 FROM plan_window w WHERE w.harness=session.harness
			AND (w.status='rejected' OR w.utilization>=1) AND w.resets_at>?1)`

func fillLimitResets(tx *sql.Tx, scope string, arg any) (int64, error) {
	res, err := tx.Exec(fmt.Sprintf(limitResets, scope), time.Now().Unix(), arg)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FillLimitResets gives the rate-limited sessions of harness whose error
// named no end the end of its used-up plan window, after the daemon read
// the windows (a limit comes before its windows: they are read when the
// turn ends). It returns how many sessions changed.
func (s *Store) FillLimitResets(harness string) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n, err := fillLimitResets(tx, "harness=?2", harness)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// SetHarnessPlanWindows records plan windows the daemon asked a harness
// for itself (Codex: its app-server), not reported in a session's log;
// they carry no session. The newest report wins as with setPlanWindows.
// An answer is the harness's whole state: a limit or window it no longer
// names (a model group that went away) is removed when the answer is
// newer than it; windows a session reported stay.
func (s *Store) SetHarnessPlanWindows(harness string, ws []PlanWindow) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := writePlanWindows(tx, harness, "", ws); err != nil {
		return err
	}
	if len(ws) > 0 {
		named := map[PlanWindowRef]bool{}
		oldest := ws[0].TS
		for _, w := range ws {
			named[PlanWindowRef{Limit: w.Limit, Window: w.Window}] = true
			oldest = min(oldest, w.TS)
		}
		rows, err := tx.Query(`SELECT limit_id, window FROM plan_window WHERE harness=? AND session_id='' AND ts < ?`, harness, oldest)
		if err != nil {
			return err
		}
		var gone []PlanWindowRef
		for rows.Next() {
			var r PlanWindowRef
			if err := rows.Scan(&r.Limit, &r.Window); err != nil {
				rows.Close()
				return err
			}
			if !named[r] {
				gone = append(gone, r)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, r := range gone {
			if _, err := tx.Exec(`DELETE FROM plan_window WHERE harness=? AND limit_id=? AND window=? AND session_id=''`, harness, r.Limit, r.Window); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func writePlanWindows(tx *sql.Tx, harness, sessionID string, ws []PlanWindow) error {
	// A limit's position is where it first appears in ws. A report of one
	// limit alone (a session naming a single window) says nothing of the
	// order and leaves stored positions as they are.
	var limits []string
	for _, w := range ws {
		if !slices.Contains(limits, w.Limit) {
			limits = append(limits, w.Limit)
		}
	}
	for _, w := range ws {
		pos := slices.Index(limits, w.Limit)
		keepPos := len(limits) < 2
		secs := w.WindowSecs
		if secs == 0 {
			secs = WindowLength(w.Window)
		}
		if _, err := tx.Exec(`INSERT INTO plan_window(harness, limit_id, window, limit_name, limit_pos, window_secs, status, utilization, resets_at, overage_status, using_overage, surpassed, ts, session_id)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(harness, limit_id, window) DO UPDATE SET limit_name=excluded.limit_name,
				limit_pos=CASE WHEN ? THEN plan_window.limit_pos ELSE excluded.limit_pos END, window_secs=excluded.window_secs,
				status=excluded.status, utilization=excluded.utilization, resets_at=excluded.resets_at,
				overage_status=excluded.overage_status, using_overage=excluded.using_overage, surpassed=excluded.surpassed, ts=excluded.ts, session_id=excluded.session_id
			WHERE excluded.ts >= plan_window.ts`,
			harness, w.Limit, w.Window, w.LimitName, pos, secs, w.Status, utilizationDB(w.Utilization), w.ResetsAt, w.OverageStatus, w.UsingOverage, w.Surpassed, w.TS, sessionID, keepPos); err != nil {
			return err
		}
		if w.Utilization == nil {
			continue
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO plan_reading(harness, limit_id, window, ts, utilization, resets_at, session_id) VALUES(?, ?, ?, ?, ?, ?, ?)`,
			harness, w.Limit, w.Window, w.TS, *w.Utilization, w.ResetsAt, sessionID); err != nil {
			return err
		}
	}
	if len(ws) > 0 {
		if _, err := tx.Exec(`DELETE FROM plan_reading WHERE ts < ?`, time.Now().Add(-readingsKept).UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// PlanWindows lists every harness's plan windows, by harness, limit (the
// main one first, then as the harness reported them) and window.
func (s *Store) PlanWindows() ([]PlanWindow, error) {
	rows, err := s.db.Query(`SELECT harness, limit_id, limit_name, limit_pos, window, window_secs, status, utilization, resets_at, overage_status, using_overage, surpassed, ts, session_id
		FROM plan_window ORDER BY harness, limit_id <> '', limit_pos, limit_id, window`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlanWindow{}
	for rows.Next() {
		var w PlanWindow
		var util float64
		if err := rows.Scan(&w.Harness, &w.Limit, &w.LimitName, &w.LimitPos, &w.Window, &w.WindowSecs, &w.Status, &util, &w.ResetsAt, &w.OverageStatus, &w.UsingOverage, &w.Surpassed, &w.TS, &w.SessionID); err != nil {
			return nil, err
		}
		if util >= 0 {
			w.Utilization = &util
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		if out[i].Readings, err = s.planReadings(out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// planReadings lists the readings of w's current window, oldest first.
func (s *Store) planReadings(w PlanWindow) ([]PlanReading, error) {
	rows, err := s.db.Query(`SELECT ts, utilization FROM plan_reading
		WHERE harness=? AND limit_id=? AND window=? AND resets_at BETWEEN ? AND ? ORDER BY ts`,
		w.Harness, w.Limit, w.Window, w.ResetsAt-readingSlack, w.ResetsAt+readingSlack)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PlanReading
	for rows.Next() {
		var r PlanReading
		if err := rows.Scan(&r.TS, &r.Utilization); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// HarnessesRunSince names the harnesses with a session that is open, or
// that ended or changed state at or after since (unix ms).
func (s *Store) HarnessesRunSince(since int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT harness FROM session
		WHERE ended_at IS NULL OR ended_at >= ? OR state_since >= ? ORDER BY harness`, since, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// paceAfter is how much of a window must lie between the first point of
// its pace and the last report before the pace counts (the app shows a
// pace from the same share on); paceAfterUnknown stands in for a window of
// unknown length.
const (
	paceAfter        = 0.03
	paceAfterUnknown = 10 * time.Minute
)

// Binding is the window of one account (ws: one harness's windows) that
// stops work first, nil when none tells:
//
//  1. A window whose period has reset is left out.
//  2. A window at its limit (rejected, or used up) binds; of several, the
//     one that resets first.
//  3. Else the window that runs out before its reset at its pace: a
//     straight line from the first reading of its current period to the
//     last report (from the period's start at 0 instead, when its length
//     is known and the readings span less than paceAfter of it); of
//     several, the one that runs out first.
//  4. Else the window with the highest share used.
//
// Ties go to the shorter window. A window reported without its share (far
// from its limit) never binds.
func Binding(ws []PlanWindow, now time.Time) *PlanWindowRef {
	var live []PlanWindow
	for _, w := range ws {
		if w.ResetsAt == 0 || w.ResetsAt > now.Unix() {
			w.WindowSecs = cmp.Or(w.WindowSecs, WindowLength(w.Window)) // from an older daemon
			live = append(live, w)
		}
	}
	// best picks the window with the least key, ties to the shorter.
	best := func(key func(PlanWindow) (float64, bool)) *PlanWindowRef {
		var top *PlanWindow
		var least float64
		for i := range live {
			k, ok := key(live[i])
			if !ok {
				continue
			}
			if top == nil || k < least || (k == least && shorter(live[i], *top)) {
				top, least = &live[i], k
			}
		}
		if top == nil {
			return nil
		}
		return &PlanWindowRef{Limit: top.Limit, Window: top.Window}
	}
	if r := best(func(w PlanWindow) (float64, bool) {
		if w.Status != "rejected" && (w.Utilization == nil || *w.Utilization < 1) {
			return 0, false
		}
		if w.ResetsAt == 0 {
			return float64(1 << 62), true // unknown: the latest
		}
		return float64(w.ResetsAt), true
	}); r != nil {
		return r
	}
	if r := best(runsOut); r != nil {
		return r
	}
	return best(func(w PlanWindow) (float64, bool) {
		if w.Utilization == nil {
			return 0, false
		}
		return -*w.Utilization, true
	})
}

// runsOut is when (unix ms) w runs out at its pace, if before its reset.
func runsOut(w PlanWindow) (float64, bool) {
	if w.Utilization == nil || w.ResetsAt == 0 {
		return 0, false
	}
	u, t := *w.Utilization, float64(w.TS)
	span := float64(paceAfterUnknown.Milliseconds())
	if w.WindowSecs > 0 {
		span = paceAfter * float64(w.WindowSecs*1000)
	}
	var u0, t0 float64
	switch {
	case len(w.Readings) > 0 && t-float64(w.Readings[0].TS) >= span:
		u0, t0 = w.Readings[0].Utilization, float64(w.Readings[0].TS)
	case w.WindowSecs > 0: // no reading long enough before: from the start, at 0
		t0 = float64((w.ResetsAt - w.WindowSecs) * 1000)
		if t-t0 < span {
			return 0, false
		}
	default:
		return 0, false
	}
	if u <= u0 {
		return 0, false
	}
	at := t + (1-u)*(t-t0)/(u-u0)
	if at >= float64(w.ResetsAt*1000) {
		return 0, false
	}
	return at, true
}

// shorter: a is a shorter window than b; one of unknown length is the
// longest.
func shorter(a, b PlanWindow) bool {
	if a.WindowSecs == 0 {
		return false
	}
	return b.WindowSecs == 0 || a.WindowSecs < b.WindowSecs
}

// utilizationDB stores "not reported" as -1 (the column is NOT NULL).
func utilizationDB(u *float64) float64 {
	if u == nil {
		return -1
	}
	return *u
}
