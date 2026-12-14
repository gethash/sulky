package service

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// utmpRecord builds one glibc struct utmp as Linux writes it to wtmp on
// amd64 and arm64 (384 bytes, little-endian).
func utmpRecord(typ int16, pid int32, line, id, user, host string, sec, usec uint32) []byte {
	r := make([]byte, wtmpRecord)
	binary.LittleEndian.PutUint16(r[0:], uint16(typ))
	binary.LittleEndian.PutUint32(r[4:], uint32(pid))
	copy(r[8:40], line)
	copy(r[40:44], id)
	copy(r[44:76], user)
	copy(r[76:332], host)
	binary.LittleEndian.PutUint32(r[340:], sec)
	binary.LittleEndian.PutUint32(r[344:], usec)
	return r
}

// A wtmp as systemd and sshd write it around a reboot: the shutdown and
// runlevel records of systemd-update-utmp (utmp_put_shutdown,
// utmp_put_runlevel), the reboot record, an SSH login and its logout, and
// sysvinit's form of the shutdown record.
func wtmpFixture() []byte {
	var raw []byte
	add := func(r []byte) { raw = append(raw, r...) }
	add(utmpRecord(1, 0, "~", "~~", "shutdown", "6.8.0-49-generic", 1_700_000_000, 1)) // too old
	add(utmpRecord(2, 0, "~", "~~", "reboot", "6.8.0-49-generic", 1_796_800_000, 0))
	add(utmpRecord(1, 0x35, "~", "~~", "runlevel", "6.8.0-49-generic", 1_796_800_010, 0))
	add(utmpRecord(7, 4242, "pts/0", "ts/0", "berk", "192.0.2.7", 1_796_800_100, 0))
	add(utmpRecord(8, 4242, "pts/0", "ts/0", "", "", 1_796_880_000, 0))
	add(utmpRecord(1, 0x3630, "~", "~~", "runlevel", "6.8.0-49-generic", 1_796_889_390, 900_000))
	add(utmpRecord(1, 0, "~", "~~", "shutdown", "6.8.0-49-generic", 1_796_889_391, 584_309))
	add(utmpRecord(1, 0, "~~", "~~", "shutdown", "", 1_796_900_000, 0))     // sysvinit
	add(utmpRecord(7, 1, "tty1", "tty1", "shutdown", "", 1_796_900_100, 0)) // an account named shutdown
	return append(raw, make([]byte, 100)...)                                // a record cut short
}

func TestParseWtmp(t *testing.T) {
	since := int64(1_796_000_000_000)
	want := []SystemEnd{{At: 1_796_889_391_584, Kind: EndShutdown}, {At: 1_796_900_000_000, Kind: EndShutdown}}
	if got := parseWtmp(wtmpFixture(), since); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := parseWtmp(wtmpFixture(), 0); len(got) != 3 || got[0].At != 1_700_000_000_000 {
		t.Fatalf("since 0: %v", got)
	}
	if got := parseWtmp(nil, 0); got != nil {
		t.Fatalf("empty: %v", got)
	}
}

func TestReadWtmp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "wtmp")
	raw := wtmpFixture()
	os.WriteFile(p, raw, 0o600)
	whole := raw[:len(raw)/wtmpRecord*wtmpRecord]
	if got := readWtmp(p, maxWtmpRead); !slices.Equal(got, whole) {
		t.Fatalf("whole file: %d bytes, want %d", len(got), len(whole))
	}
	// Only the tail, from a record boundary.
	got := readWtmp(p, 3*wtmpRecord+10)
	if !slices.Equal(got, whole[len(whole)-3*wtmpRecord:]) {
		t.Fatalf("tail: %d bytes", len(got))
	}
	if ends := parseWtmp(got, 0); len(ends) != 2 {
		t.Fatalf("tail ends: %v", ends)
	}
	if readWtmp(filepath.Join(t.TempDir(), "none"), maxWtmpRead) != nil {
		t.Fatal("a missing file reads as nil")
	}
}

// wtmpdb: the boots whose Logout a shutdown set count, from since on; a
// boot still running (Logout empty, or a crash) and a login do not. A
// missing file or another schema reads as none.
func TestReadWtmpdb(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wtmp.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	day := int64(86_400_000_000) // µs
	now := time.Now().UnixMicro()
	for _, q := range []string{
		`CREATE TABLE wtmp(ID INTEGER PRIMARY KEY, Type INTEGER NOT NULL, User TEXT NOT NULL, Login INTEGER NOT NULL, Logout INTEGER, TTY TEXT, RemoteHost TEXT, Service TEXT) STRICT`,
		fmt.Sprintf(`INSERT INTO wtmp(Type, User, Login, Logout, TTY) VALUES(1, 'reboot', %d, %d, '~')`, now-40*day, now-39*day),               // too old
		fmt.Sprintf(`INSERT INTO wtmp(Type, User, Login, Logout, TTY) VALUES(1, 'reboot', %d, %d, '~')`, now-3*day, now-2*day),                 // a shutdown
		fmt.Sprintf(`INSERT INTO wtmp(Type, User, Login, Logout, TTY) VALUES(3, 'berk', %d, %d, 'pts/0')`, now-2*day+5, now-day),               // a logout of a login
		fmt.Sprintf(`INSERT INTO wtmp(Type, User, Login, Logout, TTY) VALUES(1, 'soft-reboot', %d, %d, '~')`, now-2*day+10, now-day+7_000_123), // a soft reboot
		fmt.Sprintf(`INSERT INTO wtmp(Type, User, Login, TTY) VALUES(1, 'reboot', %d, '~')`, now-day+60),                                       // still running
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	since := time.Now().Add(-EndsSince).UnixMilli()
	got, ok := readWtmpdb(context.Background(), path, since)
	want := []SystemEnd{{At: (now - 2*day) / 1000, Kind: EndShutdown}, {At: (now - day + 7_000_123) / 1000, Kind: EndShutdown}}
	if !ok || !slices.Equal(got, want) {
		t.Fatalf("got %+v %v, want %+v", got, ok, want)
	}
	if _, ok := readWtmpdb(context.Background(), filepath.Join(t.TempDir(), "none.db"), since); ok {
		t.Fatal("a missing database read")
	}
	other := filepath.Join(t.TempDir(), "other.db")
	db, _ = sql.Open("sqlite", "file:"+other)
	db.Exec(`CREATE TABLE logins(id INTEGER)`)
	db.Close()
	if _, ok := readWtmpdb(context.Background(), other, since); ok {
		t.Fatal("another schema read")
	}
}
