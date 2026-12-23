package account

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/identity"
)

// Only the six self-service fields are allowed. Empty optional strings
// are omitted by the shared schema, while JSON null is not a string.
func (p *UpdateProfileInput) UnmarshalJSON(data []byte) error {
	var fields adminform.Object
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return errors.New("invalid profile")
	}
	out, err := DecodeProfileFields(fields)
	if err == nil {
		*p = out
	}
	return err
}

func DecodeProfileFields(fields adminform.Object) (UpdateProfileInput, error) {
	var out UpdateProfileInput
	text := map[string]**string{"email": &out.Email, "username": &out.Username, "nickname": &out.Nickname, "phone": &out.Phone, "avatar": &out.Avatar}
	for key := range fields {
		if key == "gender" {
			gender, err := fields.Int(key, 0, 2)
			if err != nil {
				return UpdateProfileInput{}, err
			}
			out.Gender = gender
			continue
		}
		dst, ok := text[key]
		if !ok {
			return UpdateProfileInput{}, adminform.Invalid(key, "Unknown field")
		}
		v, err := fields.String(key)
		if err != nil {
			return UpdateProfileInput{}, err
		}
		if key == "username" || *v != "" {
			*dst = v
		}
	}
	return out, nil
}

func (in UpdateProfileInput) Apply(u db.User) (db.AccountUpdateProfileParams, error) {
	p := db.AccountUpdateProfileParams{ID: u.ID, Email: u.Email, Username: u.Username, Nickname: u.Nickname, Phone: u.Phone, Avatar: u.Avatar, Gender: u.Gender}
	if in.Email != nil && *in.Email != "" {
		email, ok := identity.NormalizeEmail(*in.Email)
		if !ok {
			return p, invalid("email", "Invalid email format")
		}
		p.Email = email
	}
	if in.Username != nil {
		if !identity.ValidUsername(*in.Username) {
			return p, invalid("username", "Invalid username")
		}
		p.Username = *in.Username
	}
	if in.Gender != nil {
		if *in.Gender < 0 || *in.Gender > 2 {
			return p, invalid("gender", "Invalid gender")
		}
		p.Gender = *in.Gender
	}
	for _, f := range []struct {
		key   string
		value *string
		dest  *pgtype.Text
		max   int
	}{
		{"nickname", in.Nickname, &p.Nickname, 50}, {"phone", in.Phone, &p.Phone, 20}, {"avatar", in.Avatar, &p.Avatar, 500},
	} {
		if f.value == nil || *f.value == "" {
			continue
		}
		v := *f.value
		length := httpx.Length(v)
		if f.key == "phone" {
			length = utf8.RuneCountInString(v)
		}
		if length > f.max || strings.ContainsRune(v, 0) || !utf8.ValidString(v) {
			return p, invalid(f.key, "Invalid profile field")
		}
		*f.dest = pgtype.Text{String: v, Valid: true}
	}
	return p, nil
}
