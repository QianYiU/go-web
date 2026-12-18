package auditwrite

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode"
)

func securityParams(e Event) (string, error) {
	// Normalize typed slices, structs and nested maps before walking them.
	// UseNumber avoids rounding 64-bit Snowflake IDs during the round trip.
	data, err := json.Marshal(e.Detail)
	if err != nil {
		return "", err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var detail map[string]any
	if err = dec.Decode(&detail); err != nil {
		return "", err
	}
	if detail == nil {
		detail = make(map[string]any)
	}
	detail["targetId"] = e.TargetID
	redact(detail)
	data, err = json.Marshal(detail)
	return string(data), err
}

func redact(data any) {
	switch data := data.(type) {
	case []any:
		for _, item := range data {
			redact(item)
		}
	case map[string]any:
		for key, value := range data {
			if sensitive(key) {
				data[key] = "******"
			} else {
				redact(value)
			}
		}
	}
}

func sensitive(key string) bool {
	key = strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, key)
	switch key {
	case "apikey", "authorization", "cookie", "setcookie", "verificationcode", "tokenhash":
		return true
	}
	return strings.Contains(key, "password") || strings.HasSuffix(key, "secret") || strings.HasSuffix(key, "token")
}
