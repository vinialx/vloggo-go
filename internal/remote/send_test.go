package remote

import (
	"net/http"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestOTLPPartialSuccessCountsRejectedAsDropped(t *testing.T) {
	partial := protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.VarintType), 1)
	response := protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), partial)
	r := newReceiver(t, func(_ int, w http.ResponseWriter) { _, _ = w.Write(response) })
	cfg := testConfig(r.server.URL)
	cfg.Format = FormatOTLPProtobuf
	output := startOutput(t, cfg)
	output.Enqueue(testEntry("A"))
	output.Enqueue(testEntry("B"))
	flush(t, output)
	if stats := output.Stats(); stats.Sent != 1 || stats.Dropped != 1 {
		t.Fatalf("stats %+v", stats)
	}
	if got := r.requests[0].Header.Get("Content-Type"); got != "application/x-protobuf" {
		t.Fatalf("content type %q", got)
	}
}

func TestOTLPJSONPartialSuccess(t *testing.T) {
	output := &Output{cfg: Config{Format: FormatOTLPJSON}}
	for answer, want := range map[string]uint64{
		`{"partialSuccess":{"rejectedLogRecords":"2"}}`: 2,
		`{"partialSuccess":{"rejectedLogRecords":3}}`:   3,
		`{}`: 0,
		``:   0,
	} {
		if got := output.rejected([]byte(answer)); got != want {
			t.Errorf("rejected(%q) = %d, want %d", answer, got, want)
		}
	}
}

func TestBackoffAndRetryAfter(t *testing.T) {
	for attempt := 1; attempt <= 6; attempt++ {
		delay := backoff(attempt, 100*time.Millisecond, time.Second, 0)
		ceiling := min(100*time.Millisecond<<(attempt-1), time.Second)
		if delay < ceiling/2 || delay > ceiling {
			t.Fatalf("attempt %d: delay %s outside [%s, %s]", attempt, delay, ceiling/2, ceiling)
		}
	}
	if delay := backoff(1, time.Millisecond, time.Second, 10*time.Second); delay != time.Second {
		t.Fatalf("Retry-After was not capped: %s", delay)
	}
	if retryAfter("3") != 3*time.Second || retryAfter("soon") != 0 {
		t.Fatal("Retry-After seconds")
	}
	if delay := retryAfter(time.Now().Add(2 * time.Second).UTC().Format(http.TimeFormat)); delay <= 0 || delay > 2*time.Second {
		t.Fatalf("Retry-After date: %s", delay)
	}
}
