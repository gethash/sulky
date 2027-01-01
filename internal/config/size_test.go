package config

import "testing"

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"1": 1, "512KB": 512 << 10, "200MB": 200 << 20, "200 mb": 200 << 20, "1GB": 1 << 30, "2G": 2 << 30, "1GiB": 1 << 30, "10B": 10} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "-1", "MB", "1.5GB", "12XB", "99999999999999TB"} {
		if got, err := ParseSize(in); err == nil {
			t.Errorf("ParseSize(%q) = %d, want an error", in, got)
		}
	}
}

func TestUploadLimits(t *testing.T) {
	var d Daemon
	if d.UploadMaxBytes() != DefaultUploadMax || d.UploadQuotaBytes() != DefaultUploadQuota || d.UploadKeepAge() != DefaultUploadKeep {
		t.Fatalf("defaults: %d %d %v", d.UploadMaxBytes(), d.UploadQuotaBytes(), d.UploadKeepAge())
	}
	d = Daemon{UploadMax: "10MB", UploadQuota: "30MB", UploadKeep: "2d"}
	if d.UploadMaxBytes() != 10<<20 || d.UploadQuotaBytes() != 30<<20 || d.UploadKeepAge().Hours() != 48 || len(d.validateUploads()) != 0 {
		t.Fatalf("set: %d %d %v %v", d.UploadMaxBytes(), d.UploadQuotaBytes(), d.UploadKeepAge(), d.validateUploads())
	}
	for _, bad := range []Daemon{{UploadMax: "lots"}, {UploadQuota: "0"}, {UploadKeep: "soon"}} {
		if len(bad.validateUploads()) == 0 {
			t.Errorf("%+v passed validation", bad)
		}
	}
}
