package remote

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// errCanceled marks a delivery abandoned because Close reached its deadline.
var errCanceled = errors.New("canceled by close")

// maxResponseBytes bounds the response body read for partial success and error messages.
const maxResponseBytes = 64 << 10

// deliver posts body, retrying network errors, 429 and 5xx with backoff. It returns the
// number of records the receiver rejected in an OTLP partial success.
func (o *Output) deliver(body []byte) (uint64, error) {
	encoding := ""
	if o.cfg.Gzip {
		compressed, err := compress(body)
		if err != nil {
			return 0, err
		}
		body, encoding = compressed, "gzip"
	}
	var lastErr error
	for attempt := 1; attempt <= o.cfg.MaxAttempts; attempt++ {
		rejected, retryAfter, err := o.attempt(body, encoding)
		if err == nil {
			return rejected, nil
		}
		if o.ctx.Err() != nil {
			return 0, errCanceled
		}
		lastErr = err
		var final finalError
		if errors.As(err, &final) || attempt == o.cfg.MaxAttempts {
			break
		}
		o.report(err)
		if !o.wait(backoff(attempt, o.cfg.MinBackoff, o.cfg.MaxBackoff, retryAfter)) {
			return 0, errCanceled
		}
	}
	return 0, lastErr
}

// finalError is an answer that a retry would not change.
type finalError struct{ error }

// attempt makes one request. It returns the rejected count, the Retry-After delay and the
// error, wrapped in finalError when the request must not be retried.
func (o *Output) attempt(body []byte, encoding string) (uint64, time.Duration, error) {
	ctx, cancel := context.WithTimeout(o.ctx, o.cfg.Timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, o.cfg.URL, bytes.NewReader(body))
	if err != nil {
		return 0, 0, finalError{err}
	}
	request.Header.Set("Content-Type", o.encoder.contentType())
	request.Header.Set("User-Agent", "vloggo-go/3")
	if encoding != "" {
		request.Header.Set("Content-Encoding", encoding)
	}
	for name, value := range o.cfg.Headers {
		request.Header.Set(name, value)
	}
	response, err := o.client.Do(request)
	if err != nil {
		// The URL is already known to the operator; the error text never holds headers.
		return 0, 0, fmt.Errorf("request failed: %w", unwrapURLError(err))
	}
	defer func() { _ = response.Body.Close() }()
	answer, _ := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	_, _ = io.Copy(io.Discard, response.Body)
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return o.rejected(answer), 0, nil
	}
	err = fmt.Errorf("HTTP %d: %s", response.StatusCode, summary(answer))
	if response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500 {
		return 0, retryAfter(response.Header.Get("Retry-After")), err
	}
	return 0, 0, finalError{err}
}

// wait sleeps for delay and reports false when the output was canceled first.
func (o *Output) wait(delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-o.ctx.Done():
		return false
	}
}

// backoff returns the wait after failed attempt n (1-based): MinBackoff doubled per attempt,
// capped at MaxBackoff, with jitter in its upper half. A longer Retry-After wins, still capped.
func backoff(attempt int, minimum, maximum, retryAfter time.Duration) time.Duration {
	delay := minimum
	for step := 1; step < attempt && delay < maximum; step++ {
		delay *= 2
	}
	delay = min(delay, maximum)
	if delay > 1 {
		delay = delay/2 + rand.N(delay/2+1)
	}
	return min(max(delay, retryAfter), maximum)
}

// retryAfter parses a Retry-After header in seconds or as an HTTP date.
func retryAfter(header string) time.Duration {
	if header == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if date, err := http.ParseTime(header); err == nil {
		return max(time.Until(date), 0)
	}
	return 0
}

// rejected reads rejected_log_records from an OTLP export response.
func (o *Output) rejected(answer []byte) uint64 {
	switch o.cfg.Format {
	case FormatOTLPProtobuf:
		return protobufRejected(answer)
	case FormatOTLPJSON:
		var response struct {
			PartialSuccess struct {
				RejectedLogRecords json.Number `json:"rejectedLogRecords"`
			} `json:"partialSuccess"`
		}
		if json.Unmarshal(answer, &response) != nil {
			return 0
		}
		count, _ := strconv.ParseUint(response.PartialSuccess.RejectedLogRecords.String(), 10, 64)
		return count
	default:
		return 0
	}
}

// protobufRejected decodes ExportLogsServiceResponse.partial_success (1) .rejected_log_records (1).
func protobufRejected(answer []byte) uint64 {
	partial := protobufField(answer, 1, protowire.BytesType)
	if partial == nil {
		return 0
	}
	value := protobufField(partial, 1, protowire.VarintType)
	if value == nil {
		return 0
	}
	count, length := protowire.ConsumeVarint(value)
	if length < 0 || int64(count) < 0 {
		return 0
	}
	return count
}

// protobufField returns the raw value of the last field number of kind in message, or nil.
func protobufField(message []byte, number protowire.Number, kind protowire.Type) []byte {
	var found []byte
	for len(message) > 0 {
		fieldNumber, fieldKind, length := protowire.ConsumeTag(message)
		if length < 0 {
			return nil
		}
		message = message[length:]
		size := protowire.ConsumeFieldValue(fieldNumber, fieldKind, message)
		if size < 0 {
			return nil
		}
		if fieldNumber == number && fieldKind == kind {
			found = message[:size]
			if kind == protowire.BytesType {
				found, _ = protowire.ConsumeBytes(message[:size])
			}
		}
		message = message[size:]
	}
	return found
}

func compress(body []byte) ([]byte, error) {
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write(body); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// summary returns the start of a response body as one line.
func summary(answer []byte) string {
	text := strings.Join(strings.Fields(string(answer)), " ")
	if len(text) > 200 {
		text = text[:200] + "..."
	}
	if text == "" {
		return "empty response"
	}
	return text
}

// unwrapURLError drops the method and URL that *url.Error adds, keeping the cause.
func unwrapURLError(err error) error {
	if cause := errors.Unwrap(err); cause != nil {
		return cause
	}
	return err
}
