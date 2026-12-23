package app_test

import (
	"bytes"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

const resetRecipient = "member@example.org"

func resetMailbox(t *testing.T) ([]string, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	codes := make(chan string, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(codes)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			readResetMail(t, conn, codes)
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-done
	})
	return []string{
		"SMTP_ENABLED=true", "SMTP_HOST=127.0.0.1", "SMTP_PORT=" + strconv.Itoa(listener.Addr().(*net.TCPAddr).Port),
		"SMTP_FROM_EMAIL=reset@example.org", "SMTP_USER=", "SMTP_PASSWORD=", "SMTP_REPLY_TO=",
		"SMTP_SECURE=false", "SMTP_REQUIRE_TLS=false", "SMTP_POOL=false", "SMTP_VERIFY_ON_STARTUP=false",
	}, codes
}

func readResetMail(t *testing.T, conn net.Conn, codes chan<- string) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	proto := textproto.NewConn(conn)
	if proto.PrintfLine("220 localhost SMTP") != nil {
		return
	}
	var recipient string
	for {
		line, err := proto.ReadLine()
		if err != nil {
			return
		}
		reply := "250 OK"
		switch {
		case strings.HasPrefix(line, "EHLO "), strings.HasPrefix(line, "HELO "):
			reply = "250 localhost"
		case strings.HasPrefix(line, "MAIL FROM:"):
			recipient = ""
		case strings.HasPrefix(line, "RCPT TO:<"):
			recipient = strings.TrimSuffix(strings.TrimPrefix(line, "RCPT TO:<"), ">")
		case line == "DATA":
			if proto.PrintfLine("354 End with a dot") != nil {
				return
			}
			data, err := proto.ReadDotBytes()
			if err != nil {
				return
			}
			code := verificationCode(data)
			if recipient != resetRecipient || code == "" {
				t.Error("SMTP did not receive a verification code for the expected test recipient")
				reply = "550 Unexpected reset email"
			} else {
				select {
				case codes <- code:
				default:
					t.Error("SMTP received too many reset emails")
				}
			}
		case line == "QUIT":
			_ = proto.PrintfLine("221 Goodbye")
			return
		}
		if proto.PrintfLine("%s", reply) != nil {
			return
		}
	}
}

var resetCodeLine = regexp.MustCompile(`(?m)Verification code: ([0-9]{6})$`)

func verificationCode(data []byte) string {
	message, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		return ""
	}
	match := resetCodeLine.FindSubmatch(body)
	if len(match) != 2 {
		return ""
	}
	return string(match[1])
}

func (a *liveAPI) resetByEmail(codes <-chan string) {
	a.t.Helper()
	admin, adminCookie := a.token, a.cookie
	defer func() { a.token, a.cookie = admin, adminCookie }()
	oldLogin := jsonBody(map[string]string{"email": resetRecipient, "password": "Changed9-Test"})
	sessions := make([]struct {
		token  string
		cookie *http.Cookie
	}, 2)
	for i := range sessions {
		a.token, a.cookie = "", nil
		a.ok("POST /auth/login", "", oldLogin)
		a.ok("GET /auth/me", "", "")
		sessions[i].token, sessions[i].cookie = a.token, a.cookie
	}
	a.token, a.cookie = "", nil
	if a.ok("POST /auth/password-reset/code", "", `{"email":"unknown-reset@example.org"}`) != nil ||
		a.ok("POST /auth/password-reset/code", "", `{"email":" Member@EXAMPLE.ORG "}`) != nil {
		a.t.Fatal("reset code requests must return null data")
	}
	var code string
	select {
	case code = <-codes:
		if code == "" {
			a.t.Fatal("SMTP mailbox closed before receiving verification code")
		}
	case <-time.After(5 * time.Second):
		a.t.Fatal("timed out waiting for the password reset email")
	}
	const newPassword = "Reset9-Changed-Test"
	reset := func(code string) string {
		return jsonBody(map[string]string{"email": resetRecipient, "verificationCode": code, "password": newPassword})
	}
	wrong := "000000"
	if code == wrong {
		wrong = "000001"
	}
	a.call("POST /auth/password-reset", "", reset(wrong), 400)
	if a.ok("POST /auth/password-reset", "", reset(code)) != nil {
		a.t.Fatal("password reset must return null data")
	}
	a.call("POST /auth/password-reset", "", reset(code), 400)
	// The two code requests and three reset requests above count toward
	// separate IP limits. Even an invalid body passes through the limiter.
	for _, tc := range []struct {
		path      string
		remaining int
	}{
		{"/auth/password-reset/code", 10 - 2},
		{"/auth/password-reset", 30 - 3},
	} {
		for range tc.remaining {
			a.call("POST "+tc.path, "", "{}", 400)
		}
		a.call("POST "+tc.path, "", "{}", 429)
	}
	for _, session := range sessions {
		a.token, a.cookie = session.token, session.cookie
		a.call("GET /auth/me", "", "", 401)
		a.call("POST /auth/refresh", "", "", 401)
	}
	a.token, a.cookie = "", nil
	a.call("POST /auth/login", "", oldLogin, 401)
	a.ok("POST /auth/login", "", jsonBody(map[string]string{"email": resetRecipient, "password": newPassword}))
}
