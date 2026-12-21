package vloggo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSizeRotationTotalLimitAndSymlinkSafety(t *testing.T) {
	paths := tempPaths(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("leave unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.Text, 0o700); err != nil {
		t.Fatal(err)
	}
	date := time.Now().Format("2006-01-02")
	if err := os.Symlink(outside, filepath.Join(paths.Text, "log-"+date+".txt")); err != nil {
		t.Fatal(err)
	}
	logger := newTestLogger(t, "rotation",
		WithOutputs(Outputs{Text: true}), WithDirectory(paths),
		WithRotation(Rotation{RetentionDays: 1000, MaxFileSize: 260, MaxTotalSize: 520}))
	for index := 0; index < 8; index++ {
		logger.Info(fmt.Sprintf("EVENT_%d", index), strings.Repeat("x", 80))
	}
	if err := logger.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(outside); err != nil || string(content) != "leave unchanged" {
		t.Fatalf("logger followed the symlink: content=%q err=%v", content, err)
	}
	entries, err := os.ReadDir(paths.Text)
	if err != nil {
		t.Fatal(err)
	}
	segments := 0
	var total int64
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "log-") || !strings.HasSuffix(entry.Name(), ".txt") || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		segments++
		total += info.Size()
		if info.Size() > 260 {
			t.Fatalf("segment exceeded the max file size: %s=%d", entry.Name(), info.Size())
		}
	}
	if segments < 2 || total > 520 {
		t.Fatalf("size rotation or total limit failed: segments=%d total=%d", segments, total)
	}
}

func TestRetentionDaysRemovesOldFiles(t *testing.T) {
	paths := tempPaths(t)
	if err := os.MkdirAll(paths.Text, 0o755); err != nil {
		t.Fatal(err)
	}
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	old := time.Now().AddDate(0, 0, -2).Format("2006-01-02")
	names := []string{"log-" + old + ".txt", "log-" + old + ".001.txt", "log-" + yesterday + ".txt", "notes.txt"}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(paths.Text, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	newTestLogger(t, "retention",
		WithOutputs(Outputs{Text: true}), WithDirectory(paths), WithRotation(Rotation{RetentionDays: 2}))

	for _, name := range names[:2] {
		if _, err := os.Stat(filepath.Join(paths.Text, name)); !os.IsNotExist(err) {
			t.Fatalf("%s is older than the retention and was kept: %v", name, err)
		}
	}
	for _, name := range names[2:] {
		if _, err := os.Stat(filepath.Join(paths.Text, name)); err != nil {
			t.Fatalf("%s was removed: %v", name, err)
		}
	}
}
