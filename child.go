package vloggo

import "github.com/vinialx/vloggo-go/v3/internal/redact"

// Child returns a logger that adds values to the context of every event. values is copied and
// redacted now; keys override those of the parent context. The child shares the parent's
// configuration, outputs and lifecycle, so closing either closes both.
func (l *Logger) Child(values Data) *Logger {
	if l == nil || l.state == nil {
		return &Logger{}
	}
	redactPaths := l.Config().Redact
	merged := cloneData(l.context)
	for key, value := range redact.Data(map[string]any(values), redactPaths) {
		merged[key] = value
	}
	return &Logger{state: l.state, context: merged}
}

func cloneData(data Data) Data {
	result := make(Data, len(data))
	for key, value := range data {
		result[key] = value
	}
	return result
}
