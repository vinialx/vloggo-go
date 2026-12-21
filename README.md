# VLoggo Go

Structured logging for Go services. Each event goes to the console, daily text and JSONL files, remote receivers (OTLP or JSON lines) and, for `FATAL`, email. Values are copied and redacted once, before any output sees them.

- Levels, stable event codes, caller, UUID per event, UTC timestamps.
- Child loggers with request context.
- Redaction by field name or path, including error fields and stacks.
- Console in text or JSON, with configurable writers.
- Daily files with size segments, retention by age and total size, symlink-safe writes.
- FATAL emails with throttle, retry delay, timeout and TLS.
- Remote outputs in OTLP protobuf, OTLP JSON or JSON lines, with batching, gzip, retries with backoff, a bounded queue that never blocks the caller, and per-output stats.
- `Update`, `Flush` and `Close` with contexts. `Fatal` never exits the process.

## Install

```sh
go get github.com/vinialx/vloggo-go/v3
```

Requires Go 1.26 or newer. Dependencies: the official OTLP protobuf types (`go.opentelemetry.io/proto/otlp`) and `google.golang.org/protobuf`; no gRPC.

## Quick start

```go
package main

import (
	"context"
	"time"

	vloggo "github.com/vinialx/vloggo-go/v3"
)

func main() {
	logger, err := vloggo.New("api",
		vloggo.WithOutputs(vloggo.Outputs{Console: true, Text: true, JSON: true}),
		vloggo.WithRedact("password", "headers.authorization"),
	)
	if err != nil {
		panic(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = logger.Close(ctx)
	}()

	logger.Info("APP_READY", "Service started", vloggo.Data{"port": 3000})

	request := logger.Child(vloggo.Data{"requestId": "req-8f21"})
	request.Warn("SLOW_QUERY", "Query took too long", vloggo.Data{"ms": 1840})
}
```

Console and text files get one line per event:

```text
[api] [12/11/2026 14:32:08.125] [evt-550e8400] [INFO ] [APP_READY] : Service started > port=3000
```

JSONL files (and the JSON console format) get one object per line:

```json
{"eventId":"550e8400-e29b-41d4-a716-446655440000","client":"api","level":"WARN","timestamp":"2026-11-12T17:32:09.041Z","code":"SLOW_QUERY","caller":"main.go:29","message":"Query took too long","context":{"requestId":"req-8f21"},"data":{"ms":1840}}
```

## Logging

```go
logger.Debug(code, message, metadata...)
logger.Info(code, message, metadata...)
logger.Warn(code, message, metadata...)
logger.Error(code, message, metadata...)
logger.Fatal(code, message, metadata...)            // waits for the email, never exits
err := logger.FatalContext(ctx, code, message, ...) // returns the email error
```

Metadata is any mix of `vloggo.Data`, maps, structs and errors. The first error becomes the event `error`, with its causes:

```go
logger.Error("DB_FAILED", "Database query failed", vloggo.Data{"database": "primary"}, err)
```

## Configuration

```go
logger, err := vloggo.New("api",
	vloggo.WithLevel(vloggo.LevelWarn),
	vloggo.WithDirectory(vloggo.Paths{Text: "/var/log/api/text", JSON: "/var/log/api/json"}),
	vloggo.WithFormat(vloggo.Format{Timezone: "America/Sao_Paulo", Console: vloggo.ConsoleJSON}),
	vloggo.WithRotation(vloggo.Rotation{RetentionDays: 14, MaxTotalSize: 512 << 20}),
)
```

Or from JSON, where omitted fields keep their defaults and durations are strings such as `"5s"`:

```go
var input vloggo.ConfigInput
_ = json.Unmarshal([]byte(`{"client":"worker","level":"warn","throttle":"5m"}`), &input)
logger, err := vloggo.NewFromInput(input)
```

Invalid configuration returns an error. `Update(opts...)` changes a running logger and leaves it unchanged on error. See [docs/configuration.md](docs/configuration.md) for every field and default.

## Remote outputs

```go
logger, err := vloggo.New("gateway",
	vloggo.WithRemoteOutputs(vloggo.RemoteOutput{
		URL:      "https://logs.example.com/insert/opentelemetry/v1/logs", // OTLP protobuf by default
		Headers:  map[string]string{"Authorization": "Bearer " + os.Getenv("LOG_TOKEN")},
		Gzip:     true,
		Resource: map[string]string{"service.instance.id": "gw-1", "deployment.environment": "production"},
	}),
)
```

Each remote output has its own queue and worker. A full queue drops the oldest event; failures are retried with backoff and reported once on the console; `logger.Stats()` counts sent, dropped and failed events. `Close(ctx)` sends what is queued until ctx ends. VictoriaLogs accepts `otlp-protobuf` and `jsonl` but refuses `otlp-json`. See [docs/remote.md](docs/remote.md).

## Documentation

| Page | Subject |
|---|---|
| [docs/configuration.md](docs/configuration.md) | Options, JSON input, defaults, validation, environment |
| [docs/outputs.md](docs/outputs.md) | Event fields, console, text and JSONL formats |
| [docs/remote.md](docs/remote.md) | Remote outputs: formats, OTLP mapping, delivery, stats |
| [docs/redaction.md](docs/redaction.md) | Redaction paths, errors, limits |
| [docs/rotation.md](docs/rotation.md) | File names, size segments, retention |
| [docs/smtp.md](docs/smtp.md) | FATAL emails |
| [docs/decisions/](docs/decisions/) | Design decisions |
| [MIGRATION.md](MIGRATION.md) | Upgrading from v2 |
| [CHANGELOG.md](CHANGELOG.md) | Release notes |

The API reference is on [pkg.go.dev](https://pkg.go.dev/github.com/vinialx/vloggo-go/v3).

## Development

The Nix flake provides Go, gopls, golangci-lint and gofumpt (`direnv allow` or `nix develop`).

```sh
go test -race ./...
golangci-lint run ./...
gofumpt -l $(git ls-files '*.go')
```

The integration test sends each remote format to a real VictoriaLogs ([docker-compose.yml](docker-compose.yml), port 19428) and reads the events back. Run it before a release:

```sh
docker compose up -d
go test -tags integration -run Integration -count=1 .
docker compose down
```

Standards are in [docs/README.md](docs/README.md).

## License

ISC. See [LICENSE](LICENSE).
