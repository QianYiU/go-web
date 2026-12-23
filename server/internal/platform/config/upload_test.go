package config

import "testing"

func TestUploadLimits(t *testing.T) {
	cfg, err := Parse(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	u := cfg.Upload
	if u.MaxFileSize != 1<<30 || u.SimpleMax != 10<<20 || u.ChunkSize != 8<<20 || u.MaxSessions != 10 || u.SessionTTL != 86400 || u.Concurrency != 4 || u.ReserveBytes != 512<<20 || u.ReceiveMS != 300000 {
		t.Fatalf("unexpected upload defaults: %+v", u)
	}
	for key, bad := range map[string]string{
		"UPLOAD_CHUNK_SIZE_BYTES": "20971521", "UPLOAD_SIMPLE_MAX_BYTES": "10485761",
		"UPLOAD_MAX_FILE_SIZE_BYTES": "2147483648", "UPLOAD_SESSION_TTL_SECONDS": "0",
		"UPLOAD_TEMP_FILE_TTL_SECONDS": "359", "UPLOAD_MAX_ACTIVE_SESSIONS": "-1",
		"UPLOAD_MAX_CONCURRENT_REQUESTS": "65", "UPLOAD_RECEIVE_TIMEOUT_MS": "999",
		"UPLOAD_TEMP_DISK_RESERVE_BYTES": "-1", "UPLOAD_CLEANUP_INTERVAL_MS": "0",
	} {
		if _, err := Parse(func(k string) string {
			if k == key {
				return bad
			}
			return ""
		}); err == nil {
			t.Errorf("%s=%s unexpectedly accepted", key, bad)
		}
	}
}
