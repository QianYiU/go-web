package sysconfig

import (
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
)

const RegisterEnabledKey = "sys.account.registerEnabled"

// ReadOnlyReason also supplies the reason returned by the configuration API.
func ReadOnlyReason(key string) string {
	switch key {
	case "sys.app.name":
		return "Reserved setting. Changing it does not affect the running application."
	case "sys.app.version":
		return "Reserved setting. The application version comes from the build."
	case "sys.upload.maxSize":
		return "Reserved setting. Upload limits come from server environment settings."
	case "sys.user.defaultPassword":
		return "Reserved setting. User creation requires an explicit password."
	case "sys.login.captchaEnabled":
		return "Reserved setting. Login captcha is not implemented."
	default:
		return ""
	}
}

func protectedKey(key string) bool {
	return key == RegisterEnabledKey || ReadOnlyReason(key) != ""
}

func applyUpdate(current db.SysConfig, input UpdateInput) (db.SysConfig, []string, error) {
	if input.Key != nil && *input.Key != current.Key {
		if protectedKey(current.Key) || protectedKey(*input.Key) {
			return db.SysConfig{}, nil, businessError("This configuration key is reserved")
		}
		if current.IsBuiltIn {
			return db.SysConfig{}, nil, businessError("Cannot rename a built-in config")
		}
	}
	if current.IsBuiltIn && input.Type != nil && *input.Type != current.Type {
		return db.SysConfig{}, nil, businessError("Cannot change a built-in config type")
	}
	if ReadOnlyReason(current.Key) != "" {
		return db.SysConfig{}, nil, businessError("This configuration is read-only")
	}
	if current.Key == RegisterEnabledKey {
		if current.Type != "boolean" || (input.Type != nil && *input.Type != "boolean") {
			return db.SysConfig{}, nil, businessError("Registration setting type must be boolean")
		}
		if input.Value != nil && *input.Value != "true" && *input.Value != "false" {
			return db.SysConfig{}, nil, businessError("Registration setting must be true or false")
		}
	}
	fields := make([]string, 0, 5)
	for _, field := range []struct {
		name   string
		input  *string
		target *string
	}{
		{"name", input.Name, &current.Name},
		{"key", input.Key, &current.Key},
		{"value", input.Value, &current.Value},
		{"type", input.Type, &current.Type},
	} {
		if field.input != nil {
			*field.target = *field.input
			fields = append(fields, field.name)
		}
	}
	if input.Desc != nil {
		fields = append(fields, "desc")
		if *input.Desc != "" {
			current.Desc = pgtype.Text{String: *input.Desc, Valid: true}
		}
	}
	return current, fields, nil
}
