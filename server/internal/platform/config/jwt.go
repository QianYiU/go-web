package config

import (
	"crypto/rand"
	"errors"
)

// PrepareAPI is API-only. Workers and bootstrap tools never sign tokens.
// Local ephemeral keys are private to this process and expire on restart.
func (c *Config) PrepareAPI() error {
	for _, secret := range []*string{&c.JWT.Secret, &c.JWT.RefreshSecret} {
		if *secret == "" && c.Environment != "production" {
			*secret = rand.Text() + rand.Text()
		}
		if len(*secret) < 32 {
			return errors.New("JWT_SECRET and JWT_REFRESH_SECRET must each contain at least 32 bytes")
		}
	}
	if c.JWT.Secret == c.JWT.RefreshSecret {
		return errors.New("JWT_SECRET and JWT_REFRESH_SECRET must be distinct")
	}
	return nil
}
