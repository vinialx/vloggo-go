package file

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// cleanupLocked removes segments older than RetentionDays, then the oldest segments while the
// total size exceeds MaxTotalSize. Active segments are never removed.
func (s *Service) cleanupLocked(now time.Time) error {
	files, err := s.managedFiles()
	var failures []error
	if err != nil {
		failures = append(failures, err)
	}
	location := s.format.Location
	today := now.In(location)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, location)
	oldest := today.AddDate(0, 0, -(s.cfg.RetentionDays - 1))
	kept := files[:0]
	for _, file := range files {
		fileDate, parseErr := time.ParseInLocation("2006-01-02", file.day, location)
		if parseErr == nil && fileDate.Before(oldest) && !pathIsActive(file.filename) {
			if removeErr := removeManaged(file); removeErr != nil {
				failures = append(failures, removeErr)
			} else {
				continue
			}
		}
		kept = append(kept, file)
	}
	files = kept

	total := int64(0)
	for _, file := range files {
		total += file.size
	}
	if total > s.cfg.MaxTotalSize {
		sort.Slice(files, func(left, right int) bool {
			if files[left].day != files[right].day {
				return files[left].day < files[right].day
			}
			return files[left].sequence < files[right].sequence
		})
		for _, file := range files {
			if total <= s.cfg.MaxTotalSize {
				break
			}
			if pathIsActive(file.filename) {
				continue
			}
			if removeErr := removeManaged(file); removeErr != nil {
				failures = append(failures, removeErr)
			} else {
				total -= file.size
			}
		}
	}
	return errors.Join(failures...)
}

// managedFiles lists the regular segments of the enabled sinks.
func (s *Service) managedFiles() ([]managedLog, error) {
	filesByPath := make(map[string]managedLog)
	var failures []error
	for _, sink := range sinks {
		if !s.enabled(sink) {
			continue
		}
		entries, err := os.ReadDir(s.directory(sink))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			if reportErr := s.reportOnce(sink, fmt.Errorf("read log directory %s: %w", s.directory(sink), err)); reportErr != nil {
				failures = append(failures, reportErr)
			}
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			day, sequence, ok := parseManagedLog(entry.Name(), extension(sink))
			if !ok {
				continue
			}
			info, err := entry.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			filename := filepath.Join(s.directory(sink), entry.Name())
			filesByPath[filename] = managedLog{filename: filename, day: day, sequence: sequence, size: info.Size(), sink: sink}
		}
	}
	files := make([]managedLog, 0, len(filesByPath))
	for _, file := range filesByPath {
		files = append(files, file)
	}
	return files, errors.Join(failures...)
}

// removeManaged removes file unless it is active or no longer a regular file.
func removeManaged(file managedLog) error {
	if pathIsActive(file.filename) {
		return nil
	}
	info, err := os.Lstat(file.filename)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat managed log %s: %w", file.filename, err)
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	if err := os.Remove(file.filename); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove managed log %s: %w", file.filename, err)
	}
	return nil
}
