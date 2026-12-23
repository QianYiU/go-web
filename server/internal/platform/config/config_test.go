package config

import (
	"strings"
	"testing"
	"time"
)

func env(values map[string]string) func(string) string {
	return func(k string) string { return values[k] }
}

func TestDefaultsWithoutDotEnv(t *testing.T) {
	c, err := Parse(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !c.HTTP.SwaggerEnabled || c.OutboxRetentionDays != 30 || c.WorkerHealthPort != 0 || c.Environment != "development" || c.HTTP.Addr != "127.0.0.1:3000" || c.HTTP.APIPrefix != "api" || c.Database.URL != "" || c.Redis.DB != 0 || c.Redis.AsynqDB != 1 || c.Redis.Prefix != "go-web:development" || c.JWT.Secret != "" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestValidation(t *testing.T) {
	cases := []struct{ key, value, want string }{
		{"REDIS_DB", "1", "ASYNQ_REDIS_DB"},
		{"REDIS_DB", "x", "REDIS_DB"},
		{"TRUST_PROXY_CIDRS", "bad", "TRUST_PROXY_CIDRS"},
		{"CORS_ORIGINS", "https://example.test/path", "CORS_ORIGINS"},
		{"JWT_SECRET", "short", "JWT_SECRET"},
		{"JWT_EXPIRES_IN", "1y", "JWT_EXPIRES_IN"},
		{"LOG_COMPRESS", "perhaps", "LOG_COMPRESS"},
		{"SWAGGER_ENABLED", "nope", "SWAGGER_ENABLED"},
		{"SCHEDULED_TASK_OUTBOX_RETENTION_DAYS", "0", "SCHEDULED_TASK_OUTBOX_RETENTION_DAYS"},
		{"SCHEDULED_TASK_OUTBOX_RETENTION_DAYS", "3651", "SCHEDULED_TASK_OUTBOX_RETENTION_DAYS"},
		{"WORKER_HEALTH_PORT", "65536", "WORKER_HEALTH_PORT"},
		{"API_PREFIX", "admin:*", "API_PREFIX"},
		{"REDIS_PREFIX", "go-web:../other", "REDIS_PREFIX"},
		{"REDIS_PREFIX", "go-web:*", "REDIS_PREFIX"},
	}
	for _, tc := range cases {
		t.Run(tc.key+tc.value, func(t *testing.T) {
			_, err := Parse(env(map[string]string{tc.key: tc.value}))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestExplicitValues(t *testing.T) {
	c, err := Parse(env(map[string]string{"APP_ENV": "production", "API_PREFIX": "/v1/", "CORS_ORIGINS": "https://one.test,https://two.test", "TRUST_PROXY_CIDRS": "10.0.0.0/8,127.0.0.1", "JWT_EXPIRES_IN": "2h"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.APIPrefix != "v1" || c.Redis.Prefix != "go-web:production" || len(c.HTTP.CORSOrigins) != 2 || len(c.HTTP.TrustedProxyCIDRs) != 2 || c.JWT.ExpiresIn != 2*time.Hour {
		t.Fatalf("unexpected config: %+v", c)
	}
}

func TestProcessDefaultsAndOverrides(t *testing.T) {
	for process, want := range map[Process]int{API: 1, Worker: 2, Seed: 3} {
		c, err := parseFor(env(nil), process)
		if err != nil || c.Snowflake.DatacenterID != 1 || c.Snowflake.WorkerID != want || c.PasswordHashWriteMode != "legacy" {
			t.Fatalf("defaults for %d: %v %v", process, c.Snowflake, err)
		}
		c, err = parseFor(env(map[string]string{"SNOWFLAKE_DATACENTER_ID": "0", "SNOWFLAKE_WORKER_ID": "31", "PASSWORD_HASH_WRITE_MODE": "scrypt-v1"}), process)
		if err != nil || c.Snowflake.DatacenterID != 0 || c.Snowflake.WorkerID != 31 || c.PasswordHashWriteMode != "scrypt-v1" {
			t.Fatalf("overrides for %d: %v %v", process, c.Snowflake, err)
		}
	}
	for k, v := range map[string]string{"SNOWFLAKE_DATACENTER_ID": "-1", "SNOWFLAKE_WORKER_ID": "32", "PASSWORD_HASH_WRITE_MODE": "bcrypt"} {
		if _, err := Parse(env(map[string]string{k: v})); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("expected %s error, got %v", k, err)
		}
	}
}

func TestSMTP(t *testing.T) {
	c, err := Parse(env(nil))
	sm := c.SMTP
	if err != nil || sm.Enabled || sm.Port != 587 || !sm.RequireTLS || sm.Secure || !sm.Pool || sm.MaxConnections != 5 || sm.MaxMessages != 100 || sm.ConnectionTimeout != 10*time.Second || sm.GreetingTimeout != 10*time.Second || sm.SocketTimeout != 20*time.Second || sm.VerifyOnStartup || sm.FromName != "YIU" {
		t.Fatalf("unexpected SMTP defaults: %v", err)
	}
	values := map[string]string{"SMTP_ENABLED": "1", "SMTP_HOST": "localhost", "SMTP_PORT": "465", "SMTP_SECURE": "true", "SMTP_USER": " user ", "SMTP_PASSWORD": " secret ", "SMTP_FROM_EMAIL": "from@example.org", "SMTP_REPLY_TO": "reply@example.org", "SMTP_VERIFY_ON_STARTUP": "true", "SMTP_SOCKET_TIMEOUT_MS": "123"}
	c, err = Parse(env(values))
	if err != nil || !c.SMTP.Enabled || c.SMTP.Port != 465 || !c.SMTP.Secure || c.SMTP.User != "user" || c.SMTP.Password != " secret " || !c.SMTP.VerifyOnStartup || c.SMTP.SocketTimeout != 123*time.Millisecond {
		t.Fatal("invalid explicit SMTP settings", err)
	}
	for k, v := range map[string]string{"SMTP_HOST": "", "SMTP_USER": "", "SMTP_PASSWORD": "", "SMTP_FROM_EMAIL": "", "SMTP_REPLY_TO": "Test <a@invalid.example>", "SMTP_PORT": "0", "SMTP_SOCKET_TIMEOUT_MS": "-1", "SMTP_FROM_NAME": "name\r\nBCC: x@example.org", "SMTP_POOL": "maybe", "SMTP_MAX_CONNECTIONS": "0"} {
		old := values[k]
		values[k] = v
		if _, err := Parse(env(values)); err == nil || !strings.Contains(err.Error(), k) || strings.Contains(err.Error(), "secret") {
			t.Errorf("expected safe %s error, got %v", k, err)
		}
		values[k] = old
	}
}

func TestCORSOriginPresence(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		set  bool
		want string
	}{
		{"", false, "*"},
		{"", true, ""},
		{"  , ", true, ""},
		{"*", true, "*"},
		{" https://a.test, https://b.test ", true, "https://a.test,https://b.test"},
	} {
		cfg, err := parseEnv(func(key string) (string, bool) {
			if key == "CORS_ORIGINS" {
				return tc.raw, tc.set
			}
			return "", false
		}, API)
		if err != nil || strings.Join(cfg.HTTP.CORSOrigins, ",") != tc.want {
			t.Errorf("origins %q set=%t: got %v, %v", tc.raw, tc.set, cfg.HTTP.CORSOrigins, err)
		}
	}
}
