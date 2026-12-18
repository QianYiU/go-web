package seed

import (
	"errors"
	"os"
	"strings"
	"unicode/utf8"

	"go-web/server/internal/shared/identity"
)

type Settings struct {
	production    bool
	demoUsers     string
	adminEmail    string
	adminUsername string
	adminPassword string
}

func LoadSettings(environment string) Settings {
	return settingsFromEnv(environment, os.Getenv)
}

func settingsFromEnv(environment string, getenv func(string) string) Settings {
	return Settings{
		production:    environment == "production",
		demoUsers:     strings.ToLower(strings.TrimSpace(getenv("SEED_CREATE_DEMO_USERS"))),
		adminEmail:    strings.TrimSpace(getenv("SEED_SUPER_ADMIN_EMAIL")),
		adminUsername: strings.TrimSpace(getenv("SEED_SUPER_ADMIN_USERNAME")),
		adminPassword: strings.TrimSpace(getenv("SEED_SUPER_ADMIN_PASSWORD")),
	}
}

type account struct {
	email, username, password, nickname string
	role, department, position          string
	gender                              int32
}

var demoAccounts = []account{
	{email: "admin@example.com", username: "admin", password: "Admin123!", nickname: "系统管理员", role: "admin", department: "tech", position: "cto", gender: 1},
	{email: "user@example.com", username: "user", password: "User123!", nickname: "普通用户", role: "user", department: "tech", position: "engineer", gender: 2},
	{email: "editor@example.com", username: "editor", password: "Editor123!", nickname: "内容编辑", role: "editor", department: "market", position: "market_manager", gender: 1},
}

func (s Settings) createDemo() (bool, error) {
	switch s.demoUsers {
	case "":
		return !s.production, nil
	case "0", "false":
		return false, nil
	case "1", "true":
		if s.production {
			return false, errors.New("SEED_CREATE_DEMO_USERS must be disabled in production")
		}
		return true, nil
	default:
		return false, errors.New("SEED_CREATE_DEMO_USERS must be true, false, 1, or 0")
	}
}

func (s Settings) accounts(includeDemo bool) ([]account, error) {
	if s.adminEmail == "" {
		if s.production {
			return nil, errors.New("SEED_SUPER_ADMIN_EMAIL is required to initialize production")
		}
		s.adminEmail = "superadmin@example.com"
	}
	email, ok := identity.NormalizeEmail(s.adminEmail)
	if !ok {
		return nil, errors.New("SEED_SUPER_ADMIN_EMAIL must be a valid account email")
	}
	s.adminEmail = email
	if s.adminUsername == "" {
		s.adminUsername = "super_admin"
	}
	if !identity.ValidUsername(s.adminUsername) {
		return nil, errors.New("SEED_SUPER_ADMIN_USERNAME must contain 3 to 50 ASCII letters, digits, underscores or hyphens")
	}
	if s.adminPassword == "" {
		if s.production {
			return nil, errors.New("SEED_SUPER_ADMIN_PASSWORD is required to initialize production")
		}
		s.adminPassword = "SuperAdmin123!"
	}
	if !utf8.ValidString(s.adminPassword) {
		return nil, errors.New("SEED_SUPER_ADMIN_PASSWORD must be valid UTF-8")
	}
	if s.production && utf8.RuneCountInString(s.adminPassword) < 16 {
		return nil, errors.New("SEED_SUPER_ADMIN_PASSWORD must contain at least 16 characters in production")
	}
	accounts := []account{{
		email: s.adminEmail, username: s.adminUsername, password: s.adminPassword, nickname: "超级管理员",
		role: "super_admin", department: "hq", position: "ceo", gender: 1,
	}}
	if includeDemo {
		for _, demo := range demoAccounts {
			if demo.email == s.adminEmail || demo.username == s.adminUsername {
				return nil, errors.New("administrator identity conflicts with demo accounts; set SEED_CREATE_DEMO_USERS=false or change the identity")
			}
		}
		accounts = append(accounts, demoAccounts...)
	}
	return accounts, nil
}
