package passwordreset

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"go-web/server/internal/modules/iam/account"
)

const (
	validity        = 10 * time.Minute
	cooldown        = time.Minute
	sendWindow      = time.Hour
	sendsPerWindow  = 5
	codeMaxAttempts = 5
)

var issueScript = redis.NewScript(`
local sends = tonumber(redis.call('GET', KEYS[3]) or '0')
if sends >= tonumber(ARGV[6]) or redis.call('EXISTS', KEYS[2]) == 1 then
    return 0
end
redis.call('HSET', KEYS[1], 'digest', ARGV[1], 'attempts', ARGV[2])
redis.call('EXPIRE', KEYS[1], ARGV[3])
redis.call('SET', KEYS[2], '1', 'EX', ARGV[4])
if redis.call('INCR', KEYS[3]) == 1 then
    redis.call('EXPIRE', KEYS[3], ARGV[5])
end
return 1
`)

var consumeScript = redis.NewScript(`
local digest = redis.call('HGET', KEYS[1], 'digest')
if not digest then return 0 end
if digest == ARGV[1] then
    redis.call('DEL', KEYS[1])
    return 1
end
if redis.call('HINCRBY', KEYS[1], 'attempts', -1) <= 0 then
    redis.call('DEL', KEYS[1])
end
return 0
`)

func newCode() (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", value.Int64()), nil
}

func (s *Service) digest(parts ...string) string {
	mac := hmac.New(sha256.New, s.secret)
	for _, part := range parts {
		mac.Write([]byte(part))
		mac.Write([]byte{0})
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Service) challengeKey(email string) (string, error) {
	return s.cache.Key("password-reset", s.digest("email", email))
}

func (s *Service) codeDigest(email, code string, user account.Credential) string {
	return s.digest("code", email, strconv.FormatInt(user.ID, 10), user.PasswordHash, code)
}

func (s *Service) issue(ctx context.Context, key, digest string) (bool, error) {
	result, err := issueScript.Run(ctx, s.cache.Redis(), []string{key + ":code", key + ":cooldown", key + ":sends"},
		digest, codeMaxAttempts, int(validity.Seconds()), int(cooldown.Seconds()), int(sendWindow.Seconds()), sendsPerWindow).Int64()
	return result == 1, err
}

func (s *Service) consume(ctx context.Context, key, digest string) (bool, error) {
	result, err := consumeScript.Run(ctx, s.cache.Redis(), []string{key + ":code"}, digest).Int64()
	return result == 1, err
}
