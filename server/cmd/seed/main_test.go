package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"go-web/server/internal/seed"
)

func TestParse(t *testing.T) {
	for _, command := range []string{"", seed.AuthSessionCleanupCommand, seed.LogCleanupCommand} {
		var args []string
		if command != "" {
			args = []string{command}
		}
		got, err := parse(args)
		if err != nil || got != command {
			t.Errorf("parse(%v) = %q, %v", args, got, err)
		}
	}
}

func TestInvalidCommandOmitsArgumentsAndOutput(t *testing.T) {
	const secret = "credential-passed-in-error"
	for _, args := range [][]string{{secret}, {seed.LogCleanupCommand, secret}} {
		var out bytes.Buffer
		err := run(t.Context(), args, &out)
		if !errors.Is(err, usage) || strings.Contains(err.Error(), secret) || out.Len() != 0 {
			t.Fatal("unknown command must only report static usage")
		}
	}
}
