package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// perfSetup opens a store with one session ("s1") on a workspace whose repo
// is at /f, and fills it with n file_read edit rows (distinct resolved
// paths), n finished turns and n end snapshots. The query-plan test and the
// benchmarks below run against it.
func perfSetup(t testing.TB, n int) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO repo(id,project_id,name,path,is_git) VALUES('p/a','p','a','/f',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/f',1)`,
		`INSERT INTO workspace_repo(workspace_id,repo_id,path) VALUES('w','p/a','/f')`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s1','w','claude','subscription','sulky','idle',1,1)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	fr, err := tx.Prepare(`INSERT INTO file_read(session_id,seq,path,kind,ts,repo_id,rel,size,mtime,hash) VALUES('s1',?,?,'edit',?,'p/a',?,10,20,'h')`)
	if err != nil {
		t.Fatal(err)
	}
	st, err := tx.Prepare(`INSERT INTO session_turn(session_id,seq,ts,started_at) VALUES('s1',?,?,?)`)
	if err != nil {
		t.Fatal(err)
	}
	sn, err := tx.Prepare(`INSERT INTO snapshot(workspace_id,session_id,kind,seq,ts,shared) VALUES('w','s1','end',?,?,?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		ts := int64(1000 + i)
		shared := 0
		if i%100 == 0 {
			shared = 1
		}
		if _, err := fr.Exec(i, fmt.Sprintf("/f/file%04d.go", i), ts, fmt.Sprintf("file%04d.go", i)); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Exec(i, ts, ts-100); err != nil {
			t.Fatal(err)
		}
		if _, err := sn.Exec(i, ts, shared); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return s
}

// queryPlan returns the detail lines of EXPLAIN QUERY PLAN for query.
func queryPlan(t testing.TB, s *Store, query string, args ...any) string {
	t.Helper()
	rows, err := s.db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id, parent int
		var notused, detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, detail)
	}
	return strings.Join(out, "\n")
}

// TestQueryPlansUsePerfIndexes: migration 042's indexes make the three hot
// reads seek instead of scan. FilesRead's MAX(seq) subquery, LastEditAfter's
// rel/kind filter and Turns' snapshot EXISTS must each name their index, not
// walk the whole table.
func TestQueryPlansUsePerfIndexes(t *testing.T) {
	s := perfSetup(t, 500)
	defer s.Close()

	plan := queryPlan(t, s, filesReadQuery, "s1")
	if !strings.Contains(plan, "file_read_path_subagent") {
		t.Errorf("FilesRead does not use file_read_path_subagent:\n%s", plan)
	}
	if strings.Contains(plan, "SCAN g") {
		t.Errorf("FilesRead's subquery scans file_read:\n%s", plan)
	}

	plan = queryPlan(t, s, lastEditAfterQuery, "file0001.go", "/f", int64(0), "s1", int64(0))
	if !strings.Contains(plan, "file_read_rel_kind_ts") {
		t.Errorf("LastEditAfter does not use file_read_rel_kind_ts:\n%s", plan)
	}
	if strings.Contains(plan, "SCAN f") {
		t.Errorf("LastEditAfter scans file_read:\n%s", plan)
	}

	plan = queryPlan(t, s, turnsQuery, "s1")
	if !strings.Contains(plan, "snapshot_session_kind_seq") {
		t.Errorf("Turns does not use snapshot_session_kind_seq:\n%s", plan)
	}
	if strings.Contains(plan, "SCAN sn") {
		t.Errorf("Turns's subquery scans snapshot:\n%s", plan)
	}
}

// dropPerfIndexes removes migration 042's indexes, restoring the plans the
// benchmarks compare against.
func dropPerfIndexes(s *Store) {
	for _, idx := range []string{"file_read_path_subagent", "file_read_rel_kind_ts", "snapshot_session_kind_seq"} {
		if _, err := s.db.Exec("DROP INDEX " + idx); err != nil {
			panic(err)
		}
	}
}

// BenchmarkFilesRead times FilesRead on 500- and 1000-row sessions, with and
// without migration 042's file_read_path_subagent index. Before the index the
// MAX(seq) subquery walked the whole session per row (O(n²)); the index makes
// it seek.
func BenchmarkFilesRead(b *testing.B) {
	for _, n := range []int{500, 1000} {
		b.Run(fmt.Sprintf("indexed/n=%d", n), func(b *testing.B) {
			s := perfSetup(b, n)
			defer s.Close()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.FilesRead("s1"); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("no-index/n=%d", n), func(b *testing.B) {
			s := perfSetup(b, n)
			dropPerfIndexes(s)
			defer s.Close()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.FilesRead("s1"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkLastEditAfter times LastEditAfter on 500- and 1000-row sessions,
// with and without migration 042's file_read_rel_kind_ts index. Before the
// index it full-scanned file_read for every stale file; the index seeks on
// rel and kind.
func BenchmarkLastEditAfter(b *testing.B) {
	for _, n := range []int{500, 1000} {
		b.Run(fmt.Sprintf("indexed/n=%d", n), func(b *testing.B) {
			s := perfSetup(b, n)
			defer s.Close()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := s.LastEditAfter("/f", "file0001.go", "s1", 0, 0); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("no-index/n=%d", n), func(b *testing.B) {
			s := perfSetup(b, n)
			dropPerfIndexes(s)
			defer s.Close()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := s.LastEditAfter("/f", "file0001.go", "s1", 0, 0); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkTurns times Turns on 500- and 1000-row sessions, with and without
// migration 042's snapshot_session_kind_seq index. Before the index the
// Shared EXISTS subquery full-scanned snapshot per turn; the index seeks.
func BenchmarkTurns(b *testing.B) {
	for _, n := range []int{500, 1000} {
		b.Run(fmt.Sprintf("indexed/n=%d", n), func(b *testing.B) {
			s := perfSetup(b, n)
			defer s.Close()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.Turns("s1"); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("no-index/n=%d", n), func(b *testing.B) {
			s := perfSetup(b, n)
			dropPerfIndexes(s)
			defer s.Close()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.Turns("s1"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
