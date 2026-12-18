package password

import (
	"errors"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  error
	}{
		{"short", "short12", ErrTooShort},
		{"minimum", "eightch1", nil},
		{"spaces", "lowercase words with 2 spaces", nil},
		{"no digit", "lowercase words with spaces", ErrMissingLetterOrDigit},
		{"superscript is not decimal", "lowercase²", ErrMissingLetterOrDigit},
		{"no letter", "90147268352?", ErrMissingLetterOrDigit},
		{"count code points", strings.Repeat("𐐀", 99) + "２", nil},
		{"excess code points", strings.Repeat("密", 100) + "２", ErrTooLong},
		{"common", "password", ErrCommon},
		{"common uppercase", "SuperAdmin123!", ErrCommon},
		{"common passphrase", "correcthorsebatterystaple", ErrCommon},
		{"NFC before lowercase", "monKey123", ErrCommon},
		{"Unicode lowercase expansion", "letmeİn1", nil},
		{"no trimming", " password1 ", nil},
		{"invalid UTF-8", "password1\xff", ErrInvalidUTF8},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Validate(tc.input); !errors.Is(got, tc.want) {
				t.Fatalf("Validate(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}
