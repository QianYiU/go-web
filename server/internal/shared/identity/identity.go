// Package identity implements the shared login and registration field rules.
package identity

import (
	"regexp"
	"strings"
)

var (
	username = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,50}$`)
	email    = regexp.MustCompile(`^[A-Za-z0-9_'+.-]*[A-Za-z0-9_+-]@([A-Za-z0-9][A-Za-z0-9-]*\.)+[A-Za-z]{2,}$`)
)

func ValidUsername(value string) bool { return username.MatchString(value) }

// NormalizeEmail validates before lowercasing, matching shared accountEmailSchema.
func NormalizeEmail(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) > 255 || strings.HasPrefix(value, ".") || strings.Contains(value, "..") || !email.MatchString(value) {
		return "", false
	}
	return strings.ToLower(value), true
}
