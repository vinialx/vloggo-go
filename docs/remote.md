# Remote outputs

A remote output sends events over HTTP to a log receiver such as VictoriaLogs or an OpenTelemetry Collector. A logger can have several. Each has its own queue and worker, so logging never waits for the network and one slow receiver never delays another ([ADR 0004](decisions/0004-remote-backpressure-drops-oldest.md)).

```go
logger, err := vloggo.New("gateway",
	vloggo.WithRemoteOutputs(vloggo.RemoteOutput{
		URL:     "https://logs.example.com/insert/opentelemetry/v1/logs",
		Headers: map[string]string{"Authorization": "Bearer " + os.Getenv("LOG_TOKEN")},
		Gzip:    true,
		Resource: map[string]string{
			"service.instance.id":    os.Getenv("GATEWAY_ID"),
			"deployment.environment": "production",
		},
	}),
)
// ...
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
_ = logger.Close(ctx) // sends what is queued
```

Events are redacted before they are queued, so a remote output receives exactly what the files receive.

## Formats

| `Format` | Content-Type | Typical endpoint |
|---|---|---|
| `otlp-protobuf` (default) | `application/x-protobuf` | VictoriaLogs `/insert/opentelemetry/v1/logs`, Collector `/v1/logs` |
| `otlp-json` | `application/json` | Collector `/v1/logs`. **VictoriaLogs refuses it** (`400 json encoding isn't supported for opentelemetry format`) |
| `jsonl` | `application/stream+json` | VictoriaLogs `/insert/jsonline?_msg_field=message&_time_field=timestamp&_stream_fields=client` |

`jsonl` sends the same lines as the JSONL files. Put the receiver's query parameters in `URL`.

### OTLP mapping

| OTLP | Source |
|---|---|
| Resource attributes | `service.name` = client (unless set in `Resource`), plus `Resource` |
| Scope name | `github.com/vinialx/vloggo-go` |
| `timeUnixNano`, `observedTimeUnixNano` | Event timestamp |
| `severityNumber` | `DEBUG` 5, `INFO` 9, `WARN` 13, `ERROR` 17, `FATAL` 21 |
| `severityText` | Level |
| `body` | Message |
| Attributes `code`, `eventId`, `caller` | Same fields |
| Attributes `context`, `data`, `error` | Maps with the same paths as the JSON line |

Receivers that flatten nested attributes (VictoriaLogs does) give the same field names as the JSON line, such as `context.requestId`. Keep per-event values out of `Resource`: resource attributes usually become stream labels.

With VictoriaLogs `-opentelemetry.consistentPrefix` (v1.55 or later), OTLP fields are stored with a prefix: log attributes as `log.attribute.*` (`log.attribute.context.requestId`, `log.attribute.code`) and resource attributes as `resource.attribute.*` (`resource.attribute.service.name`). JSON lines are not prefixed, so with that flag the two formats give different field names; pick one format per store.

OTLP JSON follows the OTLP/JSON rules: camelCase field names, enums as numbers, 64-bit integers as strings. The protobuf types are the official `go.opentelemetry.io/proto/otlp` ones, without gRPC ([ADR 0003](decisions/0003-official-otlp-protobuf-without-grpc.md)).

## Fields

| Field | Default | Meaning |
|---|---|---|
| `Name` | URL host and path | Name in `Stats` and diagnostics |
| `URL` | required | Endpoint. https unless `AllowInsecure`; no `user:password@` |
| `Format` | `otlp-protobuf` | Wire format |
| `Headers` | none | Request headers, such as a token. Never logged; masked in `Config()` |
| `Timeout` | 10s | One HTTP request |
| `Batch.MaxItems` | 512 | Events per request |
| `Batch.MaxBytes` | 1 MiB | Encoded size per request, before compression. One larger event is sent alone |
| `Batch.Interval` | 1s | Longest wait after the first event of a batch |
| `Retry.MaxAttempts` | 5 | Attempts per batch, the first included. 1 disables retries |
| `Retry.MinBackoff`, `Retry.MaxBackoff` | 500ms, 30s | Wait between attempts |
| `QueueSize` | 4096 | Events waiting. Full: the oldest is dropped |
| `Gzip` | `false` | `Content-Encoding: gzip` |
| `Resource` | none | OTLP resource attributes. Ignored by `jsonl` |
| `AllowInsecure` | `false` | Accept `http://`, for a receiver on the same host or network |

Zero numeric fields select the default. In JSON, `remoteOutputs` replaces the list:

```json
{
  "remoteOutputs": [{
    "url": "http://127.0.0.1:9428/insert/jsonline?_msg_field=message&_time_field=timestamp&_stream_fields=client",
    "format": "jsonl",
    "allowInsecure": true,
    "batch": { "maxItems": 200, "interval": "500ms" },
    "retry": { "maxAttempts": 3, "maxBackoff": "10s" }
  }]
}
```

## Delivery

- A batch is sent when it has `MaxItems` events, would exceed `MaxBytes`, or `Interval` after its first event.
- Network errors, `429` and `5xx` are retried. The wait doubles from `MinBackoff` up to `MaxBackoff`, with random jitter in its upper half. A `Retry-After` header (seconds or date) is honored, capped at `MaxBackoff`.
- Other answers (`400`, `401`, `413`, ...) are final: the batch is counted as failed.
- Redirects are not followed, so headers never reach another host.
- An OTLP partial success (`rejectedLogRecords`) counts the rejected records as dropped.
- While a batch is being retried, new events wait in the queue. When the queue is full, the oldest event is dropped.

## Flush, Close and Update

- `Flush(ctx)` sends everything queued, ignoring `Interval`. If ctx ends first it returns `ctx.Err()` and sending continues.
- `Close(ctx)` stops accepting events and sends what is queued until ctx ends. What is left then is counted as dropped and `Close` returns `ctx.Err()`.
- `Update` keeps the outputs, their queues and counters, unless the remote outputs or the client change. Then new outputs start and the old ones get `Timeout + Retry.MaxBackoff` (at least 10s) in the background to send what they hold.

Outputs run on their own goroutines until `Close`. Always close a logger that has remote outputs.

## Stats and diagnostics

`logger.Stats()` returns one `RemoteStats` per output, in configuration order:

| Counter | Meaning |
|---|---|
| `Sent` | Accepted by the receiver |
| `Dropped` | Discarded: full queue, OTLP partial success, or left at `Close` |
| `Failed` | Refused with a final answer, or out of attempts |
| `Queued` | Waiting, including the batch being built or sent |

The first failure of a failure streak is written once to the console as a `REMOTE_SEND` diagnostic with the HTTP status and the start of the answer; a successful request ends the streak. Diagnostics never go to a remote output, and never include headers ([ADR 0005](decisions/0005-console-fallback-and-no-self-reporting.md)). Keep the console output on: the platform's log capture is the fallback for what a remote output loses.
