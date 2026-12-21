package vloggo

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// newTestLogger returns a logger whose default directories live in a temporary home and that
// is closed at the end of the test.
func newTestLogger(t *testing.T, client string, options ...Option) *Logger {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	logger, err := New(client, options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logger.Close(context.Background()) })
	return logger
}

// tempPaths returns text and JSON directories under a new temporary directory.
func tempPaths(t *testing.T) Paths {
	t.Helper()
	root := t.TempDir()
	return Paths{Text: filepath.Join(root, "txt"), JSON: filepath.Join(root, "json")}
}

func readJSONEntries(t *testing.T, directory string) []map[string]any {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	var records []map[string]any
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		content, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
			if line == "" {
				continue
			}
			var record map[string]any
			if err := json.Unmarshal([]byte(line), &record); err != nil {
				t.Fatalf("invalid JSONL line %q: %v", line, err)
			}
			records = append(records, record)
		}
	}
	return records
}

// readOnlyLog returns the content of the first file with extension ext in dir.
func readOnlyLog(t *testing.T, dir, ext string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ext {
			content, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			return string(content)
		}
	}
	t.Fatalf("no %s log found in %s", ext, dir)
	return ""
}

type syncBuffer struct {
	mu   sync.Mutex
	data strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.String()
}

type testError struct {
	Message string
	Code    string
	Cause   error
	Stack   string
}

func (e *testError) Error() string      { return e.Message }
func (e *testError) Unwrap() error      { return e.Cause }
func (e *testError) StackTrace() string { return e.Stack }

func ptr[T any](value T) *T { return &value }
