package service

import (
	"context"
	"database/sql"
	"net/url"
	"time"

	_ "modernc.org/sqlite"
)

// wtmpdb (github.com/thkukuk/wtmpdb, lib/sqlite.c): one table
//
//	wtmp(ID INTEGER PRIMARY KEY, Type INTEGER NOT NULL, User TEXT NOT NULL,
//	     Login INTEGER NOT NULL, Logout INTEGER, TTY TEXT, RemoteHost TEXT,
//	     Service TEXT) STRICT
//
// A boot is a row of Type BOOT_TIME (1), User "reboot" (or "soft-reboot")
// and TTY "~", Login its time; `wtmpdb shutdown` sets that row's Logout
// when the system goes down. Times are microseconds since the epoch. A
// crash or power loss leaves Logout empty: such an end stays an error.
const wtmpdbBootTime = 1

// readWtmpdb returns the shutdowns in the wtmpdb database at path at or
// after sinceMS (unix ms), oldest first; ok false when it cannot be read
// (none there, no permission, another schema). It opens the file read
// only: sulky never writes it.
func readWtmpdb(ctx context.Context, path string, sinceMS int64) (out []SystemEnd, ok bool) {
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(2000)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, false
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, `SELECT Logout FROM wtmp WHERE Type = ? AND TTY = '~' AND Logout IS NOT NULL AND Logout >= ? ORDER BY Logout`,
		wtmpdbBootTime, sinceMS*1000)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	for rows.Next() {
		var usec int64
		if err := rows.Scan(&usec); err != nil {
			return nil, false
		}
		out = append(out, SystemEnd{At: usec / 1000, Kind: EndShutdown})
	}
	return out, rows.Err() == nil
}
