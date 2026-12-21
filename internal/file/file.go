// Package file writes the daily text and JSONL logs, rotates them by size and removes them by
// age and total size. It refuses to write through symbolic links.
package file

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/vinialx/vloggo-go/v3/internal/format"
	"github.com/vinialx/vloggo-go/v3/internal/record"
)

// Config selects the enabled sinks, their directories and the rotation limits.
type Config struct {
	Client        string
	Timezone      string
	Text          bool
	JSON          bool
	TextDir       string
	JSONDir       string
	RetentionDays int
	MaxFileSize   int64
	MaxTotalSize  int64
}

type sinkName string

const (
	textSink sinkName = "text"
	jsonSink sinkName = "json"
)

var sinks = []sinkName{textSink, jsonSink}

var (
	// fileOperationsMu serializes file work across services, which may share directories.
	fileOperationsMu sync.Mutex
	errUnsafeLogPath = errors.New("log target is a symlink or changed during open")
)

type fileState struct {
	filename string
	day      string
	sequence int
	ready    bool
}

// Service owns the active segment of each enabled sink.
type Service struct {
	cfg          Config
	format       *format.Service
	files        map[sinkName]fileState
	initialized  bool
	closed       bool
	mu           sync.Mutex
	reportedOnce map[string]bool
}

// New returns a Service. Call Initialize to create the directories and active segments.
func New(cfg Config) *Service {
	return &Service{
		cfg:          cfg,
		format:       format.New(cfg.Client, cfg.Timezone),
		files:        map[sinkName]fileState{textSink: {}, jsonSink: {}},
		reportedOnce: make(map[string]bool),
	}
}

// Initialize opens today's segments and applies retention.
func (s *Service) Initialize() error {
	fileOperationsMu.Lock()
	defer fileOperationsMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("file service is closed")
	}
	return s.initializeLocked(time.Now())
}

func (s *Service) initializeLocked(date time.Time) error {
	var failures []error
	for _, sink := range sinks {
		if !s.enabled(sink) {
			s.setFile(sink, fileState{})
			continue
		}
		if err := s.ensureLocked(sink, date, 0); err != nil {
			if reportErr := s.reportOnce(sink, fmt.Errorf("initialize %s log: %w", sink, err)); reportErr != nil {
				failures = append(failures, reportErr)
			}
		}
	}
	s.initialized = true
	if err := s.cleanupLocked(date); err != nil {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

// Write appends entry to every enabled sink. A failing sink is reported once until it recovers.
func (s *Service) Write(entry record.Entry) error {
	fileOperationsMu.Lock()
	defer fileOperationsMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("file service is closed")
	}
	if !s.initialized {
		if err := s.initializeLocked(time.Now()); err != nil && !s.cfg.Text && !s.cfg.JSON {
			return err
		}
	}
	date, err := time.Parse(time.RFC3339Nano, entry.Timestamp)
	if err != nil {
		date = time.Now()
	}
	var failures []error
	for _, sink := range sinks {
		if !s.enabled(sink) {
			continue
		}
		content := s.format.Line(entry)
		if sink == jsonSink {
			content = format.JSONLine(entry)
		}
		if err := s.writeSink(sink, date, content); err != nil {
			failures = append(failures, err)
		}
	}
	if err := s.cleanupLocked(date); err != nil {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

// writeSink appends content to the active segment of sink, reopening it once if it was replaced.
func (s *Service) writeSink(sink sinkName, date time.Time, content string) error {
	if err := s.ensureLocked(sink, date, int64(len(content))); err != nil {
		return s.reportOnce(sink, fmt.Errorf("select %s log file: %w", sink, err))
	}
	state := s.files[sink]
	if err := appendSafe(state.filename, content); err != nil {
		s.setFile(sink, fileState{day: state.day})
		if errors.Is(err, errUnsafeLogPath) {
			if retryErr := s.ensureLocked(sink, date, int64(len(content))); retryErr == nil {
				state = s.files[sink]
				err = appendSafe(state.filename, content)
			} else {
				err = errors.Join(err, retryErr)
			}
		}
		if err != nil {
			s.setFile(sink, fileState{day: state.day})
			return s.reportOnce(sink, fmt.Errorf("write %s log: %w", sink, err))
		}
	}
	delete(s.reportedOnce, string(sink)+":"+s.directory(sink))
	return nil
}

// Flush applies retention.
func (s *Service) Flush() error {
	fileOperationsMu.Lock()
	defer fileOperationsMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	return s.cleanupLocked(time.Now())
}

// Close releases the active segments. Later writes fail.
func (s *Service) Close() error {
	fileOperationsMu.Lock()
	defer fileOperationsMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	for _, sink := range sinks {
		s.setFile(sink, fileState{})
	}
	return nil
}

// reportOnce returns err only for the first failure of a sink directory until it recovers.
func (s *Service) reportOnce(sink sinkName, err error) error {
	key := string(sink) + ":" + s.directory(sink)
	if s.reportedOnce[key] {
		return nil
	}
	s.reportedOnce[key] = true
	return err
}

func (s *Service) enabled(sink sinkName) bool {
	if sink == textSink {
		return s.cfg.Text
	}
	return s.cfg.JSON
}

func (s *Service) directory(sink sinkName) string {
	if sink == textSink {
		return s.cfg.TextDir
	}
	return s.cfg.JSONDir
}

func extension(sink sinkName) string {
	if sink == textSink {
		return ".txt"
	}
	return ".jsonl"
}
