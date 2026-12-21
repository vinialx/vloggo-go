package vloggo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vinialx/vloggo-go/v3/internal/email"
	"github.com/vinialx/vloggo-go/v3/internal/file"
	"github.com/vinialx/vloggo-go/v3/internal/format"
	"github.com/vinialx/vloggo-go/v3/internal/record"
	"github.com/vinialx/vloggo-go/v3/internal/redact"
	"github.com/vinialx/vloggo-go/v3/internal/remote"
)

// Logger writes events to the enabled outputs. It is safe for concurrent use. Loggers made by
// [Logger.Child] share the configuration, outputs and lifecycle of their parent.
type Logger struct {
	state   *loggerState
	context Data
}

// loggerState is shared by a logger and its children. mu guards every field.
type loggerState struct {
	mu           sync.Mutex
	settings     settings
	issue        string // why enabled notifications cannot be sent
	file         *fileGeneration
	format       *format.Service
	email        *email.Service
	remotes      []*remote.Output
	closed       bool
	inflight     int
	idle         chan struct{}
	closeStarted bool
	closeDone    chan struct{}
	closeErr     error
	reportedSMTP string
}

// fileGeneration is one file service plus the writes still using it, so [Logger.Update] can
// close the previous service once they finish.
type fileGeneration struct {
	service *file.Service
	pending sync.WaitGroup
}

// New returns a logger for client configured by opts. An empty client selects the CLIENT_NAME
// variable or DefaultClient. It fails when the resulting configuration is invalid.
func New(client string, opts ...Option) (*Logger, error) {
	s := settings{cfg: defaultConfig(client)}
	for _, option := range opts {
		if option != nil {
			option(&s)
		}
	}
	return newLogger(s)
}

// NewFromInput returns a logger configured by the fields set in input. It fails when the
// resulting configuration is invalid.
func NewFromInput(input ConfigInput) (*Logger, error) {
	return New("", WithInput(input))
}

func newLogger(s settings) (*Logger, error) {
	resolved, issue, err := resolve(s)
	if err != nil {
		return nil, err
	}
	cfg := resolved.cfg
	state := &loggerState{
		settings: resolved,
		issue:    issue,
		file:     &fileGeneration{service: file.New(fileConfig(cfg))},
		format:   format.New(cfg.Client, cfg.Format.Timezone),
		email:    email.New(emailConfig(cfg)),
	}
	if state.remotes, err = startRemotes(cfg, state.reportRemote); err != nil {
		return nil, err
	}
	logger := &Logger{state: state}
	if err := state.file.service.Initialize(); err != nil {
		diagnostic(cfg, "FILE_INIT", err.Error())
	}
	state.reportSMTPIssue()
	if cfg.StartupMessage {
		logger.Info("APP_START", "Logger initialized")
	}
	return logger, nil
}

func fileConfig(cfg Config) file.Config {
	return file.Config{
		Client: cfg.Client, Timezone: cfg.Format.Timezone,
		Text: cfg.Outputs.Text, JSON: cfg.Outputs.JSON,
		TextDir: cfg.Directory.Text, JSONDir: cfg.Directory.JSON,
		RetentionDays: cfg.Rotation.RetentionDays,
		MaxFileSize:   cfg.Rotation.MaxFileSize, MaxTotalSize: cfg.Rotation.MaxTotalSize,
	}
}

func emailConfig(cfg Config) email.Config {
	result := email.Config{
		Client: cfg.Client, Timezone: cfg.Format.Timezone, Notify: cfg.Notify,
		Throttle: cfg.Throttle, Timeout: cfg.NotificationTimeout, RetryDelay: cfg.RetryDelay,
		SMTP: email.SMTP(cfg.SMTP),
	}
	if cfg.Outputs.Console {
		result.DebugOut = consoleWriter(cfg, LevelInfo)
	}
	return result
}

// Config returns a copy of the resolved configuration. Remote output header values are
// replaced by "[REDACTED]".
func (l *Logger) Config() Config {
	if l == nil || l.state == nil {
		return Config{}
	}
	l.state.mu.Lock()
	defer l.state.mu.Unlock()
	cfg := l.state.settings.cfg.clone()
	cfg.RemoteOutputs = maskRemoteHeaders(cfg.RemoteOutputs)
	return cfg
}

// Debug writes a DEBUG event. code is a stable identifier such as "HTTP_START"; metadata is any
// mix of maps, structs and errors, merged into the event data. The first error becomes the
// event error.
func (l *Logger) Debug(code, message string, metadata ...any) {
	_ = l.log(context.Background(), LevelDebug, code, message, metadata...)
}

// Info writes an INFO event. See [Logger.Debug] for the arguments.
func (l *Logger) Info(code, message string, metadata ...any) {
	_ = l.log(context.Background(), LevelInfo, code, message, metadata...)
}

// Warn writes a WARN event. See [Logger.Debug] for the arguments.
func (l *Logger) Warn(code, message string, metadata ...any) {
	_ = l.log(context.Background(), LevelWarn, code, message, metadata...)
}

// Error writes an ERROR event. See [Logger.Debug] for the arguments.
func (l *Logger) Error(code, message string, metadata ...any) {
	_ = l.log(context.Background(), LevelError, code, message, metadata...)
}

// Fatal writes a FATAL event and waits for the notification, if enabled. It never exits the
// process.
func (l *Logger) Fatal(code, message string, metadata ...any) {
	_ = l.log(context.Background(), LevelFatal, code, message, metadata...)
}

// FatalContext is [Logger.Fatal] with ctx bounding the notification. It returns the
// notification error.
func (l *Logger) FatalContext(ctx context.Context, code, message string, metadata ...any) error {
	return l.log(ctx, LevelFatal, code, message, metadata...)
}

func (l *Logger) log(ctx context.Context, level Level, code, message string, metadata ...any) error {
	if l == nil || l.state == nil {
		return errors.New("logger is not initialized")
	}
	state := l.state
	state.mu.Lock()
	if state.closed {
		state.mu.Unlock()
		return errors.New("logger is closed")
	}
	cfg := state.settings.cfg.clone()
	if severity(level) < severity(cfg.Level) {
		state.mu.Unlock()
		return nil
	}
	fileGen, formatter, notifier, remotes := state.file, state.format, state.email, state.remotes
	contextValues := cloneData(l.context)
	state.beginLocked()
	fileGen.pending.Add(1)
	state.mu.Unlock()
	defer state.end()
	defer fileGen.pending.Done()

	if strings.TrimSpace(code) == "" {
		return errors.New("log code must be nonempty")
	}
	data, eventError := collectMetadata(metadata, cfg.Redact)
	entry := record.Entry{
		EventID:   format.NewEventID(),
		Client:    cfg.Client,
		Level:     string(level),
		Timestamp: format.ISODate(time.Now()),
		Code:      code,
		Caller:    format.Caller(),
		Message:   message,
		Context:   nonEmpty(redact.Data(map[string]any(contextValues), cfg.Redact)),
		Data:      nonEmpty(data),
	}
	if eventError != nil {
		entry.Error = redact.Error(eventError, cfg.Redact)
	}
	if cfg.Outputs.Console {
		_, _ = fmt.Fprint(consoleWriter(cfg, level), consoleLine(formatter, cfg, entry))
	}
	if err := fileGen.service.Write(entry); err != nil {
		diagnostic(cfg, "FILE_WRITE", err.Error())
	}
	for _, output := range remotes {
		output.Enqueue(entry)
	}
	if level == LevelFatal && cfg.Notify {
		if err := notifier.NotifyFatal(ctx, entry); err != nil {
			diagnostic(cfg, "SMTP_SEND", err.Error())
			return err
		}
	}
	return nil
}

func nonEmpty(values map[string]any) map[string]any {
	if len(values) == 0 {
		return nil
	}
	return values
}
