package vloggo

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestFatalDoesNotExitAndCloseRejectsEvents(t *testing.T) {
	paths := tempPaths(t)
	logger := newTestLogger(t, "close", WithOutputs(Outputs{Text: true}), WithDirectory(paths))
	child := logger.Child(Data{"requestId": "req-1"})
	logger.Fatal("STILL_RUNNING", "Fatal must not exit the process")
	if content := readOnlyLog(t, paths.Text, ".txt"); !strings.Contains(content, "STILL_RUNNING") {
		t.Fatalf("Fatal did not write the event: %s", content)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := logger.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := logger.Close(ctx); err != nil {
		t.Fatalf("repeated Close failed: %v", err)
	}
	before := readOnlyLog(t, paths.Text, ".txt")
	logger.Info("AFTER_CLOSE", "must be ignored")
	child.Info("AFTER_CLOSE", "children share the lifecycle")
	if after := readOnlyLog(t, paths.Text, ".txt"); after != before {
		t.Fatalf("closed logger accepted an event: before=%q after=%q", before, after)
	}
	if err := logger.Update(WithLevel(LevelDebug)); err == nil {
		t.Fatal("Update succeeded on a closed logger")
	}
}

func TestInvalidUpdateKeepsConfiguration(t *testing.T) {
	logger := newTestLogger(t, "update", WithOutputs(Outputs{}), WithLevel(LevelWarn))
	before := logger.Config()
	if err := logger.Update(WithLevel("TRACE")); err == nil {
		t.Fatal("invalid update succeeded")
	}
	after := logger.Config()
	if before.Level != after.Level || before.Outputs != after.Outputs {
		t.Fatalf("invalid update changed the live config: before=%+v after=%+v", before, after)
	}
}

func TestUpdateMovesNewEventsToNewDirectories(t *testing.T) {
	first, second := tempPaths(t), tempPaths(t)
	logger := newTestLogger(t, "move", WithOutputs(Outputs{Text: true}), WithDirectory(first))
	logger.Info("BEFORE", "first directory")
	if err := logger.Update(WithDirectory(second)); err != nil {
		t.Fatal(err)
	}
	logger.Info("AFTER", "second directory")
	if text := readOnlyLog(t, first.Text, ".txt"); !strings.Contains(text, "BEFORE") || strings.Contains(text, "AFTER") {
		t.Fatalf("first directory content: %q", text)
	}
	if text := readOnlyLog(t, second.Text, ".txt"); !strings.Contains(text, "AFTER") {
		t.Fatalf("second directory content: %q", text)
	}
}
