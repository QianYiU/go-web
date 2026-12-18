package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestRefreshCookie(t *testing.T) {
	cfg := testConfig()
	s := New(cfg, nil, nil, nil, nil, nil, nil, nil)
	expiry := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	for _, session := range []credentials{
		{AccessToken: "public", refresh: "private", expires: expiry, persistent: true},
		{AccessToken: "public", refresh: "private", expires: expiry},
		{},
	} {
		writer := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(writer)
		s.writeCookie(ctx, session)
		cookies := writer.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatal("missing cookie")
		}
		c := cookies[0]
		if c.Name != refreshCookie || c.Value != session.refresh || c.Path != "/v2/auth" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
			t.Error("cookie attributes")
		}
		if session.refresh == "" {
			if c.MaxAge >= 0 || !c.Expires.Before(time.Now()) {
				t.Error("cookie not deleted")
			}
			continue
		}
		if session.persistent && !c.Expires.Equal(expiry) || !session.persistent && !c.Expires.IsZero() {
			t.Error("wrong persistence")
		}
		raw, err := json.Marshal(session)
		if err != nil || string(raw) != `{"accessToken":"public"}` {
			t.Fatal("token response leaked extra data")
		}
	}
	for value, want := range map[string]string{"refreshToken=bad%xx": "", "a=a; refreshToken=a%2Db; b=b": "a-b", "a=b": ""} {
		r := httptest.NewRequest("POST", "/v2/auth/refresh", nil)
		r.Header.Set("Cookie", value)
		if readCookie(r) != want {
			t.Errorf("incorrect decoding of %q", value)
		}
	}
}
