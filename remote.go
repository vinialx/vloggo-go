package vloggo

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strings"
	"time"
)

// RemoteFormat is the wire format of a remote output.
type RemoteFormat string

const (
	// RemoteOTLPProtobuf posts OTLP/HTTP protobuf (application/x-protobuf), for example to
	// VictoriaLogs /insert/opentelemetry/v1/logs or an OpenTelemetry Collector /v1/logs. It is
	// the default.
	RemoteOTLPProtobuf RemoteFormat = "otlp-protobuf"
	// RemoteOTLPJSON posts OTLP/HTTP JSON (application/json). VictoriaLogs refuses it; use it
	// with receivers that accept it, such as the OpenTelemetry Collector.
	RemoteOTLPJSON RemoteFormat = "otlp-json"
	// RemoteJSONLines posts the JSONL file lines (application/stream+json), for example to
	// VictoriaLogs /insert/jsonline.
	RemoteJSONLines RemoteFormat = "jsonl"
)

// Remote output defaults, applied to zero fields of [RemoteOutput].
const (
	DefaultRemoteTimeout       = 10 * time.Second
	DefaultRemoteBatchItems    = 512
	DefaultRemoteBatchBytes    = 1 << 20
	DefaultRemoteBatchInterval = time.Second
	DefaultRemoteMaxAttempts   = 5
	DefaultRemoteMinBackoff    = 500 * time.Millisecond
	DefaultRemoteMaxBackoff    = 30 * time.Second
	DefaultRemoteQueueSize     = 4096
)

// RemoteOutput sends events over HTTP to a log receiver. Events are queued and sent in
// batches by a worker of this output, so logging never waits for the network. Zero numeric
// fields select the defaults above.
type RemoteOutput struct {
	// Name identifies the output in [Logger.Stats] and diagnostics. The default is the URL
	// host and path.
	Name string
	// URL is the full endpoint, including any query parameters the receiver needs. It must
	// be https unless AllowInsecure is set, and must not contain credentials: use Headers.
	URL string
	// Format is the wire format. The default is RemoteOTLPProtobuf.
	Format RemoteFormat
	// Headers are added to every request, for example an authorization token. Their values
	// are never logged and [Logger.Config] masks them.
	Headers map[string]string
	// Timeout bounds one HTTP request.
	Timeout time.Duration
	// Batch limits one request.
	Batch RemoteBatch
	// Retry controls the attempts of one batch.
	Retry RemoteRetry
	// QueueSize is the number of events waiting to be sent. When it is full, the oldest
	// event is dropped and counted.
	QueueSize int
	// Gzip compresses request bodies.
	Gzip bool
	// Resource adds OTLP resource attributes, such as "service.instance.id" and
	// "deployment.environment". "service.name" defaults to the client. JSON lines ignore it.
	Resource map[string]string
	// AllowInsecure accepts an http:// URL.
	AllowInsecure bool
}

// RemoteBatch limits one request. A batch is sent when it reaches MaxItems or MaxBytes, or
// Interval after its first event.
type RemoteBatch struct {
	MaxItems int
	// MaxBytes is the encoded size before compression. One larger event is sent alone.
	MaxBytes int
	Interval time.Duration
}

// RemoteRetry controls retries of a batch after a network error, 429 or 5xx. The wait grows
// exponentially from MinBackoff to MaxBackoff with jitter; a Retry-After header is honored up
// to MaxBackoff. Other answers are final.
type RemoteRetry struct {
	// MaxAttempts counts the first attempt; 1 disables retries.
	MaxAttempts int
	MinBackoff  time.Duration
	MaxBackoff  time.Duration
}

// RemoteOutputInput is the JSON form of [RemoteOutput]. Durations are strings such as "5s"
// or numbers of milliseconds; zero and omitted fields select the defaults.
type RemoteOutputInput struct {
	Name          string            `json:"name,omitempty"`
	URL           string            `json:"url"`
	Format        RemoteFormat      `json:"format,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	Timeout       Duration          `json:"timeout,omitempty"`
	Batch         RemoteBatchInput  `json:"batch,omitzero"`
	Retry         RemoteRetryInput  `json:"retry,omitzero"`
	QueueSize     int               `json:"queueSize,omitempty"`
	Gzip          bool              `json:"gzip,omitempty"`
	Resource      map[string]string `json:"resource,omitempty"`
	AllowInsecure bool              `json:"allowInsecure,omitempty"`
}

// RemoteBatchInput is the JSON form of [RemoteBatch].
type RemoteBatchInput struct {
	MaxItems int      `json:"maxItems,omitempty"`
	MaxBytes int      `json:"maxBytes,omitempty"`
	Interval Duration `json:"interval,omitempty"`
}

// RemoteRetryInput is the JSON form of [RemoteRetry].
type RemoteRetryInput struct {
	MaxAttempts int      `json:"maxAttempts,omitempty"`
	MinBackoff  Duration `json:"minBackoff,omitempty"`
	MaxBackoff  Duration `json:"maxBackoff,omitempty"`
}

// WithRemoteOutputs replaces the remote outputs. No argument removes them all.
func WithRemoteOutputs(outputs ...RemoteOutput) Option {
	return func(s *settings) { s.cfg.RemoteOutputs = cloneRemoteOutputs(outputs) }
}

func (input RemoteOutputInput) output() RemoteOutput {
	return RemoteOutput{
		Name: input.Name, URL: input.URL, Format: input.Format, Headers: maps.Clone(input.Headers),
		Timeout: time.Duration(input.Timeout),
		Batch: RemoteBatch{
			MaxItems: input.Batch.MaxItems, MaxBytes: input.Batch.MaxBytes,
			Interval: time.Duration(input.Batch.Interval),
		},
		Retry: RemoteRetry{
			MaxAttempts: input.Retry.MaxAttempts,
			MinBackoff:  time.Duration(input.Retry.MinBackoff), MaxBackoff: time.Duration(input.Retry.MaxBackoff),
		},
		QueueSize: input.QueueSize, Gzip: input.Gzip, Resource: maps.Clone(input.Resource),
		AllowInsecure: input.AllowInsecure,
	}
}

func cloneRemoteOutputs(outputs []RemoteOutput) []RemoteOutput {
	if outputs == nil {
		return nil
	}
	result := make([]RemoteOutput, len(outputs))
	for index, output := range outputs {
		output.Headers = maps.Clone(output.Headers)
		output.Resource = maps.Clone(output.Resource)
		result[index] = output
	}
	return result
}

// maskRemoteHeaders returns outputs with every header value replaced by "[REDACTED]".
func maskRemoteHeaders(outputs []RemoteOutput) []RemoteOutput {
	for index := range outputs {
		for name := range outputs[index].Headers {
			outputs[index].Headers[name] = "[REDACTED]"
		}
	}
	return outputs
}

// withDefaults fills the zero fields of output.
func (output RemoteOutput) withDefaults() RemoteOutput {
	if output.Format == "" {
		output.Format = RemoteOTLPProtobuf
	}
	if output.Name == "" {
		if parsed, err := url.Parse(output.URL); err == nil {
			output.Name = parsed.Host + parsed.Path
		}
	}
	defaultTo(&output.Timeout, DefaultRemoteTimeout)
	defaultTo(&output.Batch.MaxItems, DefaultRemoteBatchItems)
	defaultTo(&output.Batch.MaxBytes, DefaultRemoteBatchBytes)
	defaultTo(&output.Batch.Interval, DefaultRemoteBatchInterval)
	defaultTo(&output.Retry.MaxAttempts, DefaultRemoteMaxAttempts)
	defaultTo(&output.Retry.MinBackoff, DefaultRemoteMinBackoff)
	defaultTo(&output.Retry.MaxBackoff, DefaultRemoteMaxBackoff)
	defaultTo(&output.QueueSize, DefaultRemoteQueueSize)
	return output
}

func defaultTo[T int | time.Duration](value *T, fallback T) {
	if *value == 0 {
		*value = fallback
	}
}

// validate checks output after withDefaults.
func (output RemoteOutput) validate() error {
	parsed, err := url.Parse(output.URL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return errors.New("URL must be an absolute http or https URL")
	}
	if parsed.Scheme == "http" && !output.AllowInsecure {
		return errors.New("URL must use https unless AllowInsecure is set")
	}
	if parsed.User != nil {
		return errors.New("URL must not contain credentials; use Headers")
	}
	switch output.Format {
	case RemoteOTLPProtobuf, RemoteOTLPJSON, RemoteJSONLines:
	default:
		return fmt.Errorf("format must be %q, %q or %q", RemoteOTLPProtobuf, RemoteOTLPJSON, RemoteJSONLines)
	}
	for name, value := range output.Headers {
		if !validHeaderName(name) || strings.ContainsAny(value, "\r\n\x00") {
			return fmt.Errorf("invalid header %q", name)
		}
	}
	if output.Timeout < 0 || output.Batch.Interval < 0 || output.Retry.MinBackoff < 0 || output.Retry.MaxBackoff < 0 {
		return errors.New("timeout, batch interval and backoffs must be nonnegative")
	}
	if output.Batch.MaxItems < 0 || output.Batch.MaxBytes < 0 || output.Retry.MaxAttempts < 0 || output.QueueSize < 0 {
		return errors.New("batch limits, attempts and queue size must be nonnegative")
	}
	if output.Retry.MinBackoff > output.Retry.MaxBackoff {
		return errors.New("retry min backoff must not exceed max backoff")
	}
	if hasControl(output.Name) {
		return errors.New("name must not contain control characters")
	}
	return nil
}

// validHeaderName reports whether name is an RFC 9110 token.
func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, character := range name {
		if character > 0x7e || character <= 0x20 || strings.ContainsRune(`"(),/:;<=>?@[\]{}`, character) {
			return false
		}
	}
	return true
}
