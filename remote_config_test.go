package vloggo

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRemoteOutputDefaults(t *testing.T) {
	logger := newTestLogger(t, "remote-defaults", WithOutputs(Outputs{}),
		WithRemoteOutputs(RemoteOutput{URL: "https://logs.example.com/insert/opentelemetry/v1/logs"}))
	outputs := logger.Config().RemoteOutputs
	if len(outputs) != 1 {
		t.Fatalf("got %d remote outputs", len(outputs))
	}
	want := RemoteOutput{
		Name: "logs.example.com/insert/opentelemetry/v1/logs", URL: "https://logs.example.com/insert/opentelemetry/v1/logs",
		Format: RemoteOTLPProtobuf, Timeout: DefaultRemoteTimeout,
		Batch:     RemoteBatch{MaxItems: DefaultRemoteBatchItems, MaxBytes: DefaultRemoteBatchBytes, Interval: DefaultRemoteBatchInterval},
		Retry:     RemoteRetry{MaxAttempts: DefaultRemoteMaxAttempts, MinBackoff: DefaultRemoteMinBackoff, MaxBackoff: DefaultRemoteMaxBackoff},
		QueueSize: DefaultRemoteQueueSize,
	}
	got := outputs[0]
	if got.Name != want.Name || got.Format != want.Format || got.Timeout != want.Timeout ||
		got.Batch != want.Batch || got.Retry != want.Retry || got.QueueSize != want.QueueSize {
		t.Fatalf("defaults:\n got %+v\nwant %+v", got, want)
	}
}

func TestRemoteOutputValidation(t *testing.T) {
	valid := "https://logs.example.com/v1/logs"
	for _, test := range []struct {
		name   string
		output RemoteOutput
		want   string
	}{
		{"missing URL", RemoteOutput{}, "absolute"},
		{"relative URL", RemoteOutput{URL: "/v1/logs"}, "absolute"},
		{"other scheme", RemoteOutput{URL: "ftp://logs.example.com"}, "absolute"},
		{"plain http", RemoteOutput{URL: "http://localhost:9428/v1/logs"}, "https"},
		{"credentials in URL", RemoteOutput{URL: "https://user:secret@logs.example.com"}, "credentials"},
		{"unknown format", RemoteOutput{URL: valid, Format: "xml"}, "format"},
		{"bad header name", RemoteOutput{URL: valid, Headers: map[string]string{"Bad Name": "x"}}, "header"},
		{"header injection", RemoteOutput{URL: valid, Headers: map[string]string{"X-Token": "a\r\nX-Evil: 1"}}, "header"},
		{"negative timeout", RemoteOutput{URL: valid, Timeout: -time.Second}, "nonnegative"},
		{"negative queue", RemoteOutput{URL: valid, QueueSize: -1}, "nonnegative"},
		{"backoff order", RemoteOutput{URL: valid, Retry: RemoteRetry{MinBackoff: time.Minute, MaxBackoff: time.Second}}, "backoff"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			_, err := New("remote-invalid", WithOutputs(Outputs{}), WithRemoteOutputs(test.output))
			if err == nil || !strings.Contains(err.Error(), test.want) || !strings.HasPrefix(err.Error(), "remote output 0: ") {
				t.Fatalf("error = %v, want one about %q", err, test.want)
			}
			if err != nil && strings.Contains(err.Error(), "secret") {
				t.Fatalf("error leaked a credential: %v", err)
			}
		})
	}
	logger := newTestLogger(t, "remote-insecure", WithOutputs(Outputs{}),
		WithRemoteOutputs(RemoteOutput{URL: "http://localhost:9428/insert/jsonline", Format: RemoteJSONLines, AllowInsecure: true}))
	if got := logger.Config().RemoteOutputs[0].Name; got != "localhost:9428/insert/jsonline" {
		t.Fatalf("name = %q", got)
	}
}

func TestRemoteHeadersAreMaskedAndKept(t *testing.T) {
	headers := map[string]string{"Authorization": "Bearer secret"}
	logger := newTestLogger(t, "remote-headers", WithOutputs(Outputs{}),
		WithRemoteOutputs(RemoteOutput{URL: "https://logs.example.com/v1/logs", Headers: headers}))
	headers["Authorization"] = "changed by the caller"

	cfg := logger.Config()
	if got := cfg.RemoteOutputs[0].Headers["Authorization"]; got != "[REDACTED]" {
		t.Fatalf("Config exposed a header value: %q", got)
	}
	cfg.RemoteOutputs[0].Headers["Authorization"] = "changed through Config"
	if err := logger.Update(WithLevel(LevelDebug)); err != nil {
		t.Fatal(err)
	}
	logger.state.mu.Lock()
	kept := logger.state.settings.cfg.RemoteOutputs[0].Headers["Authorization"]
	logger.state.mu.Unlock()
	if kept != "Bearer secret" {
		t.Fatalf("header value inside the logger = %q", kept)
	}
	if err := logger.Update(WithRemoteOutputs()); err != nil || len(logger.Config().RemoteOutputs) != 0 {
		t.Fatalf("remote outputs were not removed: %v", err)
	}
}

func TestRemoteOutputsFromJSON(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var input ConfigInput
	err := json.Unmarshal([]byte(`{
		"client": "remote-json",
		"outputs": {"text": false},
		"remoteOutputs": [{
			"name": "victorialogs",
			"url": "http://localhost:9428/insert/jsonline?_stream_fields=client",
			"format": "jsonl",
			"headers": {"Authorization": "Bearer secret"},
			"timeout": "3s",
			"batch": {"maxItems": 100, "interval": "250ms"},
			"retry": {"maxAttempts": 3, "minBackoff": 100, "maxBackoff": "2s"},
			"queueSize": 1000,
			"gzip": true,
			"resource": {"deployment.environment": "dev"},
			"allowInsecure": true
		}]
	}`), &input)
	if err != nil {
		t.Fatal(err)
	}
	logger, err := NewFromInput(input)
	if err != nil {
		t.Fatal(err)
	}
	output := logger.Config().RemoteOutputs[0]
	if output.Name != "victorialogs" || output.Format != RemoteJSONLines || output.Timeout != 3*time.Second ||
		output.Batch != (RemoteBatch{MaxItems: 100, MaxBytes: DefaultRemoteBatchBytes, Interval: 250 * time.Millisecond}) ||
		output.Retry != (RemoteRetry{MaxAttempts: 3, MinBackoff: 100 * time.Millisecond, MaxBackoff: 2 * time.Second}) ||
		output.QueueSize != 1000 || !output.Gzip || output.Resource["deployment.environment"] != "dev" {
		t.Fatalf("decoded remote output: %+v", output)
	}
}
