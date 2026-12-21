package vloggo

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestTextAndJSONFiles(t *testing.T) {
	paths := tempPaths(t)
	logger := newTestLogger(t, "files",
		WithOutputs(Outputs{Text: true, JSON: true}), WithDirectory(paths))
	logger.Info("BOOT", "service started")
	logger.Debug("DBG", "hidden")

	text := readOnlyLog(t, paths.Text, ".txt")
	if !strings.Contains(text, "[INFO ] [BOOT]") || !strings.Contains(text, "service started") {
		t.Fatalf("text log missing entry: %s", text)
	}
	if strings.Contains(text, "hidden") {
		t.Fatalf("DEBUG written below the default INFO level: %s", text)
	}
	jsonl := readOnlyLog(t, paths.JSON, ".jsonl")
	if !strings.Contains(jsonl, `"level":"INFO"`) || !strings.Contains(jsonl, `"code":"BOOT"`) {
		t.Fatalf("JSONL log missing entry: %s", jsonl)
	}
}

func TestIndependentOutputsAndConsoleOnlyMode(t *testing.T) {
	paths := tempPaths(t)
	logger := newTestLogger(t, "json-only", WithOutputs(Outputs{JSON: true}), WithDirectory(paths))
	logger.Info("JSON_ONLY", "structured event", Data{"count": 3})
	if err := logger.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths.Text); !os.IsNotExist(err) {
		t.Fatalf("disabled text output created directory: %v", err)
	}
	if entries := readJSONEntries(t, paths.JSON); len(entries) != 1 || entries[0]["level"] != string(LevelInfo) {
		t.Fatalf("unexpected JSON-only events: %#v", entries)
	}

	none := tempPaths(t)
	consoleOnly := newTestLogger(t, "console-only", WithOutputs(Outputs{}), WithDirectory(none))
	consoleOnly.Info("CONSOLE_ONLY", "no file output")
	for _, directory := range []string{none.Text, none.JSON} {
		if _, err := os.Stat(directory); !os.IsNotExist(err) {
			t.Fatalf("disabled file outputs created a directory: %v", err)
		}
	}
}

func TestChildContextIDsAndRedaction(t *testing.T) {
	paths := tempPaths(t)
	logger := newTestLogger(t, "request-context",
		WithOutputs(Outputs{Text: true, JSON: true}), WithDirectory(paths),
		WithRedact("password", "headers.authorization", "users.*.token"))
	parent := logger.Child(Data{"requestId": "req-17", "password": "secret"})
	child := parent.Child(Data{
		"userId":  "usr-4",
		"headers": map[string]any{"authorization": "Bearer secret"},
		"users":   []any{map[string]any{"token": "hidden", "name": "Ada"}},
	})
	child.Info("HTTP_START", "Request received", Data{"method": "POST", "path": "/login"})
	if err := logger.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries := readJSONEntries(t, paths.JSON)
	if len(entries) != 1 {
		t.Fatalf("got %d JSON entries", len(entries))
	}
	entry := entries[0]
	if caller, ok := entry["caller"].(string); !ok || !strings.HasPrefix(caller, "outputs_test.go:") {
		t.Fatalf("caller did not point to the logging call site: %#v", entry["caller"])
	}
	eventID, ok := entry["eventId"].(string)
	if !ok || !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(eventID) {
		t.Fatalf("event ID is not a UUID: %#v", entry["eventId"])
	}
	ctx := entry["context"].(map[string]any)
	if ctx["requestId"] != "req-17" || ctx["userId"] != "usr-4" || ctx["password"] != "[REDACTED]" {
		t.Fatalf("unexpected child context: %#v", ctx)
	}
	if headers := ctx["headers"].(map[string]any); headers["authorization"] != "[REDACTED]" {
		t.Fatalf("authorization was not redacted: %#v", headers)
	}
	if users := ctx["users"].([]any); users[0].(map[string]any)["token"] != "[REDACTED]" {
		t.Fatalf("wildcard redaction failed: %#v", users)
	}
	if data := entry["data"].(map[string]any); data["method"] != "POST" || data["path"] != "/login" {
		t.Fatalf("event data missing: %#v", data)
	}
	if !strings.HasSuffix(entry["timestamp"].(string), "Z") {
		t.Fatalf("JSON timestamp is not UTC: %#v", entry["timestamp"])
	}
	text := readOnlyLog(t, paths.Text, ".txt")
	if !strings.Contains(text, "[evt-"+eventID[:8]+"]") || strings.Contains(text, "secret") || strings.Contains(text, "Bearer") {
		t.Fatalf("text ID or redaction incorrect: %s", text)
	}
	if strings.Count(text, "\n") != 1 {
		t.Fatalf("text output is not a single event line: %q", text)
	}
}

func TestConsoleJSONFormatAndWriters(t *testing.T) {
	out, errs := &syncBuffer{}, &syncBuffer{}
	logger := newTestLogger(t, "console-json",
		WithOutputs(Outputs{Console: true}), WithConsoleFormat(ConsoleJSON),
		WithConsoleWriters(out, errs), WithRedact("password"))
	logger.Child(Data{"requestId": "req-9"}).Info("JSON_CONSOLE", "console event", Data{"count": 2, "password": "hidden"})
	logger.Warn("JSON_WARN", "warning event")

	var entry map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &entry); err != nil {
		t.Fatalf("console line is not one JSON object: %q (%v)", out.String(), err)
	}
	contextData, _ := entry["context"].(map[string]any)
	data, _ := entry["data"].(map[string]any)
	if entry["code"] != "JSON_CONSOLE" || entry["level"] != string(LevelInfo) || contextData["requestId"] != "req-9" ||
		data["count"] != float64(2) || data["password"] != "[REDACTED]" {
		t.Fatalf("unexpected console entry: %#v", entry)
	}
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`).MatchString(entry["timestamp"].(string)) {
		t.Fatalf("timestamp is not UTC ISO 8601: %v", entry["timestamp"])
	}
	if strings.Contains(out.String(), "JSON_WARN") || !strings.Contains(errs.String(), `"code":"JSON_WARN"`) {
		t.Fatalf("levels went to the wrong writer: out=%q err=%q", out.String(), errs.String())
	}
}

func TestConsoleTextIsTheDefault(t *testing.T) {
	out := &syncBuffer{}
	logger := newTestLogger(t, "console-text",
		WithOutputs(Outputs{Console: true}), WithConsoleWriters(out, nil))
	logger.Info("TEXT_CONSOLE", "text event")
	if line := out.String(); !strings.HasPrefix(line, "[console-text] [") || !strings.Contains(line, "[TEXT_CONSOLE] : text event") {
		t.Fatalf("unexpected text line: %q", line)
	}
	if got := logger.Config().Format.Console; got != ConsoleText {
		t.Fatalf("default console format = %q", got)
	}
}
