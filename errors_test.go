package vloggo

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNativeErrorsCyclesAndSeverity(t *testing.T) {
	paths := tempPaths(t)
	logger := newTestLogger(t, "errors",
		WithOutputs(Outputs{Text: true, JSON: true}), WithDirectory(paths), WithLevel(LevelWarn),
		WithRedact("error.message", "error.code", "error.cause.message", "password"))
	logger.Debug("HIDDEN", "filtered")
	logger.Info("HIDDEN", "filtered")
	logger.Warn("VISIBLE", "warning")

	problem := &testError{Message: "outer secret", Code: "DB-PRIVATE", Cause: errors.New("inner secret")}
	problem.Stack = "outer secret\n\tat service.go:9"
	logger.Error("DB_ERROR", "query failed", problem)
	cycle := map[string]any{"password": "hidden"}
	cycle["self"] = cycle
	logger.Error("CYCLE", "cyclic details", cycle)
	var nilError *testError
	logger.Error("NIL_ERROR", "typed nil error is safe", nilError)
	logger.Error("FIELD_ERROR", "error under a map key", Data{"error": errors.New("from map"), "step": 2})
	if err := logger.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries := readJSONEntries(t, paths.JSON)
	if len(entries) != 5 {
		t.Fatalf("expected the warning plus four errors, got %#v", entries)
	}
	serialized := entries[1]["error"].(map[string]any)
	if serialized["message"] != "[REDACTED]" || serialized["Code"] != "[REDACTED]" {
		t.Fatalf("native error fields were not redacted: %#v", serialized)
	}
	if strings.Contains(serialized["stack"].(string), "outer secret") {
		t.Fatalf("redacted error message leaked through the stack: %#v", serialized["stack"])
	}
	if serialized["cause"].(map[string]any)["message"] != "[REDACTED]" {
		t.Fatalf("wrapped cause was not serialized or redacted: %#v", serialized)
	}
	if data := entries[2]["data"].(map[string]any); data["password"] != "[REDACTED]" || data["self"] != "[Circular]" {
		t.Fatalf("cycle or secret handling failed: %#v", data)
	}
	if entries[3]["error"] != nil || entries[3]["data"] != nil {
		t.Fatalf("typed nil error produced data: %#v", entries[3])
	}
	fieldError, _ := entries[4]["error"].(map[string]any)
	fieldData, _ := entries[4]["data"].(map[string]any)
	if fieldError["message"] != "[REDACTED]" || fieldData["step"] != float64(2) || fieldData["error"] != nil {
		t.Fatalf("map error field was not promoted to the event error: %#v", entries[4])
	}
	if strings.Contains(readOnlyLog(t, paths.Text, ".txt"), "outer secret") {
		t.Fatal("text output leaked a native error secret")
	}
}

func TestEmptyCodeIsRejected(t *testing.T) {
	out := &syncBuffer{}
	logger := newTestLogger(t, "empty-code", WithOutputs(Outputs{Console: true}), WithConsoleWriters(out, out))
	if err := logger.FatalContext(context.Background(), " ", "no code"); err == nil {
		t.Fatal("empty code accepted")
	}
	if out.String() != "" {
		t.Fatalf("event with empty code was written: %q", out.String())
	}
}
