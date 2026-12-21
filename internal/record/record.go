// Package record defines the event shared by every output.
package record

// Level names. They match vloggo.Level values.
const (
	LevelDebug = "DEBUG"
	LevelInfo  = "INFO"
	LevelWarn  = "WARN"
	LevelError = "ERROR"
	LevelFatal = "FATAL"
)

// Entry is one sanitized event. Its JSON encoding is the line written to JSONL files, the JSON
// console format and the jsonl remote format.
type Entry struct {
	EventID   string         `json:"eventId"`
	Client    string         `json:"client"`
	Level     string         `json:"level"`
	Timestamp string         `json:"timestamp"`
	Code      string         `json:"code"`
	Caller    string         `json:"caller"`
	Message   string         `json:"message"`
	Context   map[string]any `json:"context,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
	Error     map[string]any `json:"error,omitempty"`
}
