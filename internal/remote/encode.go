// Package remote sends events to log receivers over HTTP: the wire encoders and one queue and
// worker per output. It receives events already redacted.
package remote

import (
	"fmt"
	"sort"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/vinialx/vloggo-go/v3/internal/format"
	"github.com/vinialx/vloggo-go/v3/internal/record"
)

// Wire formats. They match vloggo.RemoteFormat values.
const (
	FormatOTLPProtobuf = "otlp-protobuf"
	FormatOTLPJSON     = "otlp-json"
	FormatJSONLines    = "jsonl"
)

// scopeName is the OTLP instrumentation scope of every record.
const scopeName = "github.com/vinialx/vloggo-go"

// piece is one event encoded for its format, with its encoded size.
type piece struct {
	size int
	line []byte
	log  *logspb.LogRecord
}

// encoder turns events into request bodies of one format.
type encoder struct {
	format   string
	resource *resourcepb.Resource
}

// newEncoder returns the encoder of format. resource holds the OTLP resource attributes.
func newEncoder(wireFormat string, resource map[string]string) (*encoder, error) {
	switch wireFormat {
	case FormatOTLPProtobuf, FormatOTLPJSON, FormatJSONLines:
	default:
		return nil, fmt.Errorf("unknown remote format %q", wireFormat)
	}
	keys := make([]string, 0, len(resource))
	for key := range resource {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	attributes := make([]*commonpb.KeyValue, 0, len(keys))
	for _, key := range keys {
		attributes = append(attributes, stringAttribute(key, resource[key]))
	}
	return &encoder{format: wireFormat, resource: &resourcepb.Resource{Attributes: attributes}}, nil
}

// contentType is the Content-Type of the request body.
func (e *encoder) contentType() string {
	switch e.format {
	case FormatOTLPProtobuf:
		return "application/x-protobuf"
	case FormatOTLPJSON:
		return "application/json"
	default:
		return "application/stream+json"
	}
}

// piece encodes one event. Its size is the bytes it adds to a body, envelope excluded.
func (e *encoder) piece(entry record.Entry) piece {
	switch e.format {
	case FormatJSONLines:
		line := []byte(format.JSONLine(entry))
		return piece{size: len(line), line: line}
	case FormatOTLPJSON:
		log := logRecord(entry)
		encoded, err := jsonOptions.Marshal(log)
		size := len(encoded) + 1
		if err != nil {
			size = proto.Size(log) * 2
		}
		return piece{size: size, log: log}
	default:
		log := logRecord(entry)
		size := proto.Size(log)
		return piece{size: size + protowire.SizeTag(2) + protowire.SizeVarint(uint64(size)), log: log}
	}
}

// jsonOptions follow the OTLP/JSON rules: camelCase names and enums as numbers.
var jsonOptions = protojson.MarshalOptions{UseEnumNumbers: true}

// body encodes pieces as one request body.
func (e *encoder) body(pieces []piece) ([]byte, error) {
	if e.format == FormatJSONLines {
		var body []byte
		for _, item := range pieces {
			body = append(body, item.line...)
		}
		return body, nil
	}
	logs := make([]*logspb.LogRecord, 0, len(pieces))
	for _, item := range pieces {
		logs = append(logs, item.log)
	}
	resourceLogs := &logspb.ResourceLogs{
		Resource:  e.resource,
		ScopeLogs: []*logspb.ScopeLogs{{Scope: &commonpb.InstrumentationScope{Name: scopeName}, LogRecords: logs}},
	}
	if e.format == FormatOTLPJSON {
		encoded, err := jsonOptions.Marshal(resourceLogs)
		if err != nil {
			return nil, fmt.Errorf("encode OTLP JSON: %w", err)
		}
		return append(append([]byte(`{"resourceLogs":[`), encoded...), "]}"...), nil
	}
	encoded, err := proto.Marshal(resourceLogs)
	if err != nil {
		return nil, fmt.Errorf("encode OTLP protobuf: %w", err)
	}
	// ExportLogsServiceRequest has one field, resource_logs = 1. Writing it here avoids the
	// collector package, which imports gRPC.
	return protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), encoded), nil
}
