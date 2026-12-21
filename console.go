package vloggo

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/vinialx/vloggo-go/v3/internal/format"
	"github.com/vinialx/vloggo-go/v3/internal/record"
)

// consoleLine formats entry in the configured console format.
func consoleLine(formatter *format.Service, cfg Config, entry record.Entry) string {
	if cfg.Format.Console == ConsoleJSON {
		return format.JSONLine(entry)
	}
	return formatter.Line(entry)
}

// consoleWriter returns ConsoleOut for DEBUG and INFO and ConsoleErr for the other levels,
// os.Stdout and os.Stderr when unset.
func consoleWriter(cfg Config, level Level) io.Writer {
	if level == LevelWarn || level == LevelError || level == LevelFatal {
		if cfg.ConsoleErr != nil {
			return cfg.ConsoleErr
		}
		return os.Stderr
	}
	if cfg.ConsoleOut != nil {
		return cfg.ConsoleOut
	}
	return os.Stdout
}

// diagnostic writes an ERROR event about the logger itself to the console only, so a failing
// output never reports through itself.
func diagnostic(cfg Config, code, message string) {
	if !cfg.Outputs.Console {
		return
	}
	formatter := format.New(cfg.Client, cfg.Format.Timezone)
	entry := record.Entry{
		EventID: format.NewEventID(), Client: cfg.Client, Level: string(LevelError),
		Timestamp: format.ISODate(time.Now()), Code: code, Caller: "(internal)", Message: message,
	}
	_, _ = fmt.Fprint(consoleWriter(cfg, LevelError), consoleLine(formatter, cfg, entry))
}

// reportSMTPIssue writes one SMTP_CONFIG diagnostic per distinct reason that enabled
// notifications cannot be sent.
func (state *loggerState) reportSMTPIssue() {
	state.mu.Lock()
	cfg := state.settings.cfg.clone()
	issue := state.issue
	if issue == "" {
		if err := state.email.ConfigurationIssue(); err != nil {
			issue = err.Error()
		}
	}
	if !cfg.Notify || issue == "" {
		state.reportedSMTP = ""
		state.mu.Unlock()
		return
	}
	if issue == state.reportedSMTP || !cfg.Outputs.Console {
		state.mu.Unlock()
		return
	}
	state.reportedSMTP = issue
	state.mu.Unlock()
	diagnostic(cfg, "SMTP_CONFIG", "notifications enabled but "+issue)
}
