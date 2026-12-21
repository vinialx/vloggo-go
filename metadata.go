package vloggo

import "github.com/vinialx/vloggo-go/v3/internal/redact"

// collectMetadata merges the sanitized fields of values and returns the first error found,
// either passed directly or as the "error" field of a map. A value that is not an object is
// stored under "value".
func collectMetadata(values []any, patterns []string) (map[string]any, error) {
	data := make(map[string]any)
	var eventError error
	for _, value := range values {
		if value == nil {
			continue
		}
		if err, ok := value.(error); ok {
			if eventError == nil {
				eventError = err
			}
			continue
		}
		sanitized := redact.Sanitize(value, patterns)
		fields, ok := sanitized.(map[string]any)
		if !ok {
			data["value"] = sanitized
			continue
		}
		for key, field := range fields {
			if err, ok := errorField(value, key); ok && eventError == nil {
				eventError = err
				continue
			}
			data[key] = field
		}
	}
	if eventError != nil {
		delete(data, "error")
	}
	return data, eventError
}

// errorField returns value["error"] when value is a map whose "error" key holds an error.
func errorField(value any, key string) (error, bool) {
	if key != "error" {
		return nil, false
	}
	switch fields := value.(type) {
	case map[string]any:
		err, ok := fields[key].(error)
		return err, ok
	case Data:
		err, ok := fields[key].(error)
		return err, ok
	default:
		return nil, false
	}
}
