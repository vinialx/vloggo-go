package file

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	activePathsMu sync.Mutex
	// activePaths counts the services using each segment, so cleanup never removes one in use.
	activePaths = make(map[string]int)
)

type managedLog struct {
	filename string
	day      string
	sequence int
	size     int64
	sink     sinkName
}

// ensureLocked selects the segment of sink for date that still fits nextBytes, creating the
// next sequence when the latest one is full or unsafe.
func (s *Service) ensureLocked(sink sinkName, date time.Time, nextBytes int64) error {
	directory := s.directory(sink)
	day := s.format.Day(date)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	candidates, err := s.candidates(sink, day)
	if err != nil {
		return err
	}
	var selected *managedLog
	if len(candidates) > 0 {
		state := s.files[sink]
		if state.ready && state.day == day && filepath.Dir(state.filename) == directory && state.sequence == candidates[0].sequence {
			if size, statErr := fileSize(state.filename); statErr == nil && s.fits(size, nextBytes) {
				selected = &managedLog{filename: state.filename, day: day, sequence: state.sequence, size: size, sink: sink}
			}
		}
		if selected == nil && s.fits(candidates[0].size, nextBytes) {
			selected = &candidates[0]
		}
	}
	if selected == nil {
		sequence := 0
		if len(candidates) > 0 {
			sequence = candidates[0].sequence + 1
		}
		for attempt := 0; attempt < 1000; attempt++ {
			filename := filepath.Join(directory, s.format.SegmentFilename(extension(sink), date, sequence))
			if createErr := appendSafe(filename, ""); createErr == nil {
				selected = &managedLog{filename: filename, day: day, sequence: sequence, sink: sink}
				break
			} else if !errors.Is(createErr, errUnsafeLogPath) {
				return createErr
			}
			sequence++
		}
		if selected == nil {
			return fmt.Errorf("could not allocate a safe log segment in %s", directory)
		}
	} else if err := appendSafe(selected.filename, ""); err != nil {
		return err
	}
	s.setFile(sink, fileState{filename: selected.filename, day: day, sequence: selected.sequence, ready: true})
	delete(s.reportedOnce, string(sink)+":"+directory)
	return nil
}

// fits reports whether nextBytes fit in a segment of size. An empty segment always fits.
func (s *Service) fits(size, nextBytes int64) bool {
	return size == 0 || size+nextBytes <= s.cfg.MaxFileSize
}

// candidates returns the regular segments of sink for day, highest sequence first.
func (s *Service) candidates(sink sinkName, day string) ([]managedLog, error) {
	entries, err := os.ReadDir(s.directory(sink))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	files := make([]managedLog, 0)
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		fileDay, sequence, ok := parseManagedLog(entry.Name(), extension(sink))
		if !ok || fileDay != day {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, managedLog{
			filename: filepath.Join(s.directory(sink), entry.Name()),
			day:      fileDay, sequence: sequence, size: info.Size(), sink: sink,
		})
	}
	sort.Slice(files, func(left, right int) bool { return files[left].sequence > files[right].sequence })
	return files, nil
}

// setFile replaces the active segment of sink and updates activePaths.
func (s *Service) setFile(sink sinkName, state fileState) {
	previous := s.files[sink]
	if previous.ready && (!state.ready || previous.filename != state.filename) {
		activePathsMu.Lock()
		activePaths[previous.filename]--
		if activePaths[previous.filename] <= 0 {
			delete(activePaths, previous.filename)
		}
		activePathsMu.Unlock()
	}
	s.files[sink] = state
	if state.ready && (!previous.ready || previous.filename != state.filename) {
		activePathsMu.Lock()
		activePaths[state.filename]++
		activePathsMu.Unlock()
	}
}

func pathIsActive(filename string) bool {
	activePathsMu.Lock()
	defer activePathsMu.Unlock()
	return activePaths[filename] > 0
}

// parseManagedLog parses "log-<day><ext>" and "log-<day>.<sequence><ext>".
func parseManagedLog(name, extension string) (string, int, bool) {
	if !strings.HasPrefix(name, "log-") || !strings.HasSuffix(name, extension) {
		return "", 0, false
	}
	stem := strings.TrimSuffix(strings.TrimPrefix(name, "log-"), extension)
	day := stem
	sequence := 0
	if len(stem) > len("2006-01-02") {
		if len(stem) < 12 || stem[10] != '.' {
			return "", 0, false
		}
		day = stem[:10]
		parsed, err := strconv.Atoi(stem[11:])
		if err != nil || parsed < 1 {
			return "", 0, false
		}
		sequence = parsed
	}
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return "", 0, false
	}
	return day, sequence, true
}

func fileSize(filename string) (int64, error) {
	info, err := os.Lstat(filename)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, errUnsafeLogPath
	}
	return info.Size(), nil
}

// appendSafe appends content to filename, creating it, and fails with errUnsafeLogPath when the
// path is not a regular file or was swapped between the checks and the open.
func appendSafe(filename, content string) error {
	before, err := os.Lstat(filename)
	if err == nil && !before.Mode().IsRegular() {
		return errUnsafeLogPath
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	file, err := os.OpenFile(filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	opened, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return err
	}
	after, err := os.Lstat(filename)
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(opened, after) {
		_ = file.Close()
		return errUnsafeLogPath
	}
	if content != "" {
		if _, err := file.WriteString(content); err != nil {
			_ = file.Close()
			return err
		}
	}
	return file.Close()
}
