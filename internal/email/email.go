// Package email sends FATAL events by SMTP with throttling, a retry delay and a timeout.
package email

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/vinialx/vloggo-go/v3/internal/record"
)

// SMTP holds the server, credentials and timeouts. Its fields match vloggo.SMTP.
type SMTP struct {
	Host              string
	Port              int
	Username          string
	Password          string
	From              string
	To                []string
	Secure            bool
	RequireTLS        bool
	Debug             bool
	ConnectionTimeout time.Duration
	GreetingTimeout   time.Duration
	SocketTimeout     time.Duration
}

// Config controls notification delivery.
type Config struct {
	Client     string
	Timezone   string
	Notify     bool
	Throttle   time.Duration
	Timeout    time.Duration
	RetryDelay time.Duration
	SMTP       SMTP
	// DebugOut receives SMTP connection traces when SMTP.Debug is set; nil disables them.
	DebugOut io.Writer
}

// Service delivers at most one notification at a time and keeps the throttle state across
// configuration updates.
type Service struct {
	cfg        Config
	mu         sync.Mutex
	lastSent   time.Time
	retryAfter time.Time
	inFlight   bool
	closed     bool
}

// New returns a Service.
func New(cfg Config) *Service {
	return &Service{cfg: cloneConfig(cfg)}
}

func cloneConfig(cfg Config) Config {
	cfg.SMTP.To = append([]string(nil), cfg.SMTP.To...)
	return cfg
}

// UpdateConfig replaces delivery settings without resetting throttle or in-flight state.
func (s *Service) UpdateConfig(cfg Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("notification service is closed")
	}
	s.cfg = cloneConfig(cfg)
	return nil
}

// ConfigurationIssue returns why notifications cannot be sent, or nil when they are disabled
// or the SMTP settings are complete.
func (s *Service) ConfigurationIssue() error {
	s.mu.Lock()
	cfg := cloneConfig(s.cfg)
	s.mu.Unlock()
	if !cfg.Notify {
		return nil
	}
	return Validate(cfg.SMTP)
}

// NotifyFatal sends entry unless notifications are disabled or incomplete, another delivery is
// in flight, the throttle window is open or the retry delay after a failure has not passed.
// Skipped deliveries return nil.
func (s *Service) NotifyFatal(ctx context.Context, entry record.Entry) error {
	if ctx == nil {
		ctx = context.Background()
	}
	now := time.Now()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("notification service is closed")
	}
	cfg := cloneConfig(s.cfg)
	if !cfg.Notify || Validate(cfg.SMTP) != nil {
		s.mu.Unlock()
		return nil
	}
	if s.inFlight || now.Before(s.retryAfter) || (!s.lastSent.IsZero() && now.Sub(s.lastSent) < cfg.Throttle) {
		s.mu.Unlock()
		return nil
	}
	s.inFlight = true
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	err := send(ctx, cfg, entry)
	s.mu.Lock()
	s.inFlight = false
	if err == nil {
		s.lastSent = time.Now()
		s.retryAfter = time.Time{}
	} else if cfg.RetryDelay > 0 {
		s.retryAfter = time.Now().Add(cfg.RetryDelay)
	}
	s.mu.Unlock()
	return err
}

// Close rejects later notifications.
func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}
