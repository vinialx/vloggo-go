// Package format renders events as text lines and JSON lines, and builds dates, file names and
// event IDs.
package format

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/vinialx/vloggo-go/v3/internal/record"
)

// Service formats events of one client in one time zone.
type Service struct {
	Client   string
	Timezone string
	Location *time.Location
}

// New returns a Service. An empty or unknown timezone falls back to the local time zone.
func New(client, timezone string) *Service {
	if client == "" {
		client = "VLoggo"
	}
	if timezone == "" {
		timezone = time.Local.String()
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		location, timezone = time.Local, time.Local.String()
	}
	return &Service{Client: client, Timezone: timezone, Location: location}
}

// NewEventID returns a random UUID version 4.
func NewEventID() string {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		now := uint64(time.Now().UnixNano())
		for index := range id {
			id[index] = byte(now >> ((index % 8) * 8))
		}
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(id[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:]
}

// ShortID returns the "evt-" prefix plus the first 8 hex digits of eventID.
func ShortID(eventID string) string {
	compact := strings.ReplaceAll(strings.ToLower(eventID), "-", "")
	if len(compact) > 8 {
		compact = compact[:8]
	}
	return "evt-" + compact
}

// Date formats t in the service time zone as "02/01/2006 15:04:05.000".
func (s *Service) Date(t time.Time) string {
	return t.In(s.location()).Format("02/01/2006 15:04:05.000")
}

// ISODate formats t in UTC with millisecond precision.
func ISODate(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// Day returns the calendar day of t in the service time zone as "2006-01-02".
func (s *Service) Day(t time.Time) string {
	return t.In(s.location()).Format("2006-01-02")
}

// SegmentFilename returns "log-<day>.<ext>" for sequence 0 and "log-<day>.<NNN>.<ext>" after.
func (s *Service) SegmentFilename(extension string, date time.Time, sequence int) string {
	suffix := ""
	if sequence > 0 {
		suffix = fmt.Sprintf(".%03d", sequence)
	}
	return fmt.Sprintf("log-%s%s.%s", s.Day(date), suffix, strings.TrimPrefix(extension, "."))
}

func (s *Service) location() *time.Location {
	if s.Location == nil {
		return time.Local
	}
	return s.Location
}

// Line formats one event as a single terminal-safe text line with the short event ID.
func (s *Service) Line(entry record.Entry) string {
	timestamp := time.Now()
	if parsed, err := time.Parse(time.RFC3339Nano, entry.Timestamp); err == nil {
		timestamp = parsed
	}
	client := entry.Client
	if client == "" {
		client = s.Client
	}
	level := entry.Level
	if len(level) < 5 {
		level += strings.Repeat(" ", 5-len(level))
	}
	parts := make([]string, 0, len(entry.Context)+len(entry.Data)+1)
	parts = appendMetadata(parts, entry.Context)
	parts = appendMetadata(parts, entry.Data)
	if entry.Error != nil {
		details := map[string]any{}
		for _, key := range []string{"name", "message"} {
			if value, ok := entry.Error[key]; ok {
				details[key] = value
			}
		}
		parts = append(parts, "error="+displayValue(details))
	}
	suffix := ""
	if len(parts) > 0 {
		suffix = " > " + strings.Join(parts, " > ")
	}
	message := strings.Join(strings.Fields(safeText(entry.Message)), " ")
	return fmt.Sprintf(
		"[%s] [%s] [%s] [%s] [%s] : %s%s\n",
		headerSafe(client), s.Date(timestamp), ShortID(entry.EventID), level, headerSafe(entry.Code),
		message, suffix,
	)
}

// JSONLine encodes entry as one JSON object followed by a newline.
func JSONLine(entry record.Entry) string {
	line, err := json.Marshal(entry)
	if err != nil {
		fallback := map[string]string{
			"eventId": entry.EventID, "client": entry.Client, "level": entry.Level,
			"timestamp": entry.Timestamp, "code": entry.Code, "message": "[JSON serialization failed]",
		}
		line, _ = json.Marshal(fallback)
	}
	return string(line) + "\n"
}

// Caller returns "file.go:line" of the first frame outside the runtime, the testing package and
// the logger methods.
func Caller() string {
	for frame := 1; frame < 33; frame++ {
		pc, file, line, ok := runtime.Caller(frame)
		if !ok {
			break
		}
		if function := runtime.FuncForPC(pc); function != nil {
			name := function.Name()
			if strings.HasPrefix(name, "runtime.") || strings.HasPrefix(name, "testing.") ||
				strings.HasPrefix(name, "github.com/vinialx/vloggo-go/v3.(*Logger).") {
				continue
			}
		}
		return filepath.Base(file) + ":" + strconv.Itoa(line)
	}
	return "(unknown:0)"
}
