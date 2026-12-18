package mail

import (
	"context"
	"errors"
	"log/slog"
	stdmail "net/mail"
	"sync"
	"time"
)

var ErrResetBusy = errors.New("SMTP password reset sender is busy")

const (
	resetWorkers    = 2
	resetBuffer     = 32
	resetSendWindow = time.Minute
)

type ResetSender struct {
	smtp   *SMTP
	logger *slog.Logger
	ctx    context.Context
	cancel context.CancelFunc
	jobs   chan resetMessage
	done   chan struct{}
	mu     sync.Mutex
	closed bool
}

type resetMessage struct {
	address  string
	code     string
	deadline time.Time
}

func NewResetSender(smtp *SMTP, logger *slog.Logger) *ResetSender {
	if logger == nil {
		logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &ResetSender{
		smtp: smtp, logger: logger, ctx: ctx, cancel: cancel,
		jobs: make(chan resetMessage, resetBuffer), done: make(chan struct{}),
	}
	if !s.Enabled() {
		close(s.done)
		return s
	}
	var workers sync.WaitGroup
	for range resetWorkers {
		workers.Go(func() {
			for job := range s.jobs {
				if s.ctx.Err() == nil {
					s.send(job)
				}
			}
		})
	}
	go func() {
		workers.Wait()
		close(s.done)
	}()
	return s
}

func (s *ResetSender) Enabled() bool { return s != nil && s.smtp.Enabled() }

// Submit places the code in a bounded process-local buffer and returns
// immediately. Password reset handlers keep submission outcomes private.
func (s *ResetSender) Submit(email, code string) error {
	if !s.Enabled() {
		return ErrDisabled
	}
	address, err := stdmail.ParseAddress(email)
	if err != nil || address.Name != "" || address.Address != email || !validHeaderValue(email) {
		return errors.New("invalid password reset email address")
	}
	if len(code) != 6 {
		return errors.New("invalid password reset code")
	}
	for _, digit := range code {
		if digit < '0' || digit > '9' {
			return errors.New("invalid password reset code")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	select {
	case s.jobs <- resetMessage{address: email, code: code, deadline: time.Now().Add(resetSendWindow)}:
		return nil
	default:
		return ErrResetBusy
	}
}

func (s *ResetSender) send(job resetMessage) {
	ctx, cancel := context.WithDeadline(s.ctx, job.deadline)
	defer cancel()
	result, err := s.smtp.Send(ctx, Message{
		To:      []string{job.address},
		Subject: "密码重置验证码 | Password reset code",
		Text: "验证码 / Verification code: " + job.code + "\n\n" +
			"验证码将在 10 分钟后失效。如果你没有请求重置密码，请忽略此邮件。\n\n" +
			"The code expires in 10 minutes. If you did not request a password reset, ignore this email.",
	})
	if err != nil || len(result.Accepted) == 0 {
		failure, _ := describeFailure("", err)
		s.logger.Warn("password reset email was not accepted by SMTP", "stage", failure.Stage, "response_code", failure.ResponseCode)
	}
}

// Shutdown drains submitted messages during the shutdown grace period.
func (s *ResetSender) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if !s.closed {
		close(s.jobs)
		s.closed = true
	}
	s.mu.Unlock()
	select {
	case <-s.done:
		s.cancel()
		return nil
	case <-ctx.Done():
		// Stop SMTP I/O, then join the workers before the transport is closed.
		s.cancel()
		<-s.done
		return ctx.Err()
	}
}
