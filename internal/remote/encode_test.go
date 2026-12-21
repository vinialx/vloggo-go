package remote

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/vinialx/vloggo-go/v3/internal/record"
)

func testEntry(code string) record.Entry {
	return record.Entry{
		EventID: "550e8400-e29b-41d4-a716-446655440000", Client: "api", Level: record.LevelWarn,
		Timestamp: "2026-11-12T17:32:09.041Z", Code: code, Caller: "main.go:29", Message: "Query took too long",
		Context: map[string]any{"requestId": "req-8f21", "condominioId": "c-1"},
		Data:    map[string]any{"ms": int64(1840), "ok": false, "tags": []any{"a", float64(1.5)}, "none": nil},
		Error:   map[string]any{"name": "Error", "message": "timeout"},
	}
}

func encodeBody(t *testing.T, wireFormat string, entries ...record.Entry) ([]byte, *encoder) {
	t.Helper()
	enc, err := newEncoder(wireFormat, map[string]string{"service.name": "api", "deployment.environment": "test"})
	if err != nil {
		t.Fatal(err)
	}
	pieces := make([]piece, 0, len(entries))
	for _, entry := range entries {
		pieces = append(pieces, enc.piece(entry))
	}
	body, err := enc.body(pieces)
	if err != nil {
		t.Fatal(err)
	}
	return body, enc
}

func TestOTLPProtobufDecodesBack(t *testing.T) {
	body, enc := encodeBody(t, FormatOTLPProtobuf, testEntry("FIRST"), testEntry("SECOND"))
	if enc.contentType() != "application/x-protobuf" {
		t.Fatalf("content type %q", enc.contentType())
	}
	number, kind, length := protowire.ConsumeTag(body)
	if number != 1 || kind != protowire.BytesType || length < 0 {
		t.Fatalf("envelope tag %d %d", number, kind)
	}
	value, read := protowire.ConsumeBytes(body[length:])
	if read < 0 || length+read != len(body) {
		t.Fatal("envelope does not hold exactly one resource_logs field")
	}
	var resourceLogs logspb.ResourceLogs
	if err := proto.Unmarshal(value, &resourceLogs); err != nil {
		t.Fatal(err)
	}
	checkResourceLogs(t, &resourceLogs)
}

func TestOTLPJSONDecodesBack(t *testing.T) {
	body, enc := encodeBody(t, FormatOTLPJSON, testEntry("FIRST"), testEntry("SECOND"))
	if enc.contentType() != "application/json" {
		t.Fatalf("content type %q", enc.contentType())
	}
	var request struct {
		ResourceLogs []json.RawMessage `json:"resourceLogs"`
	}
	if err := json.Unmarshal(body, &request); err != nil || len(request.ResourceLogs) != 1 {
		t.Fatalf("OTLP JSON envelope: %v %s", err, body)
	}
	if !strings.Contains(string(body), `"severityNumber":13`) || !strings.Contains(string(body), `"timeUnixNano":"1794504729041000000"`) {
		t.Fatalf("OTLP JSON must use enum numbers and camelCase: %s", body)
	}
	var resourceLogs logspb.ResourceLogs
	if err := protojson.Unmarshal(request.ResourceLogs[0], &resourceLogs); err != nil {
		t.Fatal(err)
	}
	checkResourceLogs(t, &resourceLogs)
}

func TestJSONLinesAreTheFileLines(t *testing.T) {
	body, enc := encodeBody(t, FormatJSONLines, testEntry("FIRST"), testEntry("SECOND"))
	if enc.contentType() != "application/stream+json" {
		t.Fatalf("content type %q", enc.contentType())
	}
	scanner := bufio.NewScanner(bytes.NewReader(body))
	var codes []string
	for scanner.Scan() {
		var line map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			t.Fatal(err)
		}
		codes = append(codes, line["code"].(string))
		if line["context"].(map[string]any)["condominioId"] != "c-1" || line["client"] != "api" {
			t.Fatalf("line fields: %v", line)
		}
	}
	if strings.Join(codes, ",") != "FIRST,SECOND" {
		t.Fatalf("codes %v", codes)
	}
}

func TestPieceSizeMatchesBodyGrowth(t *testing.T) {
	for _, wireFormat := range []string{FormatOTLPProtobuf, FormatOTLPJSON, FormatJSONLines} {
		one, enc := encodeBody(t, wireFormat, testEntry("A"))
		two, _ := encodeBody(t, wireFormat, testEntry("A"), testEntry("A"))
		size := enc.piece(testEntry("A")).size
		growth := len(two) - len(one)
		// protojson output has unstable whitespace, so its size is an estimate.
		tolerance := 0
		if wireFormat == FormatOTLPJSON {
			tolerance = 4
		}
		if growth < size-tolerance || growth > size+tolerance {
			t.Errorf("%s: piece size %d, body grew %d", wireFormat, size, growth)
		}
	}
}

func checkResourceLogs(t *testing.T, resourceLogs *logspb.ResourceLogs) {
	t.Helper()
	resource := map[string]string{}
	for _, attribute := range resourceLogs.GetResource().GetAttributes() {
		resource[attribute.GetKey()] = attribute.GetValue().GetStringValue()
	}
	if resource["service.name"] != "api" || resource["deployment.environment"] != "test" {
		t.Fatalf("resource %v", resource)
	}
	scope := resourceLogs.GetScopeLogs()[0]
	if scope.GetScope().GetName() != scopeName || len(scope.GetLogRecords()) != 2 {
		t.Fatalf("scope logs %v", scope)
	}
	log := scope.GetLogRecords()[1]
	if log.GetSeverityNumber() != logspb.SeverityNumber_SEVERITY_NUMBER_WARN || log.GetSeverityText() != "WARN" ||
		log.GetBody().GetStringValue() != "Query took too long" || log.GetTimeUnixNano() != 1794504729041000000 {
		t.Fatalf("log record %v", log)
	}
	attributes := map[string]*commonpb.AnyValue{}
	for _, attribute := range log.GetAttributes() {
		attributes[attribute.GetKey()] = attribute.GetValue()
	}
	if attributes["code"].GetStringValue() != "SECOND" || attributes["eventId"].GetStringValue() == "" || attributes["caller"].GetStringValue() != "main.go:29" {
		t.Fatalf("attributes %v", attributes)
	}
	data := map[string]*commonpb.AnyValue{}
	for _, value := range attributes["data"].GetKvlistValue().GetValues() {
		data[value.GetKey()] = value.GetValue()
	}
	if data["ms"].GetIntValue() != 1840 || data["ok"].GetBoolValue() || data["tags"].GetArrayValue().GetValues()[1].GetDoubleValue() != 1.5 {
		t.Fatalf("data %v", data)
	}
	if attributes["context"].GetKvlistValue().GetValues()[0].GetKey() != "condominioId" || attributes["error"] == nil {
		t.Fatalf("context or error %v", attributes)
	}
}

func TestNoGRPCDependency(t *testing.T) {
	output, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Skipf("go list unavailable: %v", err)
	}
	if strings.Contains(string(output), "google.golang.org/grpc") {
		t.Fatal("internal/remote depends on gRPC")
	}
}
