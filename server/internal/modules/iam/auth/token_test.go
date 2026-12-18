package auth

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"go-web/server/internal/platform/config"
)

func testConfig() config.Config {
	return config.Config{
		Environment: "production", HTTP: config.HTTP{APIPrefix: "v2"},
		JWT: config.JWT{Secret: strings.Repeat("a", 32), RefreshSecret: strings.Repeat("b", 32),
			ExpiresIn: 15 * time.Minute, RefreshExpiresIn: 7 * 24 * time.Hour, RefreshMode: "sliding"},
	}
}

func sign(t *testing.T, claims jwt.MapClaims, method jwt.SigningMethod, secret string) string {
	t.Helper()
	token, err := jwt.NewWithClaims(method, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestAccessClaims(t *testing.T) {
	cfg := testConfig()
	s := &Service{jwt: cfg.JWT}
	claims := jwt.MapClaims{"sub": "9223372036854775807", "sid": uuid.NewString(), "jti": uuid.NewString(), "type": "access", "exp": time.Now().Add(time.Hour).Unix()}
	valid := sign(t, claims, jwt.SigningMethodHS256, cfg.JWT.Secret)
	owner, ok := s.verify(valid, false)
	if !ok || owner.UserID != 9223372036854775807 || owner.SessionID.String() != claims["sid"] {
		t.Fatal("valid claims rejected")
	}
	reject := func(name, raw string) {
		t.Helper()
		for _, logout := range []bool{false, true} {
			if _, ok := s.verify(raw, logout); ok {
				t.Errorf("%s accepted (logout=%t)", name, logout)
			}
		}
	}
	reject("wrong key", sign(t, claims, jwt.SigningMethodHS256, cfg.JWT.RefreshSecret))
	reject("wrong algorithm", sign(t, claims, jwt.SigningMethodHS384, cfg.JWT.Secret))
	reject("not a token", "bad.token")
	for key, values := range map[string][]any{
		"sub": {nil, "", "01", "0", "-1", 42, "9223372036854775808"}, "sid": {nil, strings.ReplaceAll(uuid.NewString(), "-", "_"), "invalid"},
		"jti": {nil, "bad", strings.ReplaceAll(uuid.NewString(), "-", "")}, "type": {nil, "refresh"}, "exp": {nil, "2035-01-01"},
		"nbf": {time.Now().Add(time.Hour).Unix()},
	} {
		for _, value := range values {
			bad := maps.Clone(claims)
			if value == nil {
				delete(bad, key)
			} else {
				bad[key] = value
			}
			reject(key, sign(t, bad, jwt.SigningMethodHS256, cfg.JWT.Secret))
		}
	}
	claims["exp"] = time.Now().Add(-time.Minute).Unix()
	expired := sign(t, claims, jwt.SigningMethodHS256, cfg.JWT.Secret)
	if _, ok := s.verify(expired, false); ok {
		t.Error("expired token authenticated")
	}
	if _, ok := s.verify(expired, true); !ok {
		t.Error("signed expired token cannot end session")
	}
}
