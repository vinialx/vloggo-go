package vloggo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/vinialx/vloggo-go/v3/internal/email"
)

// resolve fills the values derived from the client and the environment, then validates. It
// returns the settings to keep and, when notifications are enabled but cannot be sent, why.
func resolve(s settings) (settings, string, error) {
	s = s.clone()
	cfg := &s.cfg
	cfg.Level = Level(strings.ToUpper(string(cfg.Level)))
	if cfg.Format.Console == "" {
		cfg.Format.Console = ConsoleText
	}
	defaults := DefaultDirectory(cfg.Client)
	if !s.directoryTextSet {
		cfg.Directory.Text = defaults.Text
	}
	if !s.directoryJSONSet {
		cfg.Directory.JSON = defaults.JSON
	}
	if err := validate(s); err != nil {
		return s, "", err
	}
	for index, output := range cfg.RemoteOutputs {
		output = output.withDefaults()
		if err := output.validate(); err != nil {
			return s, "", fmt.Errorf("remote output %d: %w", index, err)
		}
		cfg.RemoteOutputs[index] = output
	}
	for _, directory := range []*string{&cfg.Directory.Text, &cfg.Directory.JSON} {
		if absolute, err := filepath.Abs(*directory); err == nil {
			*directory = absolute
		}
	}

	if !s.smtpSet && email.Empty(email.SMTP(cfg.SMTP)) && (!s.notifySet || cfg.Notify) {
		cfg.SMTP = smtpFromEnv()
		s.smtpSecureSet = os.Getenv("SMTP_SECURE") != ""
	}
	if !s.smtpSecureSet {
		cfg.SMTP.Secure = cfg.SMTP.Secure || cfg.SMTP.Port == 465
	}
	for _, timeout := range []*time.Duration{&cfg.SMTP.ConnectionTimeout, &cfg.SMTP.GreetingTimeout, &cfg.SMTP.SocketTimeout} {
		if *timeout == 0 {
			*timeout = DefaultSMTPTimeout
		}
	}
	smtpErr := email.Validate(email.SMTP(cfg.SMTP))
	if !s.notifySet && !email.Empty(email.SMTP(cfg.SMTP)) && smtpErr == nil {
		cfg.Notify = true
	}
	if cfg.Notify && smtpErr != nil {
		return s, smtpErr.Error(), nil
	}
	return s, "", nil
}

// validate checks the values that do not depend on SMTP.
func validate(s settings) error {
	cfg := s.cfg
	if strings.TrimSpace(cfg.Client) == "" || hasControl(cfg.Client) {
		return errors.New("client must be a nonempty string without control characters")
	}
	unsafeClient := strings.ContainsAny(cfg.Client, `/\`) || cfg.Client == "." || cfg.Client == ".."
	if unsafeClient && (!s.directoryTextSet || !s.directoryJSONSet) {
		return errors.New("client must be a single directory name when using default directories")
	}
	if severity(cfg.Level) > severity(LevelFatal) {
		return errors.New("level must be one of DEBUG, INFO, WARN, ERROR, FATAL")
	}
	if cfg.Throttle < 0 {
		return errors.New("throttle must be nonnegative")
	}
	if cfg.NotificationTimeout <= 0 {
		return errors.New("notification timeout must be positive")
	}
	if cfg.RetryDelay < 0 {
		return errors.New("retry delay must be nonnegative")
	}
	if cfg.Rotation.RetentionDays < 1 || cfg.Rotation.MaxFileSize < 1 || cfg.Rotation.MaxTotalSize < 1 {
		return errors.New("rotation retention and size limits must be positive")
	}
	if strings.TrimSpace(cfg.Format.Timezone) == "" || hasControl(cfg.Format.Timezone) {
		return errors.New("format timezone must be a nonempty IANA time zone")
	}
	if _, err := time.LoadLocation(cfg.Format.Timezone); err != nil {
		return fmt.Errorf("invalid IANA time zone %q: %w", cfg.Format.Timezone, err)
	}
	if cfg.Format.Console != ConsoleText && cfg.Format.Console != ConsoleJSON {
		return fmt.Errorf("console format must be %q or %q", ConsoleText, ConsoleJSON)
	}
	for _, directory := range []string{cfg.Directory.Text, cfg.Directory.JSON} {
		if strings.TrimSpace(directory) == "" || hasControl(directory) {
			return errors.New("log directory must be a nonempty path without control characters")
		}
	}
	for _, path := range cfg.Redact {
		if strings.TrimSpace(path) == "" || hasControl(path) {
			return errors.New("redaction paths must be nonempty strings without control characters")
		}
	}
	for _, timeout := range []time.Duration{cfg.SMTP.ConnectionTimeout, cfg.SMTP.GreetingTimeout, cfg.SMTP.SocketTimeout} {
		if timeout < 0 {
			return errors.New("SMTP timeouts must be nonnegative")
		}
	}
	return nil
}

func hasControl(value string) bool {
	return strings.IndexFunc(value, unicode.IsControl) >= 0
}

// smtpFromEnv reads SMTP_HOST, SMTP_PORT, SMTP_USERNAME, SMTP_PASSWORD, SMTP_FROM, SMTP_TO
// (comma separated) and SMTP_SECURE.
func smtpFromEnv() SMTP {
	port, _ := strconv.Atoi(os.Getenv("SMTP_PORT"))
	var to []string
	for _, address := range strings.Split(os.Getenv("SMTP_TO"), ",") {
		if address = strings.TrimSpace(address); address != "" {
			to = append(to, address)
		}
	}
	secure, _ := strconv.ParseBool(os.Getenv("SMTP_SECURE"))
	return SMTP{
		Host: os.Getenv("SMTP_HOST"), Port: port,
		Username: os.Getenv("SMTP_USERNAME"), Password: os.Getenv("SMTP_PASSWORD"),
		From: os.Getenv("SMTP_FROM"), To: to, Secure: secure,
	}
}
