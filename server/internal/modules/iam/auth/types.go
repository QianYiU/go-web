package auth

import "time"

type loginInput struct {
	Email, Username, Password string
	RememberMe                bool
}

// Only the access token is serialized. All other fields are cookie metadata.
type credentials struct {
	AccessToken string `json:"accessToken"`
	refresh     string
	expires     time.Time
	persistent  bool
}
