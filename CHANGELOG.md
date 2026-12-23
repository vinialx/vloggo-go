# Changelog

All notable changes are listed here. Versions follow [Semantic Versioning](https://semver.org/); commits follow [Conventional Commits](https://www.conventionalcommits.org/).

## [3.1.0] - 2026-12-23

The version number matches the TypeScript package `vloggo` 3.1.0, which has the same event format, options and remote outputs. No API changes.

### Added

- `AGENTS.md` with the rules for AI agents and the code standards of the project, and `.kiro/settings/mcp.json` with the MCP servers used in development.

### Changed

- The standards in `docs/README.md` now name `AGENTS.md` as their entry point for agents. The code already followed them: `golangci-lint`, `gofumpt`, `go vet` and `go test -race` pass without changes.

## [3.0.0] - 2026-12-20

### Breaking changes

See [MIGRATION.md](MIGRATION.md).

- Module path `github.com/vinialx/vloggo-go/v3`. The public API is the root package; the `config` and `types` packages are removed.
- `New` and `NewFromInput` replace the `NewInstance*` constructors and always return a new logger. The global registry (`RemoveInstance`, `ClearInstances`, `Clone`, `GetAllInstances`) is removed.
- Renamed: `VLoggo` to `Logger`, `GetConfig` to `Config`, `VLoggo*` types to `Config`, `Outputs`, `Format`, `Rotation`, `SMTP` and their `*Input` forms, `LogLevel` to `Level` with `LevelDebug` to `LevelFatal`, `LogData` to `Data`, `Paths.Txt`/`Json` to `Paths.Text`/`JSON`.
- Removed the legacy `Json`, `Debug`, `Console` and `Filecount` fields and the `WithJSON`, `WithDebug`, `WithConsole` and `WithFilecount` options. Retention uses `Rotation` only.
- Throttle, retry delay and timeouts are `time.Duration`.

### Added

- Remote outputs (`RemoteOutput`, `WithRemoteOutputs`, `ConfigInput.remoteOutputs`): OTLP/HTTP protobuf, OTLP/HTTP JSON and JSON lines, several per logger, each with its own bounded queue (drops the oldest when full) and worker, batching by items, bytes and interval, gzip, retries of network errors, 429 and 5xx with capped exponential backoff, jitter and `Retry-After`, OTLP partial success handling, and drain on `Flush` and `Close`. https by default; header values are masked in `Config` and never logged.
- `Logger.Stats` with sent, dropped, failed and queued counts per remote output.
- Dependencies: `go.opentelemetry.io/proto/otlp` and `google.golang.org/protobuf`, without gRPC. Go 1.26 or newer is required.
- `ConfigInput` decodes durations from Go duration strings or milliseconds (`Duration`).
- GoDoc on every package and exported identifier, runnable examples, and pages under `docs/` with design decisions in `docs/decisions/`.
- `golangci-lint` (revive, godot, depguard) and `gofumpt` in the development shell, and a VictoriaLogs integration test (`-tags integration`, `docker-compose.yml`).

### Changed

- `WithFormat` and `WithDirectory` keep the current value of empty fields.
- A zero SMTP timeout selects the default.
- SMTP debug traces go to the console writer.

## [2.1.0] - 2026-12-19

### Added

- JSON console format (`WithConsoleFormat(types.ConsoleJSON)`), the same object as the JSONL files.
- `WithConsoleWriters` to choose the console writers per level group.

## [2.0.1] - 2026-11-15

### Fixed

- Redaction of multi-line error messages in stacks.

## [2.0.0] - 2026-11-15

### Added

- Port of VLoggo 2: independent console, text and JSONL outputs, levels, structured data, child context, redaction, size rotation and retention, SMTP notifications, `Update`, `Flush` and `Close`.

[3.1.0]: https://github.com/vinialx/vloggo-go/compare/v3.0.0...v3.1.0
[3.0.0]: https://github.com/vinialx/vloggo-go/compare/v2.1.0...v3.0.0
[2.1.0]: https://github.com/vinialx/vloggo-go/compare/v2.0.1...v2.1.0
[2.0.1]: https://github.com/vinialx/vloggo-go/compare/v2.0.0...v2.0.1
[2.0.0]: https://github.com/vinialx/vloggo-go/releases/tag/v2.0.0
