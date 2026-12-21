package vloggo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// remoteReceiver records request bodies and answers with status.
type remoteReceiver struct {
	mu      sync.Mutex
	bodies  []string
	status  int
	block   chan struct{}
	server  *httptest.Server
	headers []http.Header
}

func newRemoteReceiver(t *testing.T, status int) *remoteReceiver {
	t.Helper()
	r := &remoteReceiver{status: status}
	r.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		r.mu.Lock()
		r.bodies = append(r.bodies, string(body))
		r.headers = append(r.headers, request.Header.Clone())
		block := r.block
		r.mu.Unlock()
		if block != nil {
			<-block
		}
		w.WriteHeader(r.status)
	}))
	t.Cleanup(r.server.Close)
	return r
}

func (r *remoteReceiver) all() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.bodies, "")
}

func remoteOutput(url string, format RemoteFormat) RemoteOutput {
	return RemoteOutput{
		URL: url, Format: format, AllowInsecure: true,
		Headers: map[string]string{"Authorization": "Bearer ingest-token"},
		Batch:   RemoteBatch{Interval: time.Hour},
		Retry:   RemoteRetry{MaxAttempts: 1},
	}
}

func TestRemoteJSONLinesAreRedactedEvents(t *testing.T) {
	receiver := newRemoteReceiver(t, http.StatusOK)
	logger := newTestLogger(t, "remote-jsonl", WithOutputs(Outputs{}), WithRedact("password"),
		WithRemoteOutputs(remoteOutput(receiver.server.URL+"/insert/jsonline", RemoteJSONLines)))
	logger.Child(Data{"condominioId": "c-1", "password": "child-secret"}).
		Info("LOGIN", "Credentials checked", Data{"password": "data-secret", "user": "ada"})
	if err := logger.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	var line map[string]any
	if err := json.Unmarshal([]byte(receiver.all()), &line); err != nil {
		t.Fatalf("body is not one JSON line: %q", receiver.all())
	}
	if line["code"] != "LOGIN" || line["context"].(map[string]any)["condominioId"] != "c-1" || line["data"].(map[string]any)["user"] != "ada" {
		t.Fatalf("line %v", line)
	}
	if strings.Contains(receiver.all(), "secret") {
		t.Fatalf("remote body leaked a secret: %s", receiver.all())
	}
	if receiver.headers[0].Get("Authorization") != "Bearer ingest-token" {
		t.Fatal("header not sent")
	}
	if stats := logger.Stats(); len(stats) != 1 || stats[0].Sent != 1 || stats[0].Name != strings.TrimPrefix(receiver.server.URL, "http://")+"/insert/jsonline" {
		t.Fatalf("stats %+v", stats)
	}
}

func TestRemoteOTLPProtobufResource(t *testing.T) {
	receiver := newRemoteReceiver(t, http.StatusOK)
	output := remoteOutput(receiver.server.URL+"/v1/logs", RemoteOTLPProtobuf)
	output.Resource = map[string]string{"service.instance.id": "gw-1"}
	logger := newTestLogger(t, "remote-otlp", WithOutputs(Outputs{}), WithRemoteOutputs(output))
	logger.Warn("SLOW", "slow request")
	if err := logger.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	body := []byte(receiver.all())
	_, _, length := protowire.ConsumeTag(body)
	value, _ := protowire.ConsumeBytes(body[length:])
	var resourceLogs logspb.ResourceLogs
	if err := proto.Unmarshal(value, &resourceLogs); err != nil {
		t.Fatal(err)
	}
	resource := map[string]string{}
	for _, attribute := range resourceLogs.GetResource().GetAttributes() {
		resource[attribute.GetKey()] = attribute.GetValue().GetStringValue()
	}
	if resource["service.name"] != "remote-otlp" || resource["service.instance.id"] != "gw-1" {
		t.Fatalf("resource %v", resource)
	}
	if record := resourceLogs.GetScopeLogs()[0].GetLogRecords()[0]; record.GetSeverityText() != "WARN" || record.GetBody().GetStringValue() != "slow request" {
		t.Fatalf("record %v", record)
	}
}

func TestRemoteFailureIsReportedOnTheConsoleOnly(t *testing.T) {
	receiver := newRemoteReceiver(t, http.StatusBadRequest)
	errs := &syncBuffer{}
	logger := newTestLogger(t, "remote-fail", WithOutputs(Outputs{Console: true}), WithConsoleWriters(io.Discard, errs),
		WithRemoteOutputs(remoteOutput(receiver.server.URL, RemoteJSONLines)))
	logger.Info("ONE", "first")
	_ = logger.Flush(context.Background())
	logger.Info("TWO", "second")
	_ = logger.Flush(context.Background())
	if count := strings.Count(errs.String(), "[REMOTE_SEND]"); count != 1 || !strings.Contains(errs.String(), "HTTP 400") {
		t.Fatalf("diagnostics: %q", errs.String())
	}
	if strings.Contains(errs.String(), "ingest-token") || strings.Contains(receiver.all(), "REMOTE_SEND") {
		t.Fatal("diagnostic leaked the header or went to the remote output")
	}
	if stats := logger.Stats(); stats[0].Failed != 2 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestRemoteDoesNotBlockLoggingAndCloseDrains(t *testing.T) {
	receiver := newRemoteReceiver(t, http.StatusOK)
	receiver.block = make(chan struct{})
	output := remoteOutput(receiver.server.URL, RemoteJSONLines)
	output.Batch.MaxItems = 1
	logger, err := New("remote-close", WithOutputs(Outputs{}), WithRemoteOutputs(output))
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	for range 50 {
		logger.Info("FAST", "logging must not wait for the receiver")
	}
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("logging waited for the receiver: %s", elapsed)
	}
	receiver.mu.Lock()
	close(receiver.block)
	receiver.block = nil
	receiver.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := logger.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(receiver.all(), `"code":"FAST"`); got != 50 {
		t.Fatalf("Close sent %d of 50 events", got)
	}
}

func TestUpdateKeepsUnchangedRemoteOutputs(t *testing.T) {
	receiver := newRemoteReceiver(t, http.StatusOK)
	logger := newTestLogger(t, "remote-update", WithOutputs(Outputs{}),
		WithRemoteOutputs(remoteOutput(receiver.server.URL, RemoteJSONLines)))
	logger.Info("ONE", "first")
	_ = logger.Flush(context.Background())
	if err := logger.Update(WithLevel(LevelDebug)); err != nil {
		t.Fatal(err)
	}
	if stats := logger.Stats(); stats[0].Sent != 1 {
		t.Fatalf("unrelated update reset the remote output: %+v", stats)
	}
	changed := remoteOutput(receiver.server.URL, RemoteJSONLines)
	changed.Name = "renamed"
	if err := logger.Update(WithRemoteOutputs(changed)); err != nil {
		t.Fatal(err)
	}
	if stats := logger.Stats(); stats[0].Name != "renamed" || stats[0].Sent != 0 {
		t.Fatalf("replaced output stats %+v", stats)
	}
	logger.Debug("TWO", "second")
	_ = logger.Flush(context.Background())
	if !strings.Contains(receiver.all(), `"code":"TWO"`) {
		t.Fatal("new output did not send")
	}
}
