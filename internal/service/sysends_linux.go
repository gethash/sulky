package service

import (
	"context"
	"time"
)

// wtmpPath is where glibc systems log logins, boots and shutdowns;
// wtmpdbPath where wtmpdb keeps them on systems that dropped wtmp (Debian
// 13 and later may, openSUSE does).
const (
	wtmpPath   = "/var/log/wtmp"
	wtmpdbPath = "/var/lib/wtmpdb/wtmp.db"
)

// systemEnds reads the shutdowns of the last 30 days from wtmp, or from
// wtmpdb on a system that keeps only that; nothing when neither can be
// read (a container).
func systemEnds(ctx context.Context, _ string) []SystemEnd {
	since := time.Now().Add(-EndsSince).UnixMilli()
	if raw := readWtmp(wtmpPath, maxWtmpRead); raw != nil {
		return parseWtmp(raw, since)
	}
	ends, _ := readWtmpdb(ctx, wtmpdbPath, since)
	return ends
}
