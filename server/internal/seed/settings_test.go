package seed

import (
	"strings"
	"testing"
)

func TestSettingsProduction(t *testing.T) {
	for _, tc := range []struct {
		name, email, secret, want string
	}{
		{name: "email required", want: "SEED_SUPER_ADMIN_EMAIL"},
		{name: "invalid email", email: "invalid@local", want: "valid account email"},
		{name: "password required", email: "person@example.com", want: "required"},
		{name: "too short in Unicode code points", email: "person@example.com", secret: strings.Repeat("密", 15), want: "at least 16"},
		{name: "valid", email: " Person@Example.COM ", secret: strings.Repeat("密", 16)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := testSettings("production", map[string]string{
				"SEED_SUPER_ADMIN_EMAIL": tc.email, "SEED_SUPER_ADMIN_USERNAME": " site-owner ", "SEED_SUPER_ADMIN_PASSWORD": tc.secret,
			})
			demo, err := settings.createDemo()
			if demo || err != nil {
				t.Fatalf("production demo default = %v, %v", demo, err)
			}
			accounts, err := settings.accounts(demo)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) || (tc.secret != "" && strings.Contains(err.Error(), tc.secret)) {
					t.Fatal("expected a credential-free configuration error")
				}
				return
			}
			if err != nil || len(accounts) != 1 || accounts[0].email != "person@example.com" || accounts[0].username != "site-owner" || accounts[0].password != tc.secret {
				t.Fatal("custom production account did not match settings")
			}
		})
	}
}

func TestSettingsDemoToggle(t *testing.T) {
	for _, tc := range []struct {
		env, value string
		want, fail bool
	}{
		{env: "development", want: true},
		{env: "development", value: "false"},
		{env: "development", value: " TRUE ", want: true},
		{env: "development", value: "invalid", fail: true},
		{env: "production", value: "0"},
		{env: "production", value: "1", fail: true},
	} {
		settings := testSettings(tc.env, map[string]string{"SEED_CREATE_DEMO_USERS": tc.value})
		got, err := settings.createDemo()
		if got != tc.want || (err != nil) != tc.fail {
			t.Errorf("createDemo(%q, %q) = %v, %v", tc.env, tc.value, got, err)
		}
	}
	settings := testSettings("development", map[string]string{"SEED_SUPER_ADMIN_EMAIL": " ADMIN@EXAMPLE.COM "})
	if _, err := settings.accounts(true); err == nil {
		t.Error("conflicting administrator and demo identity was accepted")
	}
	if _, err := settings.accounts(false); err != nil {
		t.Error("administrator may use a demo address when demo accounts are disabled")
	}
}

func TestAdminLoginIdentity(t *testing.T) {
	for _, username := range []string{"ab", "ops.root", "a b", "站点管理员", strings.Repeat("a", 51)} {
		if _, err := (Settings{adminUsername: username}).accounts(false); err == nil || !strings.Contains(err.Error(), "SEED_SUPER_ADMIN_USERNAME") {
			t.Errorf("login form cannot submit username %q", username)
		}
	}
	for _, email := range []string{"admin@example.c", "admin@host.123", ".admin@example.com", "a..b@example.com", "admin@example..com"} {
		if _, err := (Settings{adminEmail: email}).accounts(false); err == nil || !strings.Contains(err.Error(), "SEED_SUPER_ADMIN_EMAIL") {
			t.Errorf("login schema cannot accept email %q", email)
		}
	}
	for _, username := range []string{"A_-", strings.Repeat("a", 50)} {
		if _, err := (Settings{adminUsername: username, adminEmail: "ops+owner@example.org"}).accounts(false); err != nil {
			t.Fatal(err)
		}
	}
}

func testSettings(environment string, values map[string]string) Settings {
	return settingsFromEnv(environment, func(key string) string { return values[key] })
}
