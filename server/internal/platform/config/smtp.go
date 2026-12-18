package config

import (
	"fmt"
	"net/mail"
	"strings"
	"time"
)

type SMTP struct {
	Enabled, Secure, RequireTLS                       bool
	Host                                              string
	Port                                              int
	User, Password                                    string
	FromEmail, FromName, ReplyTo                      string
	Pool                                              bool
	MaxConnections, MaxMessages                       int
	ConnectionTimeout, GreetingTimeout, SocketTimeout time.Duration
	VerifyOnStartup                                   bool
}

func parseSMTP(env lookup) (SMTP, error) {
	opts := SMTP{
		Host: env.value("SMTP_HOST", ""), User: env.value("SMTP_USER", ""), Password: env("SMTP_PASSWORD"),
		FromEmail: env.value("SMTP_FROM_EMAIL", ""), FromName: env.value("SMTP_FROM_NAME", "YIU"), ReplyTo: env.value("SMTP_REPLY_TO", ""),
	}
	for _, item := range []struct {
		key      string
		target   *bool
		fallback bool
	}{
		{"SMTP_ENABLED", &opts.Enabled, false},
		{"SMTP_SECURE", &opts.Secure, false},
		{"SMTP_REQUIRE_TLS", &opts.RequireTLS, true},
		{"SMTP_POOL", &opts.Pool, true},
		{"SMTP_VERIFY_ON_STARTUP", &opts.VerifyOnStartup, false},
	} {
		v, err := env.boolValue(item.key, item.fallback)
		if err != nil {
			return opts, err
		}
		*item.target = v
	}
	var err error
	if opts.Port, err = env.intValue("SMTP_PORT", 587, 1, 65535); err != nil {
		return opts, err
	}
	if opts.MaxConnections, err = env.intValue("SMTP_MAX_CONNECTIONS", 5, 1, 2147483647); err != nil {
		return opts, err
	}
	if opts.MaxMessages, err = env.intValue("SMTP_MAX_MESSAGES", 100, 1, 2147483647); err != nil {
		return opts, err
	}
	for _, item := range []struct {
		key    string
		target *time.Duration
		ms     int
	}{
		{"SMTP_CONNECTION_TIMEOUT_MS", &opts.ConnectionTimeout, 10000},
		{"SMTP_GREETING_TIMEOUT_MS", &opts.GreetingTimeout, 10000},
		{"SMTP_SOCKET_TIMEOUT_MS", &opts.SocketTimeout, 20000},
	} {
		ms, err := env.intValue(item.key, item.ms, 1, 2147483647)
		if err != nil {
			return opts, err
		}
		*item.target = time.Duration(ms) * time.Millisecond
	}
	if strings.ContainsAny(opts.FromName, "\r\n\x00") {
		return opts, fmt.Errorf("invalid SMTP_FROM_NAME")
	}
	for key, address := range map[string]string{"SMTP_FROM_EMAIL": opts.FromEmail, "SMTP_REPLY_TO": opts.ReplyTo} {
		if address == "" {
			continue
		}
		parsed, err := mail.ParseAddress(address)
		if err != nil || parsed.Address != address {
			return opts, fmt.Errorf("%s must be a single email address", key)
		}
	}
	if opts.Enabled {
		if opts.Host == "" || strings.ContainsAny(opts.Host, "\r\n\x00 /") {
			return opts, fmt.Errorf("SMTP_HOST is required when SMTP is enabled")
		}
		if opts.FromEmail == "" {
			return opts, fmt.Errorf("SMTP_FROM_EMAIL is required when SMTP is enabled")
		}
		if (opts.User == "") != (opts.Password == "") {
			return opts, fmt.Errorf("set both SMTP_USER and SMTP_PASSWORD or neither")
		}
	}
	return opts, nil
}
