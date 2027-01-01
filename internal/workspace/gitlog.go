package workspace

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/store"
)

// The commit log of a workspace's repo, as a client draws it: commits with
// a lane graph, ref chips and the sulky session that made them, pageable,
// and the log of one file. Everything here reads commits and refs only,
// through gitReadCtx: no working tree, no filter driver, no repo code, a
// timeout, and a cancelled ctx kills git.

// LogScope selects which commits Log lists.
type LogScope string

const (
	// LogBranch lists the branch's own commits: base..tip. The default.
	LogBranch LogScope = "branch"
	// LogBase lists the branch's commits and the base's: the branch's own,
	// the ones base has that the branch does not (Incoming), then the
	// base's older history behind the merge base, in one topological order.
	LogBase LogScope = "base"
	// LogAll lists the commits of every local branch (and the workspace's
	// own tip, which may be a detached HEAD).
	LogAll LogScope = "all"
)

// Repo states a RepoLog can report. None of them is an error.
const (
	LogStateOK       = "ok"
	LogStateEmpty    = "empty"    // no commit yet (an unborn branch)
	LogStateDetached = "detached" // a main or direct workspace with a detached HEAD
)

// Kinds of a RefChip.
const (
	RefHead     = "head"     // the workspace's branch (or HEAD, when detached)
	RefBranch   = "branch"   // another local branch
	RefUpstream = "upstream" // the remote-tracking branch the workspace branch tracks
	RefRemote   = "remote"   // any other remote-tracking branch
	RefBase     = "base"     // the workspace's base, local or origin/<base>
	RefTag      = "tag"
)

const (
	defaultLogLimit = 50
	maxLogLimit     = 200
	// maxLogCommits bounds how deep a client can page: every page walks
	// the whole prefix again (the lanes depend on it), so this is also the
	// most one call ever reads.
	maxLogCommits = 2000
	// maxLogTips bounds the tips LogAll pins into a cursor, newest first.
	maxLogTips = 256
)

// LogOpts are the parameters of Log.
type LogOpts struct {
	Scope LogScope // "" is LogBranch
	// Cursor is a RepoLog.Next from an earlier call with the same Scope;
	// "" starts at the newest commit.
	Cursor string
	// Limit is the page size: 0 means 50, more than 200 is cut to 200.
	Limit int
}

// RefChip is a ref that points at a commit.
type RefChip struct {
	Name string `json:"name"` // short: "sulky/x", "origin/main", "v1.2"
	Kind string `json:"kind"` // Ref* constants
}

// GraphEdge is one line segment in a row of the commit graph. Columns are
// 0-based and stable: a line keeps its column from row to row, so a pass
// edge has From == To.
//
//   - "pass": a line that crosses the row from column From at the top to
//     column To at the bottom without touching the row's commit.
//   - "merge": a line that comes in from the top at column From and ends
//     at the commit's node, which sits in column To (== GraphRow.Lane). It
//     is the commit's own line from its child (From == To) or a line of
//     another child that joins here.
//   - "fork": a line from the commit's node (From == GraphRow.Lane) down
//     to column To: to the first parent (usually the same column) or to
//     the column of a further parent of a merge commit.
type GraphEdge struct {
	From int    `json:"from"`
	To   int    `json:"to"`
	Kind string `json:"kind"`
}

// GraphRow is what a client needs to draw one commit's row; it computes
// nothing. Lane is the column of the node, Lanes the width the row needs
// (the highest column any of its lines or its node uses, plus one).
type GraphRow struct {
	Lane  int         `json:"lane"`
	Lanes int         `json:"lanes"`
	Edges []GraphEdge `json:"edges,omitempty"`
}

// LogCommit is one commit of a log.
type LogCommit struct {
	SHA         string    `json:"sha"` // full id
	Parents     []string  `json:"parents,omitempty"`
	Subject     string    `json:"subject"`
	Author      string    `json:"author"`
	AuthorEmail string    `json:"author_email"`
	Time        int64     `json:"time"`        // author time, unix ms
	CommitTime  int64     `json:"commit_time"` // committer time, unix ms
	Refs        []RefChip `json:"refs,omitempty"`
	Graph       GraphRow  `json:"graph"`
	// Incoming: base has this commit and the branch does not (LogBase and
	// LogAll). A branch that is its own base has none.
	Incoming bool `json:"incoming,omitempty"`
	// OnBase: the commit is reachable from base (LogBase and LogAll).
	OnBase bool `json:"on_base,omitempty"`
	// Session and Turn come from the commit's Sulky-Session and Sulky-Turn
	// trailers. They are empty and 0 when the commit has none: nothing is
	// ever guessed from authorship or time.
	Session string `json:"session,omitempty"`
	Turn    int    `json:"turn,omitempty"`
	// AssistedBy holds the values of the commit's Assisted-by trailers.
	AssistedBy []string `json:"assisted_by,omitempty"`
	// Body is the message after the subject, without its trailer block,
	// at most maxBody bytes; "" when there is none.
	Body string `json:"body,omitempty"`
}

// RepoLog is the log of one repo of a workspace.
type RepoLog struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch,omitempty"` // "" when detached
	Base   string `json:"base,omitempty"`
	// Upstream is the remote-tracking branch Branch tracks ("origin/x"),
	// "" without one.
	Upstream string `json:"upstream,omitempty"`
	// State is one of the LogState* values; a repo in any of them still
	// has no Error.
	State   string `json:"state"`
	Shallow bool   `json:"shallow,omitempty"`
	// MergeBase is the common ancestor of base and branch, "" if there is
	// none (or no base).
	MergeBase  string `json:"merge_base,omitempty"`
	AheadBase  int    `json:"ahead_base"`  // commits the branch has that base does not
	BehindBase int    `json:"behind_base"` // commits base has that the branch does not
	// AheadUpstream and BehindUpstream count against Upstream; nil when
	// the branch has no upstream.
	AheadUpstream  *int `json:"ahead_upstream,omitempty"`
	BehindUpstream *int `json:"behind_upstream,omitempty"`
	// Commits is one page, newest first (topological order).
	Commits []LogCommit `json:"commits"`
	// Next is the cursor of the following page, "" at the end. It pins the
	// tips of the first call, so pages stay stable while commits arrive.
	Next string `json:"next,omitempty"`
	// Error is set when git failed or ctx ended; the other fields then
	// hold what was known.
	Error string `json:"error,omitempty"`
}

// logFormat is one commit of `git log -z`: fields separated by 0x1f, the
// values of a repeated trailer by 0x1e (a subject or a name holds neither).
// The body comes last, so a body that holds 0x1f stays one field.
const (
	fieldSep = "\x1f"
	valueSep = "\x1e"
)

var logFormat = strings.Join([]string{
	"%H", "%P", "%an", "%ae", "%at", "%ct", "%s",
	"%(trailers:key=Sulky-Session,valueonly,unfold,separator=%x1e)",
	"%(trailers:key=Sulky-Turn,valueonly,unfold,separator=%x1e)",
	"%(trailers:key=Assisted-by,valueonly,unfold,separator=%x1e)",
	"%b",
}, "%x1f")

// logFields is the number of fields of logFormat.
const logFields = 11

// maxBody caps a commit body: it is shown whole in a tooltip, and a few
// commits carry pages of generated text.
const maxBody = 4096

// logCursor is what a Next cursor holds. Tips (and Base, Tip) are the ids
// of the first call, so a later page walks the same commits however the
// refs move meanwhile; N is how many commits the earlier pages showed.
type logCursor struct {
	Scope LogScope `json:"s"`
	Tips  []string `json:"t"`
	Base  string   `json:"b,omitempty"` // base id; commits reachable from it are left out of LogBranch
	Tip   string   `json:"w,omitempty"` // the workspace branch's id
	N     int      `json:"n"`
}

func encodeCursor(c logCursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (c logCursor, err error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil || c.N < 0 || c.N > maxLogCommits || len(c.Tips) == 0 || len(c.Tips) > maxLogTips+2 {
		return c, errors.New("invalid cursor")
	}
	// The ids go to git as revisions: nothing but full ids.
	for _, id := range append([]string{c.Base, c.Tip}, c.Tips...) {
		if id != "" && !fullID(id) {
			return c, errors.New("invalid cursor")
		}
	}
	return c, nil
}

func fullID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// gitReadCtx is gitRead for a cancellable caller.
func gitReadCtx(ctx context.Context, dir, stdin string, args ...string) (stdout string, err error) {
	env, err := filtersOff(dir)
	if err != nil {
		return "", err
	}
	out, errOut, err := gitExecCtx(ctx, dir, stdin, env, args...)
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, fmt.Errorf("%w: %s", err, strings.TrimSpace(cmp.Or(errOut, out)))
	}
	return out, nil
}

// resolveCtx resolves revisions to commit ids in one git process; "" for
// one that is missing.
func resolveCtx(ctx context.Context, dir string, revs ...string) ([]string, error) {
	names := make([]string, len(revs))
	for i, r := range revs {
		names[i] = r + "^{commit}"
	}
	out, err := gitReadCtx(ctx, dir, strings.Join(names, "\n")+"\n", "cat-file", "--batch-check=%(objectname)")
	if err != nil {
		return nil, err
	}
	ls := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	ids := make([]string, len(revs))
	if len(ls) != len(revs) {
		return ids, nil
	}
	for i, l := range ls {
		if !strings.Contains(l, " ") { // "<name> missing", "<name> ambiguous"
			ids[i] = l
		}
	}
	return ids, nil
}

// Log reads one page of the repo's commit log. A detached HEAD, an empty
// repo, a shallow clone and a branch without upstream are reported in
// State, Shallow and the nil upstream counts, never as an Error.
func Log(ctx context.Context, r store.WorkspaceRepo, opts LogOpts) RepoLog {
	rl := RepoLog{Repo: r.RepoID, Branch: r.Branch, Base: r.Base, State: LogStateOK, Commits: []LogCommit{}}
	if opts.Scope == "" {
		opts.Scope = LogBranch
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = defaultLogLimit
	}
	limit = min(limit, maxLogLimit)
	fail := func(what string, err error) RepoLog {
		rl.Error = what + ": " + strings.TrimSpace(err.Error())
		return rl
	}

	branch := r.Branch
	if branch == "" {
		branch = CurrentBranch(r.Path)
		rl.Branch = branch
	}
	ids, err := resolveCtx(ctx, r.Path, tip(r), "HEAD", r.Base)
	if err != nil {
		return fail("git", err)
	}
	tipID, headID, baseID := ids[0], ids[1], ids[2]
	if r.Base == "" {
		baseID = ""
	}
	if tipID == "" {
		if headID == "" {
			rl.State = LogStateEmpty
			return rl
		}
		return fail("git log", fmt.Errorf("no commit on %s", tip(r)))
	}
	if r.Branch == "" && branch == "" {
		rl.State = LogStateDetached
	}
	// The preamble: what the repo's refs alone say. It does not depend on
	// the cursor, so a later page of the log reuses it while the refs stay
	// the same. The refs are listed on every call (one git process): the
	// chips name every branch, remote branch and tag, and the upstream
	// counts follow the remote branch, so a fetch, a new tag or another
	// branch moving gives another key and the preamble is read again.
	refs, err := gitReadCtx(ctx, r.Path, "", "for-each-ref", "--format=%(objectname)%00%(*objectname)%00%(refname)", "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return fail("git for-each-ref", err)
	}
	h := fnv.New64a()
	h.Write([]byte(refs))
	key := factsKey([]string{tip(r), "HEAD", r.Base}, []string{tipID, headID, baseID}) + "\x00" + branch + "\x00" + strconv.FormatUint(h.Sum64(), 16)
	f := cachedLogFacts(r.Path, key)
	if !f.ok {
		p := logPreamble(ctx, r, refs, branch, tipID, headID, baseID, rl.State == LogStateDetached)
		p.key = key
		storeLogFacts(r.Path, p)
		f = p
	}
	rl.Shallow = f.shallow
	rl.MergeBase = f.mergeBase
	rl.AheadBase, rl.BehindBase = f.aheadBase, f.behindBase
	rl.Upstream = f.upstream
	rl.AheadUpstream, rl.BehindUpstream = f.aheadUpstream, f.behindUpstream

	var cur logCursor
	if opts.Cursor != "" {
		if cur, err = decodeCursor(opts.Cursor); err != nil || cur.Scope != opts.Scope {
			return fail("git log", errors.New("invalid cursor"))
		}
	} else {
		cur = logCursor{Scope: opts.Scope, Base: baseID, Tip: tipID, Tips: []string{tipID}}
		switch opts.Scope {
		case LogBase:
			if baseID != "" {
				cur.Tips = append(cur.Tips, baseID)
			}
		case LogAll:
			if cur.Tips, err = logAllTips(ctx, r.Path, tipID); err != nil {
				return fail("git for-each-ref", err)
			}
		}
	}

	want := min(cur.N+limit, maxLogCommits)
	if cur.N >= want {
		return rl
	}
	revs := strings.Join(cur.Tips, "\n") + "\n"
	if cur.Scope == LogBranch && cur.Base != "" {
		revs += "^" + cur.Base + "\n"
	}
	// The tips go in on stdin: a repo can have many branches.
	out, err := gitReadCtx(ctx, r.Path, revs, "log", "--topo-order", "--no-color", "--stdin",
		fmt.Sprintf("--max-count=%d", want+1), "-z", "--format="+logFormat, "--")
	if err != nil {
		return fail("git log", err)
	}
	all := parseLog(out)
	hasMore := len(all) > want
	if hasMore {
		all = all[:want]
	}

	// The rows' lanes follow lines to parents that are not in the prefix.
	// A parent the walk never reaches (below the merge base in LogBranch)
	// must not leave a line running to the end, so on a page that has more
	// behind it the walk's first maxLogCommits ids say which parents come.
	known := map[string]bool{}
	for _, c := range all {
		known[c.SHA] = true
	}
	if hasMore {
		out, err := gitReadCtx(ctx, r.Path, revs, "rev-list", "--topo-order", "--stdin",
			fmt.Sprintf("--max-count=%d", maxLogCommits), "--")
		if err != nil {
			return fail("git rev-list", err)
		}
		for _, id := range strings.Fields(out) {
			known[id] = true
		}
	}
	rows := lanesWithin(all, func(sha string) bool { return known[sha] })

	// Marks that need a set of commits: only the ones in the page matter,
	// but a set of ids is one cheap rev-list for all of them.
	var incoming, notBase map[string]bool
	if cur.Base != "" && cur.Scope != LogBranch {
		if cur.Tip != "" && cur.Tip != cur.Base {
			if incoming, err = idSet(ctx, r.Path, cur.Base+"\n^"+cur.Tip+"\n"); err != nil {
				return fail("git rev-list", err)
			}
		}
		if notBase, err = idSet(ctx, r.Path, strings.Join(cur.Tips, "\n")+"\n^"+cur.Base+"\n"); err != nil {
			return fail("git rev-list", err)
		}
	}

	chips := f.chips
	for i := range all {
		c := &all[i]
		c.Graph = rows[i]
		c.Refs = chips[c.SHA]
		c.Incoming = incoming[c.SHA]
		c.OnBase = notBase != nil && !notBase[c.SHA]
	}
	rl.Commits = all[min(cur.N, len(all)):]
	if hasMore && want < maxLogCommits {
		cur.N = want
		rl.Next = encodeCursor(cur)
	}
	return rl
}

// logPreamble computes what Log takes from a repo's refs alone: whether it
// is shallow, the position against the base, the upstream and the ref
// chips. It reads commits and refs only, through gitReadCtx: no working
// tree, no filter driver, no repo code, a timeout. refs is the repo's
// for-each-ref listing, branch the workspace branch (or the one checked
// out), tipID/headID/baseID the ids those refs resolved to, detached
// whether the folder is on no branch. The result is cached per repo while
// those stay the same (logFacts), but only when every read answered (ok):
// a read that was cancelled or timed out leaves zero facts behind, which
// must not be served until a ref moves.
func logPreamble(ctx context.Context, r store.WorkspaceRepo, refs, branch, tipID, headID, baseID string, detached bool) logFacts {
	var f logFacts
	complete := true
	if o, err := gitReadCtx(ctx, r.Path, "", "rev-parse", "--is-shallow-repository"); err == nil {
		f.shallow = strings.TrimSpace(o) == "true"
	} else {
		complete = false
	}
	var rl RepoLog // scratch: logPosition and logUpstream fill it
	if baseID != "" {
		complete = logPosition(ctx, r, &rl, tipID, baseID) && complete
		f.mergeBase = rl.MergeBase
		f.aheadBase, f.behindBase = rl.AheadBase, rl.BehindBase
	}
	var upstreamRef string
	if branch != "" {
		var ok bool
		upstreamRef, ok = logUpstream(ctx, r, &rl, branch, tipID)
		complete = ok && complete
		f.upstream = rl.Upstream
		f.aheadUpstream, f.behindUpstream = rl.AheadUpstream, rl.BehindUpstream
	}
	f.chips = logRefs(refs, branch, upstreamRef, r.Base, headID, detached)
	f.ok = complete && ctx.Err() == nil
	return f
}

// logPosition fills MergeBase and the counts against base. ok is false
// when a read failed; no common ancestor (merge-base's exit status 1) is
// an answer.
func logPosition(ctx context.Context, r store.WorkspaceRepo, rl *RepoLog, tipID, baseID string) (ok bool) {
	ok = true
	if o, err := gitReadCtx(ctx, r.Path, "", "merge-base", baseID, tipID); err == nil {
		rl.MergeBase = strings.TrimSpace(o)
	} else if exitCode(err) != 1 {
		ok = false
	}
	if o, err := gitReadCtx(ctx, r.Path, "", "rev-list", "--left-right", "--count", baseID+"..."+tipID, "--"); err == nil {
		rl.BehindBase, rl.AheadBase, _ = countPair(o)
	} else {
		ok = false
	}
	return ok
}

// logUpstream fills Upstream and the counts against it, and returns its
// full ref name. No upstream (or one whose ref is gone) leaves them nil;
// both are answers. ok is false when a read failed otherwise.
func logUpstream(ctx context.Context, r store.WorkspaceRepo, rl *RepoLog, branch, tipID string) (ref string, ok bool) {
	o, err := gitReadCtx(ctx, r.Path, "", "rev-parse", "--symbolic-full-name", branch+"@{upstream}")
	ref = strings.TrimSpace(o)
	if err != nil {
		// 128: git's answer for a branch without an upstream; a kill
		// (timeout, cancel) has no exit status.
		return "", exitCode(err) == 128 && ctx.Err() == nil
	}
	if ref == "" {
		return "", true
	}
	id, err := resolveCtx(ctx, r.Path, ref)
	if err != nil {
		return "", false
	}
	if id[0] == "" {
		return "", true
	}
	rl.Upstream = strings.TrimPrefix(ref, "refs/remotes/")
	o, err = gitReadCtx(ctx, r.Path, "", "rev-list", "--left-right", "--count", id[0]+"..."+tipID, "--")
	if err != nil {
		return ref, false
	}
	if behind, ahead, ok := countPair(o); ok {
		rl.AheadUpstream, rl.BehindUpstream = &ahead, &behind
	}
	return ref, true
}

// logAllTips are the heads of the local branches, the workspace's own tip
// first (a detached HEAD is on none), the most recently committed ones if
// there are more than maxLogTips.
func logAllTips(ctx context.Context, dir, tipID string) ([]string, error) {
	o, err := gitReadCtx(ctx, dir, "", "for-each-ref", "--sort=-committerdate", fmt.Sprintf("--count=%d", maxLogTips), "--format=%(objectname)", "refs/heads")
	if err != nil {
		return nil, err
	}
	tips := []string{tipID}
	for _, id := range strings.Fields(o) {
		if !slices.Contains(tips, id) {
			tips = append(tips, id)
		}
	}
	return tips, nil
}

// idSet lists the commits a rev-list of revs (one per line) reaches.
func idSet(ctx context.Context, dir, revs string) (map[string]bool, error) {
	o, err := gitReadCtx(ctx, dir, revs, "rev-list", "--stdin", "--")
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, id := range strings.Fields(o) {
		set[id] = true
	}
	return set, nil
}

// logRefs maps commit ids to the refs that point at them, from one
// for-each-ref. An annotated tag counts for the commit it points at.
func logRefs(o, branch, upstreamRef, base, headID string, detached bool) map[string][]RefChip {
	out := map[string][]RefChip{}
	add := func(id, name, kind string) { out[id] = append(out[id], RefChip{Name: name, Kind: kind}) }
	for _, l := range strings.Split(o, "\n") {
		f := strings.Split(l, "\x00")
		if len(f) != 3 {
			continue
		}
		id := cmp.Or(f[1], f[0]) // the peeled object of an annotated tag
		switch ref := f[2]; {
		case strings.HasPrefix(ref, "refs/heads/"):
			name := strings.TrimPrefix(ref, "refs/heads/")
			switch {
			case name == branch && !detached:
				add(id, name, RefHead)
			case name == base:
				add(id, name, RefBase)
			default:
				add(id, name, RefBranch)
			}
		case strings.HasPrefix(ref, "refs/remotes/"):
			name := strings.TrimPrefix(ref, "refs/remotes/")
			switch {
			case strings.HasSuffix(name, "/HEAD"):
			case ref == upstreamRef:
				add(id, name, RefUpstream)
			case base != "" && (name == base || name == "origin/"+base):
				add(id, name, RefBase)
			default:
				add(id, name, RefRemote)
			}
		case strings.HasPrefix(ref, "refs/tags/"):
			add(id, strings.TrimPrefix(ref, "refs/tags/"), RefTag)
		}
	}
	if detached && headID != "" {
		add(headID, "HEAD", RefHead)
	}
	rank := map[string]int{RefHead: 0, RefUpstream: 1, RefBranch: 2, RefBase: 3, RefRemote: 4, RefTag: 5}
	for _, chips := range out {
		slices.SortStableFunc(chips, func(a, b RefChip) int {
			return cmp.Or(cmp.Compare(rank[a.Kind], rank[b.Kind]), cmp.Compare(a.Name, b.Name))
		})
	}
	return out
}

// parseLog reads `git log -z --format=logFormat`.
func parseLog(s string) []LogCommit {
	out := []LogCommit{}
	for _, rec := range strings.Split(s, "\x00") {
		f := strings.SplitN(strings.TrimPrefix(rec, "\n"), fieldSep, logFields)
		if len(f) != logFields || !fullID(f[0]) {
			continue
		}
		c := LogCommit{SHA: f[0], Parents: strings.Fields(f[1]), Author: f[2], AuthorEmail: f[3], Subject: f[6], Body: cleanBody(f[10])}
		if t, err := strconv.ParseInt(f[4], 10, 64); err == nil {
			c.Time = t * 1000
		}
		if t, err := strconv.ParseInt(f[5], 10, 64); err == nil {
			c.CommitTime = t * 1000
		}
		// A repeated trailer: the last one is the one in force.
		if v := trailerValues(f[7]); len(v) > 0 {
			c.Session = v[len(v)-1]
		}
		if v := trailerValues(f[8]); len(v) > 0 {
			c.Turn, _ = strconv.Atoi(v[len(v)-1])
		}
		c.AssistedBy = trailerValues(f[9])
		out = append(out, c)
	}
	return out
}

// cleanBody trims a commit body, drops its trailer block (a last
// paragraph made only of "Token: value" lines and their continuations,
// which the badge already shows) and cuts it to maxBody bytes.
func cleanBody(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	head, last := "", s
	if i := strings.LastIndex(s, "\n\n"); i >= 0 {
		head, last = s[:i], s[i+2:]
	}
	if last != "" && isTrailerBlock(last) {
		s = strings.TrimSpace(head)
	}
	if len(s) > maxBody {
		cut := maxBody
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = strings.TrimRight(s[:cut], " \t\n") + "…"
	}
	return s
}

// isTrailerBlock says whether every line of p is a git trailer or the
// continuation of one.
func isTrailerBlock(p string) bool {
	lines := strings.Split(strings.TrimSpace(p), "\n")
	for i, l := range lines {
		if i > 0 && (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) {
			continue
		}
		tok, _, ok := strings.Cut(l, ":")
		if !ok || tok == "" {
			return false
		}
		for _, r := range tok {
			if !(r == '-' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') {
				return false
			}
		}
	}
	return true
}

func trailerValues(s string) []string {
	var out []string
	for _, v := range strings.Split(s, valueSep) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Lanes computes the graph rows of commits, newest first, every parent
// getting a line even when it is not in the list. Log uses the same
// algorithm but follows only the parents that will show up.
func Lanes(commits []LogCommit) []GraphRow {
	return lanesWithin(commits, func(string) bool { return true })
}

// lanesWithin is the classic column algorithm. The columns hold the id the
// line in them is going to; a commit takes the first column that expects
// it (or a free one), its first parent continues in that column, further
// parents open or join columns, and other columns that expected the commit
// end in its node. A column never moves, so lines stay straight. Parents
// for which tracked says no get no line.
func lanesWithin(commits []LogCommit, tracked func(sha string) bool) []GraphRow {
	var cols []string
	free := func() int {
		for i, c := range cols {
			if c == "" {
				return i
			}
		}
		cols = append(cols, "")
		return len(cols) - 1
	}
	rows := make([]GraphRow, len(commits))
	for n, c := range commits {
		lane := slices.Index(cols, c.SHA)
		fromAbove := lane >= 0 // a child's line ends in this node
		if !fromAbove {
			lane = free()
			cols[lane] = c.SHA
		}
		row := GraphRow{Lane: lane}
		width := lane + 1
		wide := func(col int) { width = max(width, col+1) }
		for j, id := range cols {
			switch {
			case id == c.SHA && (fromAbove || j != lane):
				row.Edges = append(row.Edges, GraphEdge{From: j, To: lane, Kind: "merge"})
				wide(j)
			case id != "" && id != c.SHA:
				row.Edges = append(row.Edges, GraphEdge{From: j, To: j, Kind: "pass"})
				wide(j)
			}
		}
		for j, id := range cols {
			if id == c.SHA {
				cols[j] = ""
			}
		}
		for i, p := range c.Parents {
			if !tracked(p) {
				continue
			}
			k := slices.Index(cols, p)
			if k < 0 {
				k = lane
				if i > 0 || cols[lane] != "" {
					k = free()
				}
				cols[k] = p
			}
			row.Edges = append(row.Edges, GraphEdge{From: lane, To: k, Kind: "fork"})
			wide(k)
		}
		for len(cols) > 0 && cols[len(cols)-1] == "" {
			cols = cols[:len(cols)-1]
		}
		row.Lanes = width
		rows[n] = row
	}
	return rows
}

// fileLogPage is how many entries FileLog returns per call unless asked
// for another number (at most maxLogLimit).
const fileLogPage = defaultLogLimit

// FileLogEntry is one commit that changed a file.
type FileLogEntry struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	Time    int64  `json:"time"` // author time, unix ms
	// Path is the file's path at that commit: following renames, it
	// differs from the path asked for in older entries.
	Path string `json:"path"`
	// OldPath is where a renamed file came from (Status "R"), else "".
	OldPath string `json:"old_path,omitempty"`
	// Status is "A", "M", "D" or "R" (a copy counts as "A").
	Status string `json:"status"`
	// Session and Turn: see LogCommit.
	Session string `json:"session,omitempty"`
	Turn    int    `json:"turn,omitempty"`
	// Body: see LogCommit.
	Body string `json:"body,omitempty"`
}

// FileLogPage is one page of a file's history.
type FileLogPage struct {
	Repo    string         `json:"repo"`
	Path    string         `json:"path"`
	Entries []FileLogEntry `json:"entries"`
	// Next is the cursor of the following page, "" at the end. Like
	// Log's, it pins the branch's tip of the first call.
	Next  string `json:"next,omitempty"`
	Error string `json:"error,omitempty"`
}

type fileCursor struct {
	Tip  string `json:"w"`
	Path string `json:"p"`
	N    int    `json:"n"`
}

const fileLogFormat = "\x01%H%x1f%an%x1f%at%x1f%s%x1f" +
	"%(trailers:key=Sulky-Session,valueonly,unfold,separator=%x1e)%x1f" +
	"%(trailers:key=Sulky-Turn,valueonly,unfold,separator=%x1e)%x1f%b"

// FileLog lists the commits of the workspace branch that changed the file
// at p (relative to the repo), newest first, following renames, limit to a
// page (0: fileLogPage, at most maxLogLimit). The path of a later page
// comes from the cursor, so p is only read on the first call.
func FileLog(ctx context.Context, r store.WorkspaceRepo, p, cursor string, limit int) FileLogPage {
	page := FileLogPage{Repo: r.RepoID, Path: p, Entries: []FileLogEntry{}}
	if limit <= 0 {
		limit = fileLogPage
	}
	limit = min(limit, maxLogLimit)
	fail := func(err error) FileLogPage {
		page.Error = "git log: " + strings.TrimSpace(err.Error())
		return page
	}
	var cur fileCursor
	if cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		if err == nil {
			err = json.Unmarshal(b, &cur)
		}
		if err != nil || cur.N < 0 || cur.N > maxLogCommits || !fullID(cur.Tip) || cur.Path == "" {
			return fail(errors.New("invalid cursor"))
		}
		page.Path = cur.Path
	} else {
		clean := path.Clean(strings.ReplaceAll(p, "\\", "/"))
		if p == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
			return fail(fmt.Errorf("%q is not a path inside the repo", p))
		}
		ids, err := resolveCtx(ctx, r.Path, tip(r))
		if err != nil {
			return fail(err)
		}
		if ids[0] == "" { // an empty repo has no history
			return page
		}
		cur = fileCursor{Tip: ids[0], Path: clean}
		page.Path = clean
	}
	// --follow takes exactly one path; "--" and a literal pathspec keep a
	// name that looks like a glob or an option what it is. No --skip: git
	// switches to a rename's old path only when it shows the commit, so a
	// skipped rename would end the history there. The earlier pages are
	// read again and dropped instead.
	out, err := gitReadCtx(ctx, r.Path, "", "--literal-pathspecs", "log", "--follow", "--name-status", "-z", "--no-color",
		fmt.Sprintf("--max-count=%d", cur.N+limit+1), "--format="+fileLogFormat, cur.Tip, "--", cur.Path)
	if err != nil {
		return fail(err)
	}
	entries := parseFileLog(out)
	entries = entries[min(cur.N, len(entries)):]
	if len(entries) > limit {
		entries = entries[:limit]
		// As deep as Log pages, no deeper: each page reads all before it.
		if cur.N += limit; cur.N < maxLogCommits {
			b, _ := json.Marshal(cur)
			page.Next = base64.RawURLEncoding.EncodeToString(b)
		}
	}
	page.Entries = entries
	return page
}

// parseFileLog reads `git log --follow --name-status -z` with
// fileLogFormat: a header token starting with 0x01, then per changed path
// a status token ("\nM", "\nR100") and one path, two for a rename or copy.
func parseFileLog(s string) []FileLogEntry {
	out := []FileLogEntry{}
	tok := strings.Split(s, "\x00")
	for i := 0; i < len(tok); i++ {
		h, ok := strings.CutPrefix(tok[i], "\x01")
		if !ok {
			continue
		}
		f := strings.SplitN(h, fieldSep, 7)
		if len(f) != 7 || !fullID(f[0]) {
			continue
		}
		e := FileLogEntry{SHA: f[0], Author: f[1], Subject: f[3], Body: cleanBody(f[6])}
		if t, err := strconv.ParseInt(f[2], 10, 64); err == nil {
			e.Time = t * 1000
		}
		if v := trailerValues(f[4]); len(v) > 0 {
			e.Session = v[len(v)-1]
		}
		if v := trailerValues(f[5]); len(v) > 0 {
			e.Turn, _ = strconv.Atoi(v[len(v)-1])
		}
		if i+2 < len(tok) && !strings.HasPrefix(tok[i+1], "\x01") {
			status := strings.TrimPrefix(tok[i+1], "\n")
			e.Path = tok[i+2]
			i += 2
			switch {
			case strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C"):
				if i+1 < len(tok) {
					e.OldPath, e.Path = e.Path, tok[i+1]
					i++
				}
				e.Status = "R"
				if status[0] == 'C' {
					e.Status, e.OldPath = "A", ""
				}
			case status != "":
				e.Status = status[:1]
			}
		}
		out = append(out, e)
	}
	return out
}
