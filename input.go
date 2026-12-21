package vloggo

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ConfigInput is a partial configuration, usually decoded from JSON. Nil fields keep the
// current value; set fields are validated as given, so an explicit zero or empty value fails
// where Config requires a positive or nonempty one.
type ConfigInput struct {
	Client              *string        `json:"client,omitempty"`
	Level               *Level         `json:"level,omitempty"`
	Outputs             *OutputsInput  `json:"outputs,omitempty"`
	Directory           *PathsInput    `json:"directory,omitempty"`
	Format              *FormatInput   `json:"format,omitempty"`
	Rotation            *RotationInput `json:"rotation,omitempty"`
	Redact              []string       `json:"redact,omitempty"`
	StartupMessage      *bool          `json:"startupMessage,omitempty"`
	Notify              *bool          `json:"notify,omitempty"`
	Throttle            *Duration      `json:"throttle,omitempty"`
	NotificationTimeout *Duration      `json:"notificationTimeout,omitempty"`
	RetryDelay          *Duration      `json:"retryDelay,omitempty"`
	SMTP                *SMTPInput     `json:"smtp,omitempty"`
	// RemoteOutputs, when not nil, replaces the remote outputs; an empty list removes them.
	RemoteOutputs []RemoteOutputInput `json:"remoteOutputs,omitempty"`
}

// OutputsInput is a partial [Outputs].
type OutputsInput struct {
	Console *bool `json:"console,omitempty"`
	Text    *bool `json:"text,omitempty"`
	JSON    *bool `json:"json,omitempty"`
}

// PathsInput is a partial [Paths].
type PathsInput struct {
	Text *string `json:"text,omitempty"`
	JSON *string `json:"json,omitempty"`
}

// FormatInput is a partial [Format].
type FormatInput struct {
	Timezone *string        `json:"timezone,omitempty"`
	Console  *ConsoleFormat `json:"console,omitempty"`
}

// RotationInput is a partial [Rotation].
type RotationInput struct {
	RetentionDays *int   `json:"retentionDays,omitempty"`
	MaxFileSize   *int64 `json:"maxFileSize,omitempty"`
	MaxTotalSize  *int64 `json:"maxTotalSize,omitempty"`
}

// SMTPInput is a partial [SMTP].
type SMTPInput struct {
	Host              *string   `json:"host,omitempty"`
	Port              *int      `json:"port,omitempty"`
	Username          *string   `json:"username,omitempty"`
	Password          *string   `json:"password,omitempty"`
	From              *string   `json:"from,omitempty"`
	To                []string  `json:"to,omitempty"`
	Secure            *bool     `json:"secure,omitempty"`
	RequireTLS        *bool     `json:"requireTLS,omitempty"`
	Debug             *bool     `json:"debug,omitempty"`
	ConnectionTimeout *Duration `json:"connectionTimeout,omitempty"`
	GreetingTimeout   *Duration `json:"greetingTimeout,omitempty"`
	SocketTimeout     *Duration `json:"socketTimeout,omitempty"`
}

// Duration is a time.Duration that decodes from a Go duration string such as "5s" or "250ms",
// or from a number of milliseconds. It encodes as a duration string.
type Duration time.Duration

// MarshalJSON encodes d as a duration string.
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

// UnmarshalJSON decodes a duration string or a number of milliseconds.
func (d *Duration) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if strings.HasPrefix(text, `"`) {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		parsed, err := time.ParseDuration(value)
		if err != nil {
			return fmt.Errorf("invalid duration %q: %w", value, err)
		}
		*d = Duration(parsed)
		return nil
	}
	var milliseconds float64
	if err := json.Unmarshal(data, &milliseconds); err != nil {
		return errors.New("duration must be a string such as \"5s\" or a number of milliseconds")
	}
	*d = Duration(milliseconds * float64(time.Millisecond))
	return nil
}

func (input ConfigInput) apply(s *settings) {
	cfg := &s.cfg
	setValue(&cfg.Client, input.Client)
	setValue(&cfg.Level, input.Level)
	if input.Outputs != nil {
		setValue(&cfg.Outputs.Console, input.Outputs.Console)
		setValue(&cfg.Outputs.Text, input.Outputs.Text)
		setValue(&cfg.Outputs.JSON, input.Outputs.JSON)
	}
	if input.Directory != nil {
		s.directoryTextSet = setValue(&cfg.Directory.Text, input.Directory.Text) || s.directoryTextSet
		s.directoryJSONSet = setValue(&cfg.Directory.JSON, input.Directory.JSON) || s.directoryJSONSet
	}
	if input.Format != nil {
		setValue(&cfg.Format.Timezone, input.Format.Timezone)
		setValue(&cfg.Format.Console, input.Format.Console)
	}
	if input.Rotation != nil {
		setValue(&cfg.Rotation.RetentionDays, input.Rotation.RetentionDays)
		setValue(&cfg.Rotation.MaxFileSize, input.Rotation.MaxFileSize)
		setValue(&cfg.Rotation.MaxTotalSize, input.Rotation.MaxTotalSize)
	}
	if input.Redact != nil {
		cfg.Redact = append([]string(nil), input.Redact...)
	}
	setValue(&cfg.StartupMessage, input.StartupMessage)
	s.notifySet = setValue(&cfg.Notify, input.Notify) || s.notifySet
	setDuration(&cfg.Throttle, input.Throttle)
	setDuration(&cfg.NotificationTimeout, input.NotificationTimeout)
	setDuration(&cfg.RetryDelay, input.RetryDelay)
	if input.SMTP != nil {
		s.smtpSet = true
		input.SMTP.apply(s)
	}
	if input.RemoteOutputs != nil {
		cfg.RemoteOutputs = make([]RemoteOutput, 0, len(input.RemoteOutputs))
		for _, output := range input.RemoteOutputs {
			cfg.RemoteOutputs = append(cfg.RemoteOutputs, output.output())
		}
	}
}

func (input SMTPInput) apply(s *settings) {
	smtp := &s.cfg.SMTP
	setValue(&smtp.Host, input.Host)
	if setValue(&smtp.Port, input.Port) && input.Secure == nil && !s.smtpSecureSet {
		smtp.Secure = false // inferred again from the new port
	}
	setValue(&smtp.Username, input.Username)
	setValue(&smtp.Password, input.Password)
	setValue(&smtp.From, input.From)
	if input.To != nil {
		smtp.To = append([]string(nil), input.To...)
	}
	s.smtpSecureSet = setValue(&smtp.Secure, input.Secure) || s.smtpSecureSet
	setValue(&smtp.RequireTLS, input.RequireTLS)
	setValue(&smtp.Debug, input.Debug)
	setDuration(&smtp.ConnectionTimeout, input.ConnectionTimeout)
	setDuration(&smtp.GreetingTimeout, input.GreetingTimeout)
	setDuration(&smtp.SocketTimeout, input.SocketTimeout)
}

// setValue copies *value into target when value is not nil and reports whether it did.
func setValue[T any](target *T, value *T) bool {
	if value == nil {
		return false
	}
	*target = *value
	return true
}

func setDuration(target *time.Duration, value *Duration) {
	if value != nil {
		*target = time.Duration(*value)
	}
}
