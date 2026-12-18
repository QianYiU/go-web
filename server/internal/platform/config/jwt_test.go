package config

import (
	"strings"
	"testing"
)

func TestPrepareAPI(t *testing.T) {
	var local, other Config
	if local.PrepareAPI() != nil || other.PrepareAPI() != nil || local.JWT.Secret == other.JWT.Secret || local.JWT.RefreshSecret == other.JWT.RefreshSecret {
		t.Fatal("expected independent ephemeral keys")
	}
	saved := local.JWT
	if local.PrepareAPI() != nil || saved != local.JWT {
		t.Fatal("regenerated keys")
	}
	prod := Config{Environment: "production"}
	if prod.PrepareAPI() == nil {
		t.Fatal("missing keys")
	}
	prod.JWT.Secret = strings.Repeat("a", 32)
	if prod.PrepareAPI() == nil {
		t.Fatal("missing refresh key")
	}
	prod.JWT.RefreshSecret = prod.JWT.Secret
	if prod.PrepareAPI() == nil {
		t.Fatal("keys reused")
	}
	prod.JWT.RefreshSecret = strings.Repeat("b", 32)
	if err := prod.PrepareAPI(); err != nil {
		t.Fatal(err)
	}
}
