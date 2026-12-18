package password

import (
	"errors"
	"fmt"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

const (
	MinLength = 8
	MaxLength = 100
)

var (
	ErrInvalidUTF8          = errors.New("password must be valid UTF-8")
	ErrTooShort             = fmt.Errorf("password must be at least %d characters", MinLength)
	ErrTooLong              = fmt.Errorf("password must not exceed %d characters", MaxLength)
	ErrMissingLetterOrDigit = errors.New("password must contain at least one letter and one digit")
	ErrCommon               = errors.New("password is too common or has been compromised")
)

// The shared Nest password policy stores this list in NFC and lowercase.
var blockedPasswords = map[string]struct{}{
	"00000000":                  {},
	"11111111":                  {},
	"111111111111111":           {},
	"12345678":                  {},
	"123456789":                 {},
	"1234567890":                {},
	"123456789012345":           {},
	"1234567890123456":          {},
	"1q2w3e4r":                  {},
	"1q2w3e4r5t":                {},
	"abc12345":                  {},
	"aaaaaaaaaaaaaaaa":          {},
	"admin123":                  {},
	"adminadminadmin":           {},
	"baseball1":                 {},
	"changemechangeme":          {},
	"correcthorsebatterystaple": {},
	"dragon123":                 {},
	"editor123!":                {},
	"football":                  {},
	"iloveyou":                  {},
	"iloveyouiloveyou":          {},
	"letmein1":                  {},
	"letmeinletmein":            {},
	"monkey123":                 {},
	"mypassword123456":          {},
	"p@ssw0rd":                  {},
	"passw0rd":                  {},
	"password":                  {},
	"password1":                 {},
	"password123":               {},
	"passwordpassword":          {},
	"password123456":            {},
	"password123456789":         {},
	"princess":                  {},
	"qwerty123":                 {},
	"qwertyuiop":                {},
	"qwertyuiopasdfgh":          {},
	"sunshine":                  {},
	"superadmin123!":            {},
	"testpassword123!":          {},
	"thisisapassword":           {},
	"thisismypassword":          {},
	"trustno1":                  {},
	"user123!":                  {},
	"welcome1":                  {},
	"welcome123456789":          {},
	"zaq12wsx":                  {},
}

// Validate applies the new-password policy. The normalized value is used only
// for the weak-password lookup; callers hash the supplied password as-is.
func Validate(plaintext string) error {
	if !utf8.ValidString(plaintext) {
		return ErrInvalidUTF8
	}
	length := utf8.RuneCountInString(plaintext)
	if length < MinLength {
		return ErrTooShort
	}
	if length > MaxLength {
		return ErrTooLong
	}

	hasLetter, hasDigit := false, false
	for _, character := range plaintext {
		hasLetter = hasLetter || unicode.IsLetter(character)
		hasDigit = hasDigit || unicode.IsDigit(character)
	}
	var issues []error
	if !hasLetter || !hasDigit {
		issues = append(issues, ErrMissingLetterOrDigit)
	}
	normalized := cases.Lower(language.Und).String(norm.NFC.String(plaintext))
	if _, blocked := blockedPasswords[normalized]; blocked {
		issues = append(issues, ErrCommon)
	}
	if len(issues) == 1 {
		return issues[0]
	}
	return errors.Join(issues...)
}
