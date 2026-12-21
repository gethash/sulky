package store

import (
	"path/filepath"
	"testing"
	"time"
)

// AddSnapshot records a snapshot with its commits and returns its id;
// Snapshots lists a workspace's snapshots oldest first with their commits,
// a snapshot without commits an empty map.
func TestSnapshots(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w1','p','main','main','/a',1),('w2','p','other','main','/b',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES
			('s1','w1','claude','subscription','sulky','running',1,1),
			('s2','w2','claude','subscription','sulky','running',1,1)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// A workspace without snapshots lists nothing.
	if sn, err := s.Snapshots("w2"); err != nil || len(sn) != 0 {
		t.Fatalf("empty: %+v %v", sn, err)
	}
	start, err := s.AddSnapshot(Snapshot{WorkspaceID: "w1", SessionID: "s1", Kind: SnapshotStart, TS: 100})
	if err != nil {
		t.Fatal(err)
	}
	end1, err := s.AddSnapshot(Snapshot{WorkspaceID: "w1", SessionID: "s1", Kind: SnapshotEnd, Seq: 1, TS: 200,
		Commits: map[string]string{"p/a": "sha1", "p/b": "sha2"}})
	if err != nil {
		t.Fatal(err)
	}
	end2, err := s.AddSnapshot(Snapshot{WorkspaceID: "w1", SessionID: "s1", Kind: SnapshotEnd, Seq: 2, TS: 300, Shared: true})
	if err != nil {
		t.Fatal(err)
	}
	if start <= 0 || end1 <= start || end2 <= end1 {
		t.Fatalf("ids: %d %d %d", start, end1, end2)
	}
	sn, err := s.Snapshots("w1")
	if err != nil {
		t.Fatal(err)
	}
	if len(sn) != 3 {
		t.Fatalf("snapshots: %+v", sn)
	}
	// Oldest first, by id; the start snapshot has no seq and no commits.
	if sn[0].ID != start || sn[0].WorkspaceID != "w1" || sn[0].SessionID != "s1" || sn[0].Kind != SnapshotStart || sn[0].TS != 100 || sn[0].Seq != 0 || sn[0].Shared {
		t.Fatalf("start: %+v", sn[0])
	}
	if sn[1].ID != end1 || sn[1].Kind != SnapshotEnd || sn[1].Seq != 1 || sn[1].TS != 200 ||
		len(sn[1].Commits) != 2 || sn[1].Commits["p/a"] != "sha1" || sn[1].Commits["p/b"] != "sha2" {
		t.Fatalf("end with commits: %+v", sn[1])
	}
	// A snapshot without commits has an empty map, not none; the shared
	// flag survives.
	if sn[2].ID != end2 || sn[2].Seq != 2 || !sn[2].Shared || sn[2].Commits == nil || len(sn[2].Commits) != 0 {
		t.Fatalf("shared end: %+v", sn[2])
	}
	// Another workspace's snapshots stay out.
	if sn, err := s.Snapshots("w2"); err != nil || len(sn) != 0 {
		t.Fatalf("other workspace: %+v %v", sn, err)
	}
	// A snapshot without a time gets the clock's (bounded by the calls
	// around it; the store has no injected clock).
	before := time.Now().UnixMilli()
	id, err := s.AddSnapshot(Snapshot{WorkspaceID: "w1", SessionID: "s1", Kind: SnapshotStart, TS: 0})
	after := time.Now().UnixMilli()
	if err != nil {
		t.Fatal(err)
	}
	sn, err = s.Snapshots("w1")
	if err != nil {
		t.Fatal(err)
	}
	last := sn[len(sn)-1]
	if last.ID != id || last.TS < before || last.TS > after {
		t.Fatalf("default time: %+v (%d..%d)", last, before, after)
	}
}
