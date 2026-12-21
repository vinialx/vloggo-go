# Decisions

One file per decision: context, decision, consequences. A new decision that replaces an old one says so in its status line, and the old one points to it.

| ADR | Decision |
|---|---|
| [0001](0001-single-public-package.md) | One public package, implementation in `internal/` |
| [0002](0002-no-global-registry.md) | No global logger registry |
| [0003](0003-official-otlp-protobuf-without-grpc.md) | OTLP with the official protobuf types, without gRPC |
| [0004](0004-remote-backpressure-drops-oldest.md) | Remote outputs never block the caller; a full queue drops the oldest event |
| [0005](0005-console-fallback-and-no-self-reporting.md) | Problems of an output are reported on the console only |
