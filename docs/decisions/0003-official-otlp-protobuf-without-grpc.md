# 0003. OTLP with the official protobuf types, without gRPC

Status: accepted (2026-12-20).

## Context

Remote outputs send OTLP logs over HTTP. The message types can come from the official `go.opentelemetry.io/proto/otlp` module, from the OpenTelemetry SDK exporters, or be encoded by hand.

- The SDK log exporter brings the SDK, its own batching and a large dependency tree, and maps from its own record type, not from our event.
- Hand encoding has no dependency but has to track the schema and is easy to get subtly wrong.
- `go.opentelemetry.io/proto/otlp` has the generated types. Its `collector/logs/v1` package, which holds `ExportLogsServiceRequest`, imports gRPC.

## Decision

- Use `go.opentelemetry.io/proto/otlp/logs/v1`, `common/v1` and `resource/v1` with `google.golang.org/protobuf`.
- Do not import `collector/logs/v1`. The request has one repeated field (`resource_logs = 1`), so the body is the marshaled `ResourceLogs` wrapped with `protowire.AppendTag(1, BytesType)` and `protowire.AppendBytes`.
- OTLP JSON is `{"resourceLogs":[...]}` with each element encoded by `protojson`, which follows the OTLP JSON mapping.
- A test decodes the bytes back, and `go list -deps` must not list `google.golang.org/grpc`.

## Consequences

- Two dependencies, both official and without gRPC.
- The schema is the upstream one; upgrading is a version bump.
- No dependency was added for JSON lines, which reuse the JSONL file encoding.
