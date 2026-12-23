# VLoggo Go documentation

The API reference is the GoDoc of the package: `go doc -all github.com/vinialx/vloggo-go/v3`, or [pkg.go.dev](https://pkg.go.dev/github.com/vinialx/vloggo-go/v3). These pages explain behavior that spans several identifiers.

| Page | Subject |
|---|---|
| [configuration.md](configuration.md) | Options, `ConfigInput` (JSON), defaults, validation, environment variables, `Update` |
| [outputs.md](outputs.md) | Event fields, console, text and JSONL formats, levels, caller, IDs |
| [remote.md](remote.md) | Remote outputs: OTLP protobuf, OTLP JSON, JSON lines, batching, retry, backpressure, stats |
| [redaction.md](redaction.md) | Redaction paths, errors, cycles, what redaction cannot see |
| [rotation.md](rotation.md) | Daily files, size segments, retention, symlink safety |
| [smtp.md](smtp.md) | FATAL notifications by email |
| [decisions/](decisions/) | Why the library is built this way (one ADR per decision) |

## Standards

Agents start from [AGENTS.md](../AGENTS.md), which summarizes the rules below.

- Code, comments and documentation are in English. Commits follow Conventional Commits.
- Every package has a package comment; every exported identifier has a GoDoc comment that starts with its name; comments are sentences ending with a period. `golangci-lint run ./...` enforces this (revive `exported` and `package-comments`, `godot`).
- A function comment says what it does, what it returns (including nil and zero cases), the errors callers can branch on, and the reason for any non-obvious choice. Unexported code is commented only where the reason is not obvious.
- The public API lives in the root package. The implementation lives in `internal/`, one package per subject, and `depguard` keeps the outputs independent of each other ([.golangci.yml](../.golangci.yml)).
- One subject per file, about 300 lines at most. A page in `docs/` covers one subject and links to the others.
- Format with `gofumpt`. Tests run with `go test -race ./...`; before a release, also the VictoriaLogs integration test (`go test -tags integration`, see the [README](../README.md#development)). No benchmarks are kept.

## Package layout

| Package | Role |
|---|---|
| `vloggo` (root) | Public API: `Logger`, `Config`, options, `ConfigInput` |
| `internal/record` | The event shared by every output |
| `internal/format` | Text and JSON lines, dates, file names, event IDs, caller |
| `internal/redact` | Copies values into JSON-safe data and applies redaction |
| `internal/file` | Daily text and JSONL files, rotation, retention |
| `internal/email` | FATAL notifications by SMTP |
| `internal/remote` | Remote outputs: encoders and the per-output sender |
