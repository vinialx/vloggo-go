//go:build integration

package vloggo

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// victoriaLogsURL is the VictoriaLogs of docker-compose.yml, or VLOGGO_VICTORIALOGS_URL. It
// waits up to 10 seconds for /health and skips the test when it never answers.
func victoriaLogsURL(t *testing.T) string {
	t.Helper()
	base := os.Getenv("VLOGGO_VICTORIALOGS_URL")
	if base == "" {
		base = "http://127.0.0.1:19428"
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		response, err := http.Get(base + "/health")
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return base
			}
		}
		if time.Now().After(deadline) {
			t.Skipf("VictoriaLogs is not running at %s (docker compose up -d): %v", base, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// TestIntegrationVictoriaLogs sends one event per format and reads it back by event field.
// VictoriaLogs refuses OTLP JSON, so that format must fail with a final HTTP 400.
func TestIntegrationVictoriaLogs(t *testing.T) {
	base := victoriaLogsURL(t)
	run := fmt.Sprintf("run-%d", time.Now().UnixNano())
	for _, test := range []struct {
		format RemoteFormat
		path   string
		stored bool
	}{
		{RemoteOTLPProtobuf, "/insert/opentelemetry/v1/logs", true},
		{RemoteJSONLines, "/insert/jsonline?_msg_field=message&_time_field=timestamp&_stream_fields=client", true},
		{RemoteOTLPJSON, "/insert/opentelemetry/v1/logs", false},
	} {
		t.Run(string(test.format), func(t *testing.T) {
			errs := &syncBuffer{}
			client := "vloggo-it-" + strings.ReplaceAll(string(test.format), "-", "")
			runID := run + "-" + string(test.format)
			logger := newTestLogger(t, client,
				WithOutputs(Outputs{Console: true}), WithConsoleWriters(io.Discard, errs), WithRedact("password"),
				WithRemoteOutputs(RemoteOutput{
					URL: base + test.path, Format: test.format, Gzip: true, AllowInsecure: true,
					Resource: map[string]string{"deployment.environment": "integration"},
					Retry:    RemoteRetry{MaxAttempts: 2, MinBackoff: 10 * time.Millisecond, MaxBackoff: 50 * time.Millisecond},
				}))
			logger.Child(Data{"runId": runID, "condominioId": "c-42"}).
				Warn("IT_EVENT", "integration event", Data{"password": "never-stored", "attempt": 1})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := logger.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			stats := logger.Stats()[0]
			if !test.stored {
				if stats.Failed != 1 || !strings.Contains(errs.String(), "HTTP 400") {
					t.Fatalf("OTLP JSON: stats %+v, diagnostics %q", stats, errs.String())
				}
				return
			}
			if stats.Sent != 1 {
				t.Fatalf("stats %+v, diagnostics %q", stats, errs.String())
			}
			rows := queryEventually(t, base, fmt.Sprintf(`context.runId:%q AND context.condominioId:"c-42"`, runID))
			if len(rows) != 1 {
				t.Fatalf("got %d rows: %v", len(rows), rows)
			}
			row := rows[0]
			if row["_msg"] != "integration event" || row["code"] != "IT_EVENT" || row["data.attempt"] != "1" {
				t.Fatalf("stored row %v", row)
			}
			for key, value := range row {
				if strings.Contains(value, "never-stored") {
					t.Fatalf("field %s stored the redacted secret", key)
				}
			}
			if test.format == RemoteOTLPProtobuf && (row["service.name"] != client || row["severity_text"] != "WARN" ||
				row["deployment.environment"] != "integration") {
				t.Fatalf("OTLP fields %v", row)
			}
			if test.format == RemoteJSONLines && (row["client"] != client || row["level"] != "WARN") {
				t.Fatalf("JSON line fields %v", row)
			}
		})
	}
}

// queryEventually runs a LogsQL query until it returns rows or 10 seconds pass.
func queryEventually(t *testing.T, base, query string) []map[string]string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		response, err := http.PostForm(base+"/select/logsql/query", url.Values{"query": {query}})
		if err != nil {
			t.Fatal(err)
		}
		var rows []map[string]string
		scanner := bufio.NewScanner(response.Body)
		for scanner.Scan() {
			var row map[string]string
			if json.Unmarshal(scanner.Bytes(), &row) == nil {
				rows = append(rows, row)
			}
		}
		_ = response.Body.Close()
		if len(rows) > 0 {
			return rows
		}
		if time.Now().After(deadline) {
			t.Fatalf("no rows for %s", query)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
