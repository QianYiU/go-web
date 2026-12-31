package logging

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Only HTTPFields constructs this type, from parsed JSON and HTTP metadata.
// Sanitize before calling slog, including when a caller supplies its own handler.
type httpFields map[string]any

func HTTPFields(fields map[string]any, route string) any {
	return httpFields(httpRedactor{route: route}.object(fields, 0))
}

type httpRedactor struct{ route string }

const masked = "******"

func (r httpRedactor) private(key string) bool {
	if sensitiveKey(key) || redactValue(key) {
		return true
	}
	switch key {
	case "passwd", "pwd", "passphrase", "otp", "otpcode", "smscode", "captcha", "captchacode",
		"authcode", "resetcode", "verifycode", "pin", "privatekey", "accesskey", "accesskeyid",
		"session", "sessionid", "sid", "idempotencykey", "executionkey", "signature",
		"email", "phone", "mobile", "phonenumber", "mobilephone", "idcard", "ip", "lastloginip",
		"avatar", "filename", "originalname", "filehash", "uploadid", "useragent",
		"errorstack", "errormessage", "errormsg", "stacktrace":
		return true
	case "key", "value":
		return strings.Contains(r.route, "/sys-config")
	case "code":
		return strings.Contains(r.route, "/auth/password-reset") || strings.HasSuffix(r.route, "/auth/login")
	case "params", "result":
		return strings.Contains(r.route, "/operation-log")
	case "url":
		return strings.Contains(r.route, "/file/") || strings.Contains(r.route, "/operation-log")
	}
	return strings.HasSuffix(key, "apikey") || strings.HasSuffix(key, "authorization") ||
		strings.Contains(key, "secret") || strings.Contains(key, "cookie") ||
		strings.Contains(key, "token") && key != "tokenbatchsize"
}

// Free-form filters can carry contact details. Also guard against credentials
// embedded in URLs, serialized text, or validation messages.
var privateText = regexp.MustCompile(`(?i)(bearer\s+\S+|eyJ[\w-]+\.[\w-]+\.[\w-]+|\S+@\S+\.\S+|(?:^|\D)1[3-9]\d{9}(?:\D|$)|/file/download/|(?:password|passwd|secret|token|api[_-]?key|cookie|authorization|verification[_-]?code)["']?\s*[:=])`)

func (r httpRedactor) object(fields map[string]any, depth int) map[string]any {
	out := make(map[string]any, len(fields))
	for k, v := range fields {
		key := strings.ToLower(keyNormalizer.Replace(k))
		if key == "field" && fields["message"] == "Unknown field" {
			out[k] = masked
		} else if privateText.MatchString(k) {
			out["[redacted]"] = masked
		} else if r.private(key) && v != nil {
			out[k] = masked
		} else {
			out[k] = r.value(v, depth+1)
		}
	}
	return out
}

func (r httpRedactor) value(v any, depth int) any {
	if depth >= 128 {
		return "[truncated]"
	}
	switch x := v.(type) {
	case map[string]any:
		return r.object(x, depth)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = r.value(item, depth+1)
		}
		return out
	case []string:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = r.value(item, depth+1)
		}
		return out
	case string:
		if strings.HasPrefix(x, "invalid IANA timezone:") || strings.HasPrefix(x, "invalid cron expression:") ||
			strings.HasPrefix(x, "unknown scheduled task handler:") || privateText.MatchString(x) {
			return masked
		}
		if strings.Contains(x, "://") || strings.HasPrefix(x, "/") {
			return safeURL(x)
		}
		return x
	case nil, bool, json.Number, int, int64:
		return x
	default:
		return masked
	}
}
