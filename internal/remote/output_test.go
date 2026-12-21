package remote

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// receiver records the JSON lines of every request and answers with respond.
type receiver struct {
	mu       sync.Mutex
	requests []*http.Request
	bodies   [][]byte
	respond  func(attempt int, w http.ResponseWriter)
	server   *httptest.Server
}

func newReceiver(t *testing.T, respond func(attempt int, w http.ResponseWriter)) *receiver {
	t.Helper()
	r := &receiver{respond: respond}
	r.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		if request.Header.Get("Content-Encoding") == "gzip" {
			reader, err := gzip.NewReader(bytes.NewReader(body))
			if err == nil {
				body, _ = io.ReadAll(reader)
			}
		}
		r.mu.Lock()
		r.requests = append(r.requests, request)
		r.bodies = append(r.bodies, body)
		attempt := len(r.requests)
		r.mu.Unlock()
		if r.respond != nil {
			r.respond(attempt, w)
		}
	}))
	t.Cleanup(r.server.Close)
	return r
}

// codes returns the event codes received, request by request.
func (r *receiver) codes() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([][]string, 0, len(r.bodies))
	for _, body := range r.bodies {
		var codes []string
		scanner := bufio.NewScanner(bytes.NewReader(body))
		scanner.Buffer(make([]byte, 0, 1<<20), 1<<20)
		for scanner.Scan() {
			var line map[string]any
			if json.Unmarshal(scanner.Bytes(), &line) == nil {
				codes = append(codes, fmt.Sprint(line["code"]))
			}
		}
		result = append(result, codes)
	}
	return result
}

func (r *receiver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.requests)
}

func testConfig(url string) Config {
	return Config{
		Name: "test", URL: url, Format: FormatJSONLines, Timeout: time.Second,
		MaxItems: 100, MaxBytes: 1 << 20, Interval: time.Hour,
		MaxAttempts: 3, MinBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond, QueueSize: 100,
	}
}

func startOutput(t *testing.T, cfg Config) *Output {
	t.Helper()
	output, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = output.Close(context.Background()) })
	return output
}

func flush(t *testing.T, output *Output) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := output.Flush(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDeliveryHeadersAndGzip(t *testing.T) {
	r := newReceiver(t, nil)
	cfg := testConfig(r.server.URL)
	cfg.Gzip = true
	cfg.Headers = map[string]string{"Authorization": "Bearer token"}
	output := startOutput(t, cfg)
	for _, code := range []string{"A", "B", "C"} {
		output.Enqueue(testEntry(code))
	}
	flush(t, output)
	if got := r.codes(); len(got) != 1 || strings.Join(got[0], ",") != "A,B,C" {
		t.Fatalf("received %v", got)
	}
	request := r.requests[0]
	if request.Header.Get("Authorization") != "Bearer token" || request.Header.Get("Content-Type") != "application/stream+json" ||
		request.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("headers %v", request.Header)
	}
	if stats := output.Stats(); stats != (Stats{Name: "test", Sent: 3}) {
		t.Fatalf("stats %+v", stats)
	}
}

func TestBatchesByItemsBytesAndInterval(t *testing.T) {
	r := newReceiver(t, nil)
	cfg := testConfig(r.server.URL)
	cfg.MaxItems = 2
	output := startOutput(t, cfg)
	for _, code := range []string{"A", "B", "C"} {
		output.Enqueue(testEntry(code))
	}
	flush(t, output)
	if got := fmt.Sprint(r.codes()); got != "[[A B] [C]]" {
		t.Fatalf("item batches %s", got)
	}

	r = newReceiver(t, nil)
	cfg = testConfig(r.server.URL)
	size := len(mustEncoder(t).piece(testEntry("A")).line)
	cfg.MaxBytes = size*2 + 1
	output = startOutput(t, cfg)
	for _, code := range []string{"A", "B", "C", "D", "E"} {
		output.Enqueue(testEntry(code))
	}
	flush(t, output)
	if got := fmt.Sprint(r.codes()); got != "[[A B] [C D] [E]]" {
		t.Fatalf("byte batches %s", got)
	}

	r = newReceiver(t, nil)
	cfg = testConfig(r.server.URL)
	cfg.Interval = 20 * time.Millisecond
	output = startOutput(t, cfg)
	output.Enqueue(testEntry("A"))
	deadline := time.Now().Add(2 * time.Second)
	for r.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if r.count() != 1 {
		t.Fatal("interval did not send the partial batch")
	}
}

func TestRetriesServerErrorsButNotClientErrors(t *testing.T) {
	r := newReceiver(t, func(attempt int, w http.ResponseWriter) {
		if attempt == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	var reports []string
	cfg := testConfig(r.server.URL)
	cfg.Report = func(message string) { reports = append(reports, message) }
	output := startOutput(t, cfg)
	output.Enqueue(testEntry("A"))
	flush(t, output)
	if r.count() != 2 || output.Stats().Sent != 1 || len(reports) != 1 || !strings.Contains(reports[0], "HTTP 503") {
		t.Fatalf("503 then 200: requests=%d stats=%+v reports=%v", r.count(), output.Stats(), reports)
	}

	r = newReceiver(t, func(_ int, w http.ResponseWriter) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "json encoding isn't supported")
	})
	reports = nil
	cfg = testConfig(r.server.URL)
	cfg.Report = func(message string) { reports = append(reports, message) }
	output = startOutput(t, cfg)
	output.Enqueue(testEntry("A"))
	output.Enqueue(testEntry("B"))
	flush(t, output)
	output.Enqueue(testEntry("C"))
	flush(t, output)
	if r.count() != 2 || output.Stats().Failed != 3 || len(reports) != 1 || !strings.Contains(reports[0], "HTTP 400: json encoding isn't supported") {
		t.Fatalf("400: requests=%d stats=%+v reports=%v", r.count(), output.Stats(), reports)
	}
	if strings.Contains(strings.Join(reports, ""), "Bearer") {
		t.Fatal("report leaked a header")
	}
}

func TestFullQueueDropsOldest(t *testing.T) {
	release := make(chan struct{})
	r := newReceiver(t, func(attempt int, _ http.ResponseWriter) {
		if attempt == 1 {
			<-release
		}
	})
	cfg := testConfig(r.server.URL)
	cfg.MaxItems, cfg.QueueSize = 1, 2
	output := startOutput(t, cfg)
	output.Enqueue(testEntry("FIRST"))
	waitFor(t, func() bool { return r.count() == 1 })
	for _, code := range []string{"A", "B", "C", "D"} {
		output.Enqueue(testEntry(code))
	}
	if stats := output.Stats(); stats.Dropped != 2 || stats.Queued != 3 {
		t.Fatalf("stats while blocked %+v", stats)
	}
	close(release)
	flush(t, output)
	if got := fmt.Sprint(r.codes()); got != "[[FIRST] [C] [D]]" {
		t.Fatalf("received %s; want the newest events", got)
	}
}

func TestSlowOutputDoesNotDelayAnother(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	slow := newReceiver(t, func(int, http.ResponseWriter) { <-release })
	fast := newReceiver(t, nil)
	slowOutput := startOutput(t, testConfig(slow.server.URL))
	fastOutput := startOutput(t, testConfig(fast.server.URL))
	for _, output := range []*Output{slowOutput, fastOutput} {
		output.Enqueue(testEntry("A"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	go func() { _ = slowOutput.Flush(ctx) }()
	flush(t, fastOutput)
	if fastOutput.Stats().Sent != 1 {
		t.Fatalf("fast output stats %+v", fastOutput.Stats())
	}
	if err := slowOutput.Flush(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("slow Flush = %v", err)
	}
}

func TestCloseDeadlineCountsLeftoversAsDropped(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	r := newReceiver(t, func(int, http.ResponseWriter) { <-release })
	cfg := testConfig(r.server.URL)
	cfg.MaxItems = 1
	output, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"A", "B", "C"} {
		output.Enqueue(testEntry(code))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := output.Close(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Close = %v", err)
	}
	if stats := output.Stats(); stats.Dropped != 3 || stats.Sent != 0 || stats.Queued != 0 {
		t.Fatalf("stats after Close %+v", stats)
	}
	output.Enqueue(testEntry("LATE"))
	if output.Stats().Queued != 0 {
		t.Fatal("closed output accepted an event")
	}
}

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

func mustEncoder(t *testing.T) *encoder {
	t.Helper()
	enc, err := newEncoder(FormatJSONLines, nil)
	if err != nil {
		t.Fatal(err)
	}
	return enc
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met")
		}
		time.Sleep(time.Millisecond)
	}
}
