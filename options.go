package vloggo

import (
	"io"
	"time"
)

// Option changes the configuration in [New] and [Logger.Update].
type Option func(*settings)

// settings is a configuration plus what the caller set explicitly, which decides the values
// that follow the client name or the environment.
type settings struct {
	cfg              Config
	directoryTextSet bool
	directoryJSONSet bool
	notifySet        bool
	smtpSet          bool
	smtpSecureSet    bool
}

func (s settings) clone() settings {
	s.cfg = s.cfg.clone()
	return s
}

// WithClient sets the client name. Default directories follow it.
func WithClient(client string) Option {
	return func(s *settings) { s.cfg.Client = client }
}

// WithLevel sets the minimum level written.
func WithLevel(level Level) Option {
	return func(s *settings) { s.cfg.Level = level }
}

// WithOutputs enables or disables each local output.
func WithOutputs(outputs Outputs) Option {
	return func(s *settings) { s.cfg.Outputs = outputs }
}

// WithDirectory sets the file directories. An empty path keeps the current one.
func WithDirectory(paths Paths) Option {
	return func(s *settings) {
		if paths.Text != "" {
			s.cfg.Directory.Text, s.directoryTextSet = paths.Text, true
		}
		if paths.JSON != "" {
			s.cfg.Directory.JSON, s.directoryJSONSet = paths.JSON, true
		}
	}
}

// WithFormat sets the time zone and the console format. An empty field keeps the current value.
func WithFormat(format Format) Option {
	return func(s *settings) {
		if format.Timezone != "" {
			s.cfg.Format.Timezone = format.Timezone
		}
		if format.Console != "" {
			s.cfg.Format.Console = format.Console
		}
	}
}

// WithConsoleFormat sets only the console format.
func WithConsoleFormat(format ConsoleFormat) Option {
	return func(s *settings) { s.cfg.Format.Console = format }
}

// WithConsoleWriters sets where console events go: out for DEBUG and INFO, err for WARN, ERROR,
// FATAL and diagnostics. A nil writer selects os.Stdout or os.Stderr.
func WithConsoleWriters(out, err io.Writer) Option {
	return func(s *settings) { s.cfg.ConsoleOut, s.cfg.ConsoleErr = out, err }
}

// WithRotation sets the file limits. A zero field keeps the current value.
func WithRotation(rotation Rotation) Option {
	return func(s *settings) {
		if rotation.RetentionDays != 0 {
			s.cfg.Rotation.RetentionDays = rotation.RetentionDays
		}
		if rotation.MaxFileSize != 0 {
			s.cfg.Rotation.MaxFileSize = rotation.MaxFileSize
		}
		if rotation.MaxTotalSize != 0 {
			s.cfg.Rotation.MaxTotalSize = rotation.MaxTotalSize
		}
	}
}

// WithRedact replaces the redaction paths. See [Config.Redact].
func WithRedact(paths ...string) Option {
	return func(s *settings) { s.cfg.Redact = append([]string(nil), paths...) }
}

// WithStartupMessage writes an INFO "APP_START" event when the logger is created.
func WithStartupMessage(enabled bool) Option {
	return func(s *settings) { s.cfg.StartupMessage = enabled }
}

// WithNotify enables or disables FATAL notifications. Disabling them also skips the SMTP_*
// variables.
func WithNotify(enabled bool) Option {
	return func(s *settings) { s.cfg.Notify, s.notifySet = enabled, true }
}

// WithThrottle sets the minimum interval between two notification emails.
func WithThrottle(interval time.Duration) Option {
	return func(s *settings) { s.cfg.Throttle = interval }
}

// WithRetryDelay sets the wait after a failed notification.
func WithRetryDelay(delay time.Duration) Option {
	return func(s *settings) { s.cfg.RetryDelay = delay }
}

// WithNotificationTimeout bounds one notification attempt.
func WithNotificationTimeout(timeout time.Duration) Option {
	return func(s *settings) { s.cfg.NotificationTimeout = timeout }
}

// WithSMTP sets the notification server and disables reading the SMTP_* variables.
func WithSMTP(smtp SMTP) Option {
	return func(s *settings) {
		smtp.To = append([]string(nil), smtp.To...)
		s.cfg.SMTP, s.smtpSet = smtp, true
		// Secure=true on another port than 465 cannot be inferred, so it was chosen.
		s.smtpSecureSet = smtp.Secure && smtp.Port != 465
	}
}

// WithInput applies the fields set in input. See [ConfigInput].
func WithInput(input ConfigInput) Option {
	return func(s *settings) { input.apply(s) }
}
