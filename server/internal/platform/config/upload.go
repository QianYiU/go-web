package config

import "fmt"

// Upload limits apply per API process. Byte and time units match the environment.
type Upload struct {
	Directory                                                  string
	MaxFileSize, ChunkSize, MaxSessions, SessionTTL, SimpleMax int
	CleanupMS, Concurrency, ReserveBytes, ReceiveMS, TempTTL   int
}

func parseUpload(env lookup) (Upload, error) {
	u := Upload{Directory: env.value("UPLOAD_DIR", "uploads")}
	const maxInt = 1<<31 - 1
	for _, field := range []struct {
		name               string
		target             *int
		fallback, min, max int
	}{
		{"MAX_FILE_SIZE_BYTES", &u.MaxFileSize, 1 << 30, 1, maxInt},
		{"CHUNK_SIZE_BYTES", &u.ChunkSize, 8 << 20, 64 << 10, 20 << 20},
		{"MAX_ACTIVE_SESSIONS", &u.MaxSessions, 10, 1, maxInt},
		{"SESSION_TTL_SECONDS", &u.SessionTTL, 86400, 1, maxInt},
		{"SIMPLE_MAX_BYTES", &u.SimpleMax, 10 << 20, 1, 10 << 20},
		{"CLEANUP_INTERVAL_MS", &u.CleanupMS, 900000, 1, maxInt},
		{"MAX_CONCURRENT_REQUESTS", &u.Concurrency, 4, 1, 64},
		{"TEMP_DISK_RESERVE_BYTES", &u.ReserveBytes, 512 << 20, 0, 1<<53 - 1},
		{"RECEIVE_TIMEOUT_MS", &u.ReceiveMS, 300000, 1000, 3600000},
		{"TEMP_FILE_TTL_SECONDS", &u.TempTTL, 3600, 60, 86400},
	} {
		n, err := env.intValue("UPLOAD_"+field.name, field.fallback, field.min, field.max)
		if err != nil {
			return u, err
		}
		*field.target = n
	}
	if u.TempTTL*1000 < u.ReceiveMS+60000 {
		return u, fmt.Errorf("UPLOAD_TEMP_FILE_TTL_SECONDS must exceed the receive timeout by at least 60 seconds")
	}
	return u, nil
}
