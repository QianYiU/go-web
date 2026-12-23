package testutil

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

// ProcessRedis isolates compiled commands and removes their queue metadata
// after all child processes stop. Never enumerate another project's queues.
func ProcessRedis(t testing.TB, queues ...string) (string, asynq.RedisClientOpt) {
	t.Helper()
	cacheDB, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_REDIS_DB"))
	if err != nil || cacheDB < 0 {
		t.Fatal("set the test cache DB")
	}
	taskDB, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_ASYNQ_REDIS_DB"))
	addr := os.Getenv("GO_WEB_TEST_REDIS_ADDR")
	if err != nil || taskDB < 0 || taskDB == cacheDB || addr == "" {
		t.Fatal("set a test Redis address and distinct queue DB")
	}
	prefix := "go-web:cmd:" + uuid.NewString()
	opt := asynq.RedisClientOpt{Addr: addr, Password: os.Getenv("GO_WEB_TEST_REDIS_PASSWORD"), DB: taskDB}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		removeKeys := func(db int, pattern string) {
			client := redis.NewClient(&redis.Options{Addr: addr, Password: opt.Password, DB: db})
			defer client.Close()
			it := client.Scan(ctx, 0, pattern, 100).Iterator()
			var keys []string
			for it.Next(ctx) {
				keys = append(keys, it.Val())
			}
			if err := it.Err(); err != nil {
				t.Error(err)
			}
			if len(keys) > 0 {
				if err := client.Del(ctx, keys...).Err(); err != nil {
					t.Error(err)
				}
			}
		}
		removeKeys(cacheDB, prefix+":*")
		inspector := asynq.NewInspector(opt)
		defer inspector.Close()
		for _, name := range queues {
			queue := prefix + ":" + name
			if err := inspector.DeleteQueue(queue, true); err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
				t.Error(err)
			}
			removeKeys(taskDB, "asynq:{"+queue+"}:*")
		}
	})
	return prefix, opt
}
