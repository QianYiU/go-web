package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	stdmail "net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-web/server/internal/platform/config"
)

type SMTPOptions = config.SMTP

type SMTP struct {
	opts     SMTPOptions
	from     *stdmail.Address
	replyTo  *stdmail.Address
	tls      *tls.Config
	slots    chan struct{}
	stopping chan struct{}
	mu       sync.Mutex
	closed   bool
	idle     []*smtpConnection
}

// NewSMTP validates transport settings without making a network connection.
func NewSMTP(opts SMTPOptions) (*SMTP, error) {
	s := &SMTP{opts: opts, stopping: make(chan struct{})}
	if !opts.Enabled {
		return s, nil
	}
	if opts.Host == "" || strings.ContainsAny(opts.Host, "/\r\n\t ") || opts.Port < 1 || opts.Port > 65535 {
		return nil, errors.New("enabled SMTP requires a host and a valid port")
	}
	if (opts.User == "") != (opts.Password == "") {
		return nil, errors.New("SMTP username and password must be configured together")
	}
	from, err := stdmail.ParseAddress(opts.FromEmail)
	if err != nil || from.Name != "" || from.Address != opts.FromEmail || !validHeaderValue(opts.FromEmail) || !validHeaderValue(opts.FromName) {
		return nil, errors.New("invalid SMTP From address or display name")
	}
	from.Address, err = asciiDomain(from.Address)
	if err != nil {
		return nil, errors.New("invalid SMTP From domain")
	}
	from.Name = opts.FromName
	s.from = from
	if opts.ReplyTo != "" {
		reply, err := addresses([]string{opts.ReplyTo})
		if err != nil || len(reply) != 1 {
			return nil, errors.New("invalid SMTP Reply-To address")
		}
		s.replyTo = reply[0]
	}
	if opts.MaxConnections <= 0 || opts.MaxMessages <= 0 ||
		opts.ConnectionTimeout <= 0 || opts.GreetingTimeout <= 0 || opts.SocketTimeout <= 0 {
		return nil, errors.New("SMTP connection limits and timeouts must be positive")
	}
	s.slots = make(chan struct{}, opts.MaxConnections)
	s.tls = &tls.Config{ServerName: opts.Host, MinVersion: tls.VersionTLS12}
	return s, nil
}

func (s *SMTP) Enabled() bool { return s != nil && s.opts.Enabled }

// VerifyStartup validates the SMTP greeting, TLS, and optional authentication.
func (s *SMTP) VerifyStartup(ctx context.Context) error {
	if !s.Enabled() || !s.opts.VerifyOnStartup {
		return nil
	}
	return s.Verify(ctx)
}

func (s *SMTP) Verify(ctx context.Context) error {
	conn, release, err := s.acquire(ctx)
	if err != nil {
		return err
	}
	release(conn, true)
	return nil
}

// Close stops new deliveries and closes idle connections. Closed transports
// discard connections when deliveries already in progress finish.
func (s *SMTP) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.stopping)
	for _, conn := range s.idle {
		_ = conn.client.Close()
	}
	s.idle = nil
}

func (s *SMTP) Send(ctx context.Context, message Message) (Result, error) {
	if !s.Enabled() {
		return Result{}, ErrDisabled
	}
	v, err := validateMessage(message)
	if err != nil {
		return Result{}, err
	}
	p, err := compose(v, s.from, s.replyTo)
	if err != nil {
		return Result{}, err
	}
	return s.send(ctx, p, v.recipients)
}

func (s *SMTP) acquire(ctx context.Context) (*smtpConnection, func(*smtpConnection, bool), error) {
	if !s.Enabled() {
		return nil, nil, ErrDisabled
	}
	select {
	case s.slots <- struct{}{}:
	case <-s.stopping:
		return nil, nil, ErrClosed
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}

	s.mu.Lock()
	closed := s.closed
	var conn *smtpConnection
	if n := len(s.idle); n > 0 {
		conn = s.idle[n-1]
		s.idle[n-1] = nil
		s.idle = s.idle[:n-1]
	}
	s.mu.Unlock()
	if closed {
		<-s.slots
		return nil, nil, ErrClosed
	}
	if conn != nil {
		stop := conn.io.use(ctx, s.opts.SocketTimeout)
		err := conn.client.Noop()
		stop()
		if err != nil {
			_ = conn.client.Close()
			conn = nil
		}
	}
	if conn == nil {
		var err error
		conn, err = s.connect(ctx)
		if err != nil {
			<-s.slots
			return nil, nil, err
		}
	}
	return conn, s.release, nil
}

func (s *SMTP) release(conn *smtpConnection, reusable bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if reusable && !s.closed && s.opts.Pool && conn.sent < s.opts.MaxMessages {
		s.idle = append(s.idle, conn)
	} else {
		_ = conn.client.Close()
	}
	<-s.slots
}

type smtpConnection struct {
	client *smtp.Client
	io     *smtpIO
	sent   int
}

// smtpIO bounds socket inactivity per read and write and interrupts them when
// the delivery context is cancelled. It is used by one SMTP session at a time.
type smtpIO struct {
	net.Conn
	ctx     context.Context
	timeout time.Duration
}

func (c *smtpIO) use(ctx context.Context, timeout time.Duration) func() {
	c.ctx = ctx
	c.timeout = timeout
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = c.Conn.SetDeadline(time.Now())
		close(done)
	})
	return func() {
		if !stop() {
			<-done
		}
		_ = c.Conn.SetDeadline(time.Time{})
	}
}

func (c *smtpIO) deadline() time.Time {
	deadline := time.Now().Add(c.timeout)
	if d, ok := c.ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	return deadline
}

func (c *smtpIO) Read(p []byte) (int, error) {
	if err := c.SetReadDeadline(c.deadline()); err != nil {
		return 0, err
	}
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.Conn.Read(p)
}

func (c *smtpIO) Write(p []byte) (int, error) {
	if err := c.SetWriteDeadline(c.deadline()); err != nil {
		return 0, err
	}
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.Conn.Write(p)
}

func (s *SMTP) connect(ctx context.Context) (*smtpConnection, error) {
	connectCtx, cancelConnect := context.WithTimeout(ctx, s.opts.ConnectionTimeout)
	defer cancelConnect()
	socket, err := (&net.Dialer{}).DialContext(connectCtx, "tcp", net.JoinHostPort(s.opts.Host, strconv.Itoa(s.opts.Port)))
	if err != nil {
		return nil, smtpFailure(ctx, "connect", err)
	}
	conn := &smtpIO{Conn: socket}
	var smtpSocket net.Conn = conn
	if s.opts.Secure {
		secured := tls.Client(conn, s.tls)
		stop := conn.use(connectCtx, s.opts.ConnectionTimeout)
		err = secured.HandshakeContext(connectCtx)
		stop()
		if err != nil {
			_ = socket.Close()
			return nil, smtpFailure(ctx, "tls", err)
		}
		smtpSocket = secured
	}

	greetingCtx, cancelGreeting := context.WithTimeout(ctx, s.opts.GreetingTimeout)
	stop := conn.use(greetingCtx, s.opts.GreetingTimeout)
	client, err := smtp.NewClient(smtpSocket, s.opts.Host)
	if err == nil {
		err = client.Hello("localhost")
	}
	stop()
	cancelGreeting()
	if err != nil {
		_ = socket.Close()
		return nil, smtpFailure(ctx, "greeting", err)
	}

	stop = conn.use(ctx, s.opts.SocketTimeout)
	defer stop()
	if !s.opts.Secure {
		switch available, _ := client.Extension("STARTTLS"); {
		case available:
			if err := client.StartTLS(s.tls); err != nil {
				_ = client.Close()
				return nil, smtpFailure(ctx, "tls", err)
			}
		case s.opts.RequireTLS:
			_ = client.Close()
			return nil, &smtpError{stage: "tls-required", permanent: true}
		}
	}
	if s.opts.User != "" {
		if err := s.authenticate(client); err != nil {
			_ = client.Close()
			return nil, smtpFailure(ctx, "auth", err)
		}
	}
	return &smtpConnection{client: client, io: conn}, nil
}

func (s *SMTP) authenticate(client *smtp.Client) error {
	if _, secured := client.TLSConnectionState(); !secured {
		return &smtpError{stage: "auth", permanent: true}
	}
	_, supported := client.Extension("AUTH")
	mechanisms := " " + strings.Join(strings.Fields(strings.ToUpper(supported)), " ") + " "
	switch {
	case strings.Contains(mechanisms, " PLAIN "):
		return client.Auth(smtp.PlainAuth("", s.opts.User, s.opts.Password, s.opts.Host))
	case strings.Contains(mechanisms, " LOGIN "):
		return client.Auth(loginAuth{user: s.opts.User, password: s.opts.Password})
	case strings.Contains(mechanisms, " CRAM-MD5 "):
		return client.Auth(smtp.CRAMMD5Auth(s.opts.User, s.opts.Password))
	default:
		return &smtpError{stage: "auth", permanent: true}
	}
}

type loginAuth struct{ user, password string }

func (a loginAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	return "LOGIN", nil, nil
}

func (a loginAuth) Next(challenge []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(string(challenge))) {
	case "username:":
		return []byte(a.user), nil
	case "password:":
		return []byte(a.password), nil
	default:
		return nil, errors.New("unexpected SMTP LOGIN challenge")
	}
}

type smtpError struct {
	stage     string
	code      int
	permanent bool
}

func (e *smtpError) Error() string {
	if e.code == 0 {
		return "SMTP " + e.stage + " failed"
	}
	return fmt.Sprintf("SMTP %s failed (%d)", e.stage, e.code)
}

func smtpFailure(ctx context.Context, stage string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var failure *smtpError
	if errors.As(err, &failure) {
		return failure
	}
	failure = &smtpError{stage: stage}
	var reply *textproto.Error
	if errors.As(err, &reply) && reply.Code >= 400 && reply.Code <= 599 {
		failure.code = reply.Code
		failure.permanent = reply.Code >= 500
	}
	return failure
}

func describeFailure(address string, err error) (RecipientFailure, bool) {
	failure := RecipientFailure{Recipient: address}
	var smtpFailure *smtpError
	if errors.As(err, &smtpFailure) {
		failure.Stage = smtpFailure.stage
		failure.ResponseCode = smtpFailure.code
		return failure, smtpFailure.permanent
	}
	return failure, false
}

func mailbox(address string) string {
	return strings.TrimSuffix(strings.TrimPrefix((&stdmail.Address{Address: address}).String(), "<"), ">")
}

func (s *SMTP) send(ctx context.Context, message preparedMessage, recipients []string) (Result, error) {
	conn, release, err := s.acquire(ctx)
	if err != nil {
		return Result{}, err
	}
	reusable := false
	defer func() { release(conn, reusable) }()
	defer conn.io.use(ctx, s.opts.SocketTimeout)()

	if err := conn.client.Mail(mailbox(s.from.Address)); err != nil {
		return Result{}, smtpFailure(ctx, "mail", err)
	}
	var result Result
	var inEnvelope []string
	var firstRejection error
	for _, address := range recipients {
		if err := conn.client.Rcpt(address); err != nil {
			err = smtpFailure(ctx, "rcpt", err)
			failure, _ := describeFailure(address, err)
			result.Rejected = append(result.Rejected, failure)
			if failure.ResponseCode == 0 {
				return result, err
			}
			if firstRejection == nil {
				firstRejection = err
			}
			continue
		}
		inEnvelope = append(inEnvelope, address)
	}
	if len(inEnvelope) == 0 {
		reusable = conn.client.Reset() == nil
		return result, firstRejection
	}
	data, err := conn.client.Data()
	if err != nil {
		return result, smtpFailure(ctx, "data", err)
	}
	if _, err := data.Write(message.data); err != nil {
		return result, smtpFailure(ctx, "data", err)
	}
	if err := data.Close(); err != nil {
		return result, smtpFailure(ctx, "data", err)
	}
	conn.sent++
	reusable = true
	result.MessageID = message.id
	result.Accepted = inEnvelope
	return result, nil
}
