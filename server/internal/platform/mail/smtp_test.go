package mail

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	stdmail "net/mail"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeSMTPOptions struct {
	recipient    func(address string, attempt int) int
	data         func(address string, attempt int) int
	greetingGate <-chan struct{}
	dataGate     <-chan struct{}
	tls          *tls.Config
	implicitTLS  bool
	requireAuth  bool
}

type smtpDelivery struct {
	recipients []string
	raw        string
}

type fakeSMTP struct {
	listener net.Listener
	opts     fakeSMTPOptions
	mu       sync.Mutex
	wg       sync.WaitGroup
	stop     chan struct{}
	sockets  map[net.Conn]struct{}
	counts   map[string]int
	opened   int
	auth     int
	requests []string
	messages []smtpDelivery
}

func startFakeSMTP(t *testing.T, opts fakeSMTPOptions) *fakeSMTP {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{listener: listener, opts: opts, stop: make(chan struct{}), sockets: make(map[net.Conn]struct{}), counts: make(map[string]int)}
	f.wg.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			select {
			case <-f.stop:
				f.mu.Unlock()
				_ = conn.Close()
				return
			default:
			}
			f.opened++
			f.sockets[conn] = struct{}{}
			f.mu.Unlock()
			f.wg.Go(func() {
				defer func() {
					_ = conn.Close()
					f.mu.Lock()
					delete(f.sockets, conn)
					f.mu.Unlock()
				}()
				f.serve(conn)
			})
		}
	})
	t.Cleanup(func() {
		close(f.stop)
		_ = listener.Close()
		f.mu.Lock()
		for socket := range f.sockets {
			_ = socket.Close()
		}
		f.mu.Unlock()
		f.wg.Wait()
	})
	return f
}

func (f *fakeSMTP) serve(conn net.Conn) {
	encrypted := f.opts.implicitTLS
	authorized := !f.opts.requireAuth
	if encrypted {
		conn = tls.Server(conn, f.opts.tls)
	}
	if f.opts.greetingGate != nil {
		select {
		case <-f.opts.greetingGate:
		case <-f.stop:
			return
		}
	}
	if _, err := io.WriteString(conn, "220 localhost SMTP\r\n"); err != nil {
		return
	}
	r := bufio.NewReader(conn)
	var recipients []string
	var attempt int
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		reply := "250 OK\r\n"
		switch {
		case strings.HasPrefix(line, "EHLO "):
			reply = "250-localhost\r\n"
			if !encrypted && f.opts.tls != nil {
				reply += "250-STARTTLS\r\n"
			}
			if f.opts.requireAuth {
				reply += "250-AUTH PLAIN\r\n"
			}
			reply += "250 8BITMIME\r\n"
		case line == "STARTTLS":
			if _, err := io.WriteString(conn, "220 start TLS\r\n"); err != nil {
				return
			}
			secured := tls.Server(conn, f.opts.tls)
			if err := secured.Handshake(); err != nil {
				return
			}
			conn, r = secured, bufio.NewReader(secured)
			encrypted = true
			continue
		case strings.HasPrefix(line, "AUTH PLAIN "):
			decoded, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(line, "AUTH PLAIN "))
			if !encrypted || string(decoded) != "\x00user\x00test-password" {
				reply = "535 bad credentials PRIVATE_SMTP_DETAIL\r\n"
			} else {
				authorized = true
				f.mu.Lock()
				f.auth++
				f.mu.Unlock()
				reply = "235 authenticated\r\n"
			}
		case strings.HasPrefix(line, "MAIL FROM:"):
			recipients = nil
			if !authorized {
				reply = "530 authenticate first\r\n"
			}
		case strings.HasPrefix(line, "RCPT TO:<"):
			address := strings.TrimSuffix(strings.TrimPrefix(line, "RCPT TO:<"), ">")
			f.mu.Lock()
			f.requests = append(f.requests, address)
			f.counts[address]++
			attempt = f.counts[address]
			f.mu.Unlock()
			code := 250
			if f.opts.recipient != nil {
				code = f.opts.recipient(address, attempt)
			}
			if code == 250 {
				recipients = append(recipients, address)
			}
			reply = fmt.Sprintf("%d recipient %s PRIVATE_SMTP_DETAIL\r\n", code, address)
		case line == "DATA":
			if len(recipients) == 0 {
				reply = "503 missing recipient\r\n"
				break
			}
			if f.opts.dataGate != nil {
				select {
				case <-f.opts.dataGate:
				case <-f.stop:
					return
				}
			}
			if _, err := io.WriteString(conn, "354 enter data\r\n"); err != nil {
				return
			}
			var data strings.Builder
			for {
				chunk, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if chunk == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(chunk, "."))
			}
			code := 250
			if f.opts.data != nil {
				code = f.opts.data(recipients[0], attempt)
			}
			if code == 0 {
				return
			}
			if code == 250 {
				f.mu.Lock()
				f.messages = append(f.messages, smtpDelivery{append([]string(nil), recipients...), data.String()})
				f.mu.Unlock()
			}
			reply = fmt.Sprintf("%d data response PRIVATE_SMTP_DETAIL\r\n", code)
		case line == "QUIT":
			_, _ = io.WriteString(conn, "221 goodbye\r\n")
			return
		}
		if _, err := io.WriteString(conn, reply); err != nil {
			return
		}
	}
}

func (f *fakeSMTP) options() SMTPOptions {
	return SMTPOptions{
		Enabled: true, Host: "127.0.0.1", Port: f.listener.Addr().(*net.TCPAddr).Port,
		FromEmail: "sender@example.test", FromName: "Mail Bot", ReplyTo: "support@example.test",
		Pool: true, MaxConnections: 5, MaxMessages: 100,
		ConnectionTimeout: time.Second, GreetingTimeout: time.Second, SocketTimeout: time.Second,
	}
}

func (f *fakeSMTP) snapshot() (requests []string, messages []smtpDelivery, opened, auth int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...), append([]smtpDelivery(nil), f.messages...), f.opened, f.auth
}

func smtpForTest(t *testing.T, opts SMTPOptions) *SMTP {
	t.Helper()
	s, err := NewSMTP(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func smtpMessage(t *testing.T, raw string) *stdmail.Message {
	t.Helper()
	msg, err := stdmail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return msg
}

func TestSMTPDirectMIMEAndEnvelope(t *testing.T) {
	fake := startFakeSMTP(t, fakeSMTPOptions{recipient: func(address string, _ int) int {
		if address == "deny@example.test" {
			return 550
		}
		return 250
	}})
	s := smtpForTest(t, fake.options())
	message := Message{
		To:      []string{"Person <Case@EXAMPLE.test>", "again <Case@example.test>", "case@example.test", "user@例子.公司"},
		Cc:      []string{`"quoted user"@example.test`, "deny@example.test"},
		Bcc:     []string{"private@example.test"},
		ReplyTo: "Reply <reply@example.test>", Subject: "测试 mail",
		Text: "Plain text", HTML: "<p>HTML</p>", Headers: map[string]string{"X-Event": "local test"},
	}
	result, err := s.Send(context.Background(), message)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Case@example.test", "case@example.test", "user@xn--fsqu00a.xn--55qx5d", `"quoted user"@example.test`, "private@example.test"}
	if !reflect.DeepEqual(result.Accepted, want) || len(result.Rejected) != 1 || result.Rejected[0] != (RecipientFailure{Recipient: "deny@example.test", Stage: "rcpt", ResponseCode: 550}) {
		t.Fatalf("result = %+v", result)
	}
	_, delivered, _, _ := fake.snapshot()
	if len(delivered) != 1 || !reflect.DeepEqual(delivered[0].recipients, want) {
		t.Fatalf("delivered = %+v", delivered)
	}
	wire := smtpMessage(t, delivered[0].raw)
	if wire.Header.Get("Message-ID") == "" || wire.Header.Get("Message-ID") != result.MessageID ||
		wire.Header.Get("Cc") == "" || wire.Header.Get("Bcc") != "" ||
		!strings.Contains(wire.Header.Get("Reply-To"), "reply@example.test") ||
		wire.Header.Get("X-Event") != "local test" || strings.Contains(delivered[0].raw, "private@example.test") {
		t.Fatalf("headers = %+v", wire.Header)
	}
	decoded, err := (&mime.WordDecoder{}).DecodeHeader(wire.Header.Get("Subject"))
	if err != nil || decoded != message.Subject {
		t.Fatalf("subject = %q, err = %v", decoded, err)
	}
	mediaType, params, err := mime.ParseMediaType(wire.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("MIME = %q, err = %v", mediaType, err)
	}
	mimeReader := multipart.NewReader(wire.Body, params["boundary"])
	for _, want := range []string{message.Text, message.HTML} {
		part, err := mimeReader.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part)
		if err != nil || string(data) != want {
			t.Fatalf("MIME content = %q, err = %v", data, err)
		}
	}
}

func TestSMTPFoldsLongHeaders(t *testing.T) {
	fake := startFakeSMTP(t, fakeSMTPOptions{})
	smtp := smtpForTest(t, fake.options())
	message := Message{
		Text: "Plain text", HTML: "<p>HTML</p>",
		Headers: map[string]string{"X-Detail": strings.Repeat("a", 1_100)},
	}
	for i := range 40 {
		message.To = append(message.To, fmt.Sprintf("Recipient %d <recipient-%d@example.test>", i, i))
		message.Cc = append(message.Cc, fmt.Sprintf("Copy %d <copy-%d@example.test>", i, i))
	}
	message.ReplyTo = strings.Repeat("name", 260) + " <reply@example.test>"
	wantTo, err := stdmail.ParseAddressList(strings.Join(message.To, ", "))
	if err != nil {
		t.Fatal(err)
	}
	wantCc, err := stdmail.ParseAddressList(strings.Join(message.Cc, ", "))
	if err != nil {
		t.Fatal(err)
	}
	wantReply, err := stdmail.ParseAddress(message.ReplyTo)
	if err != nil {
		t.Fatal(err)
	}
	decoder := new(mime.WordDecoder)
	for _, subject := range []string{
		strings.TrimSpace(strings.Repeat("Long ASCII subject ", 55)),
		strings.Repeat("Identifier", 120),
		strings.Repeat("多字节邮件主题", 100),
	} {
		message.Subject = subject
		if _, err := smtp.Send(t.Context(), message); err != nil {
			t.Fatal(err)
		}
		_, deliveries, _, _ := fake.snapshot()
		raw := deliveries[len(deliveries)-1].raw
		headers, _, _ := strings.Cut(raw, "\r\n\r\n")
		for _, line := range strings.Split(headers, "\r\n") {
			if len(line) > preferredHeaderLineLength {
				t.Fatalf("unfolded header line of length %d: %.40s", len(line), line)
			}
		}
		wire := smtpMessage(t, raw)
		for field, want := range map[string]string{"Subject": subject, "X-Detail": message.Headers["X-Detail"]} {
			got, err := decoder.DecodeHeader(wire.Header.Get(field))
			if err != nil || got != want {
				t.Fatalf("%s changed after folding, error = %v", field, err)
			}
		}
		for field, want := range map[string][]*stdmail.Address{"To": wantTo, "Cc": wantCc, "Reply-To": {wantReply}} {
			got, err := wire.Header.AddressList(field)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("%s addresses changed after folding, error = %v", field, err)
			}
		}
	}
}

func TestSMTPPoolLimitsAndDefaultReply(t *testing.T) {
	fake := startFakeSMTP(t, fakeSMTPOptions{})
	opts := fake.options()
	opts.MaxMessages = 2
	s := smtpForTest(t, opts)
	for range 3 {
		if _, err := s.Send(context.Background(), Message{To: []string{"test@example.test"}, Subject: "Pool", HTML: "<p>HTML only</p>"}); err != nil {
			t.Fatal(err)
		}
	}
	_, delivered, connections, _ := fake.snapshot()
	if connections != 2 || len(delivered) != 3 {
		t.Fatalf("connections = %d, deliveries = %d", connections, len(delivered))
	}
	msg := smtpMessage(t, delivered[0].raw)
	if reply := msg.Header.Get("Reply-To"); !strings.Contains(reply, "support@example.test") {
		t.Fatalf("default Reply-To = %q", reply)
	}
	content, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil || strings.TrimSpace(string(content)) != "<p>HTML only</p>" {
		t.Fatalf("HTML body = %q, err = %v", content, err)
	}
}

func testCertificate(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(42), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(cert)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{cert}, PrivateKey: key}}}, pool
}

func TestSMTPTLSAndVerification(t *testing.T) {
	for _, test := range []struct {
		name   string
		secure bool
	}{{"STARTTLS", false}, {"implicit TLS", true}} {
		t.Run(test.name, func(t *testing.T) {
			serverTLS, trusted := testCertificate(t)
			fake := startFakeSMTP(t, fakeSMTPOptions{tls: serverTLS, implicitTLS: test.secure, requireAuth: true})
			opts := fake.options()
			opts.Secure, opts.RequireTLS = test.secure, true
			opts.VerifyOnStartup, opts.User, opts.Password = true, "user", "test-password"
			untrusted := smtpForTest(t, opts)
			if err := untrusted.VerifyStartup(context.Background()); err == nil {
				t.Fatal("untrusted server passed SMTP verification")
			}
			s := smtpForTest(t, opts)
			s.tls.RootCAs = trusted
			if err := s.VerifyStartup(context.Background()); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Send(context.Background(), Message{To: []string{"test@example.test"}, Subject: "TLS", Text: "Hello"}); err != nil {
				t.Fatal(err)
			}
			_, messages, connections, auth := fake.snapshot()
			if len(messages) != 1 || connections != 2 || auth != 1 {
				t.Fatalf("messages = %d, connections = %d, authentication = %d", len(messages), connections, auth)
			}
		})
	}
}

func TestSMTPTimeoutDisabledAndValidation(t *testing.T) {
	disabled := smtpForTest(t, SMTPOptions{})
	if _, err := disabled.Send(context.Background(), Message{}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled SMTP returned %v", err)
	}
	holdGreeting := make(chan struct{})
	fake := startFakeSMTP(t, fakeSMTPOptions{greetingGate: holdGreeting})
	opts := fake.options()
	opts.GreetingTimeout = 40 * time.Millisecond
	s := smtpForTest(t, opts)
	if err := s.VerifyStartup(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, message := range []Message{
		{To: []string{"test@example.test"}, Text: "body", Subject: "x\r\nBcc: bad@example.test"},
		{To: []string{"test@example.test"}, Text: "body", Subject: "x", Headers: map[string]string{"bCC": "bad@example.test"}},
		{To: []string{"test@example.test"}, Text: "body", Subject: "x", Headers: map[string]string{"X-Test": "a\r\nBcc: bad@example.test"}},
	} {
		if _, err := s.Send(context.Background(), message); err == nil {
			t.Fatalf("invalid message passed validation: %+v", message)
		}
	}
	if _, _, connections, _ := fake.snapshot(); connections != 0 {
		t.Fatalf("optional verify or validation opened %d connections", connections)
	}
	if err := s.Verify(context.Background()); err == nil || !strings.Contains(err.Error(), "greeting") {
		t.Fatalf("stalled greeting returned %v", err)
	}

	plain := startFakeSMTP(t, fakeSMTPOptions{})
	opts = plain.options()
	opts.RequireTLS = true
	required := smtpForTest(t, opts)
	if err := required.Verify(context.Background()); err == nil || !strings.Contains(err.Error(), "tls-required") {
		t.Fatalf("missing STARTTLS returned %v", err)
	}
}

func TestResetSenderBoundedAndDrains(t *testing.T) {
	release := make(chan struct{})
	fake := startFakeSMTP(t, fakeSMTPOptions{dataGate: release})
	opts := fake.options()
	opts.MaxConnections = 2
	s := smtpForTest(t, opts)
	reset := NewResetSender(s, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = reset.Shutdown(ctx)
	})
	for i := range resetWorkers {
		if err := reset.Submit(fmt.Sprintf("account%d@example.test", i), "012345"); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, 2*time.Second, func() bool {
		requests, _, _, _ := fake.snapshot()
		return len(requests) == resetWorkers
	})
	for i := range resetBuffer {
		if err := reset.Submit(fmt.Sprintf("queued%d@example.test", i), "012345"); err != nil {
			t.Fatal(err)
		}
	}
	if err := reset.Submit("over-capacity@example.test", "012345"); !errors.Is(err, ErrResetBusy) {
		t.Fatalf("full sender returned %v", err)
	}
	_, delivered, connections, _ := fake.snapshot()
	if len(delivered) != 0 || connections != opts.MaxConnections {
		t.Fatalf("before release: deliveries = %d, connections = %d", len(delivered), connections)
	}
	close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := reset.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	_, delivered, _, _ = fake.snapshot()
	if len(delivered) != resetBuffer+resetWorkers {
		t.Fatalf("drained deliveries = %d", len(delivered))
	}
	msg := smtpMessage(t, delivered[0].raw)
	body, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil || !strings.Contains(string(body), "Verification code: 012345") || !strings.Contains(string(body), "10 minutes") {
		t.Fatalf("unexpected reset email body, err = %v", err)
	}
	if err := reset.Submit("closed@example.test", "012345"); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed sender returned %v", err)
	}
}

func waitFor(t *testing.T, timeout time.Duration, ready func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if ready() {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for expected state")
		case <-ticker.C:
		}
	}
}

func TestResetShutdownJoinsCancelledDelivery(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	fake := startFakeSMTP(t, fakeSMTPOptions{dataGate: gate})
	s := smtpForTest(t, fake.options())
	reset := NewResetSender(s, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer reset.Shutdown(ctx)
	defer cancel()
	if err := reset.Submit("draining@example.test", "012345"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Second, func() bool {
		requests, _, _, _ := fake.snapshot()
		return len(requests) == 1
	})
	cancel()
	if err := reset.Shutdown(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected shutdown error: %v", err)
	}
	select {
	case <-reset.done:
	default:
		t.Fatal("SMTP delivery outlived shutdown")
	}
	if len(s.slots) != 0 {
		t.Fatal("delivery still holds SMTP connection")
	}
}
