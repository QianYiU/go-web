package core

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

func ManualKey(userID, taskID int64, key string) (string, error) {
	key = strings.TrimSpace(key)
	id, err := uuid.Parse(key)
	if userID <= 0 || taskID <= 0 || err != nil || len(key) != 36 || (id != uuid.Nil && id != uuid.Max && (id.Variant() != uuid.RFC4122 || id.Version() < 1 || id.Version() > 8)) {
		return "", errors.New("manual execution requires a user, task and UUID Idempotency-Key")
	}
	return fmt.Sprintf("manual:%d:%d:%s", userID, taskID, key), nil
}

func ScheduledKey(taskID int64, version int32, at time.Time) (string, error) {
	if taskID <= 0 || version <= 0 || at.IsZero() {
		return "", errors.New("invalid scheduled execution identity")
	}
	return fmt.Sprintf("scheduled:%d:v%d:%d", taskID, version, at.UnixMilli()), nil
}

func JobID(executionKey string) string {
	return fmt.Sprintf("scheduled-%x", sha256.Sum256([]byte(executionKey)))
}
