package service

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"strings"
)

// Linux's wtmp is a file of glibc's struct utmp (<bits/utmp.h>). On amd64
// and arm64 alike it is 384 bytes, little-endian, with 32-bit ut_session
// and ut_tv (__WORDSIZE_TIME64_COMPAT32), so the file reads the same on
// both; sulky reads it in Go, without cgo or `last`.
const (
	wtmpRecord   = 384
	wtmpType     = 0   // int16 ut_type
	wtmpLine     = 8   // char ut_line[32]
	wtmpLineLen  = 32  //
	wtmpUser     = 44  // char ut_user[32]
	wtmpUserLen  = 32  //
	wtmpTvSec    = 340 // int32 ut_tv.tv_sec
	wtmpTvUsec   = 344 // int32 ut_tv.tv_usec
	utBootTime   = 2   // BOOT_TIME
	maxWtmpRead  = 8 << 20
	wtmpShutdown = "shutdown"
)

// parseWtmp returns the shutdowns in raw (whole wtmp records) at or after
// sinceMS (unix ms), oldest first. systemd-update-utmp writes one as
// RUN_LVL with ut_user "shutdown" and ut_line "~" when the system goes
// down; sysvinit's halt writes ut_line "~~". `last -x` shows these as
// "shutdown system down". A crash or power loss writes none; such an end
// stays an error. A trailing partial record is ignored.
func parseWtmp(raw []byte, sinceMS int64) []SystemEnd {
	var out []SystemEnd
	for i := 0; i+wtmpRecord <= len(raw); i += wtmpRecord {
		r := raw[i : i+wtmpRecord]
		typ := int16(binary.LittleEndian.Uint16(r[wtmpType:]))
		user := cString(r[wtmpUser : wtmpUser+wtmpUserLen])
		line := cString(r[wtmpLine : wtmpLine+wtmpLineLen])
		if typ == utBootTime || user != wtmpShutdown || !strings.HasPrefix(line, "~") {
			continue
		}
		// tv_sec is a signed 32-bit field; read unsigned, it lasts until
		// 2106 instead of 2038, as glibc intends for these files.
		sec := int64(binary.LittleEndian.Uint32(r[wtmpTvSec:]))
		usec := int64(binary.LittleEndian.Uint32(r[wtmpTvUsec:]))
		if sec <= 0 || usec >= 1_000_000 {
			continue
		}
		at := sec*1000 + usec/1000
		if at < sinceMS {
			continue
		}
		out = append(out, SystemEnd{At: at, Kind: EndShutdown})
	}
	return out
}

func cString(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// readWtmp returns up to the last max bytes of the wtmp file at path,
// starting at a record boundary, or nil when it cannot be read. The file
// only grows between rotations and the newest records are at its end.
func readWtmp(path string, max int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() < wtmpRecord {
		return nil
	}
	size := st.Size() - st.Size()%wtmpRecord
	start := int64(0)
	if size > max {
		start = size - max + max%wtmpRecord
	}
	buf := make([]byte, size-start)
	if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
		return nil
	}
	return buf
}
