package remote

import (
	"fmt"
	"math"
	"sort"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"

	"github.com/vinialx/vloggo-go/v3/internal/record"
)

// logRecord maps entry to an OTLP log record. The message is the body; the code, event ID and
// caller are attributes, and context, data and error are map attributes with the same paths
// as the JSON line.
func logRecord(entry record.Entry) *logspb.LogRecord {
	var nanos uint64
	if parsed, err := time.Parse(time.RFC3339Nano, entry.Timestamp); err == nil && parsed.UnixNano() > 0 {
		nanos = uint64(parsed.UnixNano())
	}
	attributes := []*commonpb.KeyValue{
		stringAttribute("code", entry.Code),
		stringAttribute("eventId", entry.EventID),
		stringAttribute("caller", entry.Caller),
	}
	for _, field := range []struct {
		key    string
		values map[string]any
	}{{"context", entry.Context}, {"data", entry.Data}, {"error", entry.Error}} {
		if len(field.values) > 0 {
			attributes = append(attributes, &commonpb.KeyValue{Key: field.key, Value: anyValue(field.values)})
		}
	}
	return &logspb.LogRecord{
		TimeUnixNano:         nanos,
		ObservedTimeUnixNano: nanos,
		SeverityNumber:       severityNumber(entry.Level),
		SeverityText:         entry.Level,
		Body:                 &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: entry.Message}},
		Attributes:           attributes,
	}
}

// severityNumber maps a level to the first number of its OTLP severity range.
func severityNumber(level string) logspb.SeverityNumber {
	switch level {
	case record.LevelDebug:
		return logspb.SeverityNumber_SEVERITY_NUMBER_DEBUG
	case record.LevelInfo:
		return logspb.SeverityNumber_SEVERITY_NUMBER_INFO
	case record.LevelWarn:
		return logspb.SeverityNumber_SEVERITY_NUMBER_WARN
	case record.LevelError:
		return logspb.SeverityNumber_SEVERITY_NUMBER_ERROR
	case record.LevelFatal:
		return logspb.SeverityNumber_SEVERITY_NUMBER_FATAL
	default:
		return logspb.SeverityNumber_SEVERITY_NUMBER_UNSPECIFIED
	}
}

func stringAttribute(key, value string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: key, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: value}}}
}

// anyValue converts a sanitized value: nil, bool, string, integers, float64, map[string]any
// or []any. Map keys are sorted so equal events encode equally. Other types become strings.
func anyValue(value any) *commonpb.AnyValue {
	switch typed := value.(type) {
	case nil:
		return &commonpb.AnyValue{}
	case bool:
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_BoolValue{BoolValue: typed}}
	case string:
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: typed}}
	case int64:
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: typed}}
	case int:
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: int64(typed)}}
	case uint64:
		if typed > math.MaxInt64 {
			return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: fmt.Sprint(typed)}}
		}
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: int64(typed)}}
	case float64:
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_DoubleValue{DoubleValue: typed}}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		values := make([]*commonpb.KeyValue, 0, len(keys))
		for _, key := range keys {
			values = append(values, &commonpb.KeyValue{Key: key, Value: anyValue(typed[key])})
		}
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_KvlistValue{KvlistValue: &commonpb.KeyValueList{Values: values}}}
	case []any:
		values := make([]*commonpb.AnyValue, 0, len(typed))
		for _, item := range typed {
			values = append(values, anyValue(item))
		}
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_ArrayValue{ArrayValue: &commonpb.ArrayValue{Values: values}}}
	default:
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: fmt.Sprint(typed)}}
	}
}
