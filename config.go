package vloggo

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Level is the severity of an event. Events below the configured level are dropped.
type Level string

// Levels in increasing severity.
const (
	LevelDebug Level = "DEBUG"
	LevelInfo  Level = "INFO"
	LevelWarn  Level = "WARN"
	LevelError Level = "ERROR"
	LevelFatal Level = "FATAL"
)

// Data holds structured event fields and child logger context.
type Data map[string]any

// ConsoleFormat selects how events are written to the console.
type ConsoleFormat string

const (
	// ConsoleText writes the one-line text format. It is the default.
	ConsoleText ConsoleFormat = "text"
	// ConsoleJSON writes one JSON object per line, the same object as the JSONL files.
	ConsoleJSON ConsoleFormat = "json"
)

// Defaults applied by [New] and [NewFromInput].
const (
	DefaultClient                    = "VLoggo"
	DefaultThrottle                  = 30 * time.Second
	DefaultNotificationTimeout       = 10 * time.Second
	DefaultRetryDelay                = time.Second
	DefaultSMTPTimeout               = 10 * time.Second
	DefaultRetentionDays             = 31
	DefaultMaxFileSize         int64 = 20 * 1024 * 1024
	DefaultMaxTotalSize        int64 = 1024 * 1024 * 1024
)

// Config is the resolved configuration of a logger, as returned by [Logger.Config].
type Config struct {
	// Client names the application. It is the "client" field of every event and, by default,
	// the directory under the home directory that holds the log files.
	Client string
	// Level is the minimum level written. The default is LevelInfo.
	Level Level
	// Outputs enables the console and the local files.
	Outputs Outputs
	// Directory holds the text and JSONL directories. The defaults are ~/<Client>/logs and
	// ~/<Client>/json.
	Directory Paths
	// Format sets the time zone of text dates and the console format.
	Format Format
	// Rotation limits the age and size of the log files.
	Rotation Rotation
	// Redact lists field names or dotted paths whose values are replaced by "[REDACTED]".
	Redact []string
	// StartupMessage writes an INFO "APP_START" event when the logger is created.
	StartupMessage bool
	// Notify sends FATAL events by email. When not set explicitly, it is enabled once the
	// SMTP settings are complete.
	Notify bool
	// Throttle is the minimum interval between two notification emails.
	Throttle time.Duration
	// NotificationTimeout bounds one notification attempt.
	NotificationTimeout time.Duration
	// RetryDelay is the wait after a failed notification before the next attempt.
	RetryDelay time.Duration
	// SMTP is the notification server. When empty, it is read from the SMTP_* variables.
	SMTP SMTP
	// RemoteOutputs send events to log receivers over HTTP. See [RemoteOutput].
	RemoteOutputs []RemoteOutput
	// ConsoleOut receives DEBUG and INFO console events; nil means os.Stdout.
	ConsoleOut io.Writer
	// ConsoleErr receives WARN, ERROR, FATAL and diagnostic console events; nil means os.Stderr.
	ConsoleErr io.Writer
}

// Outputs enables each local output.
type Outputs struct {
	// Console writes events to ConsoleOut and ConsoleErr. It is enabled by default.
	Console bool
	// Text writes daily text files. It is enabled by default.
	Text bool
	// JSON writes daily JSONL files, one event per line.
	JSON bool
}

// Paths are the directories of the text and JSONL files.
type Paths struct {
	Text string
	JSON string
}

// Format controls how events are rendered.
type Format struct {
	// Timezone is the IANA time zone of text dates and file days. The default is the local
	// time zone. JSON timestamps are always UTC.
	Timezone string
	// Console is the console format. The default is ConsoleText.
	Console ConsoleFormat
}

// Rotation limits the log files. Each limit must be positive.
type Rotation struct {
	// RetentionDays keeps files of the last RetentionDays days, today included.
	RetentionDays int
	// MaxFileSize starts a new numbered segment when a file would exceed it, in bytes.
	MaxFileSize int64
	// MaxTotalSize removes the oldest segments while all files exceed it, in bytes.
	MaxTotalSize int64
}

// SMTP is the server used for FATAL notifications.
type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	// From is the sender address, for example "Logs <logs@example.com>".
	From string
	// To lists the recipient addresses.
	To []string
	// Secure uses implicit TLS. It is inferred for port 465.
	Secure bool
	// RequireTLS fails when a plain connection cannot be upgraded with STARTTLS.
	RequireTLS bool
	// Debug writes connection traces to the console.
	Debug bool
	// Timeouts of the connection, the greeting and each command. Zero selects
	// DefaultSMTPTimeout.
	ConnectionTimeout time.Duration
	GreetingTimeout   time.Duration
	SocketTimeout     time.Duration
}

// DefaultDirectory returns ~/<client>/logs and ~/<client>/json, or ./<client>/... when the home
// directory is unknown.
func DefaultDirectory(client string) Paths {
	base := "."
	if home, err := os.UserHomeDir(); err == nil {
		base = home
	}
	return Paths{Text: filepath.Join(base, client, "logs"), JSON: filepath.Join(base, client, "json")}
}

// defaultClient returns CLIENT_NAME when set, else DefaultClient.
func defaultClient() string {
	if client := os.Getenv("CLIENT_NAME"); strings.TrimSpace(client) != "" {
		return client
	}
	return DefaultClient
}

func defaultConfig(client string) Config {
	if client == "" {
		client = defaultClient()
	}
	return Config{
		Client:  client,
		Level:   LevelInfo,
		Outputs: Outputs{Console: true, Text: true},
		Format:  Format{Timezone: time.Local.String(), Console: ConsoleText},
		Rotation: Rotation{
			RetentionDays: DefaultRetentionDays,
			MaxFileSize:   DefaultMaxFileSize,
			MaxTotalSize:  DefaultMaxTotalSize,
		},
		Throttle:            DefaultThrottle,
		NotificationTimeout: DefaultNotificationTimeout,
		RetryDelay:          DefaultRetryDelay,
	}
}

// clone returns cfg with its own slices and maps.
func (cfg Config) clone() Config {
	cfg.SMTP.To = append([]string(nil), cfg.SMTP.To...)
	cfg.Redact = append([]string(nil), cfg.Redact...)
	cfg.RemoteOutputs = cloneRemoteOutputs(cfg.RemoteOutputs)
	return cfg
}

func severity(level Level) int {
	switch level {
	case LevelDebug:
		return 0
	case LevelInfo:
		return 1
	case LevelWarn:
		return 2
	case LevelError:
		return 3
	case LevelFatal:
		return 4
	default:
		return 5
	}
}
