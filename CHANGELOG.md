# Changelog

All notable changes are listed here. Versions follow [Semantic Versioning](https://semver.org/); commits follow [Conventional Commits](https://www.conventionalcommits.org/).

## [Unreleased]

### Breaking changes

See [MIGRATION.md](MIGRATION.md).

- Module path `github.com/vinialx/vloggo-go/v3`. The public API is the root package; the `config` and `types` packages are removed.
- `New` and `NewFromInput` replace the `NewInstance*` constructors and always return a new logger. The global registry (`RemoveInstance`, `ClearInstances`, `Clone`, `GetAllInstances`) is removed.
- Renamed: `VLoggo` to `Logger`, `GetConfig` to `Config`, `VLoggo*` types to `Config`, `Outputs`, `Format`, `Rotation`, `SMTP` and their `*Input` forms, `LogLevel` to `Level` with `LevelDebug` to `LevelFatal`, `LogData` to `Data`, `Paths.Txt`/`Json` to `Paths.Text`/`JSON`.
- Removed the legacy `Json`, `Debug`, `Console` and `Filecount` fields and the `WithJSON`, `WithDebug`, `WithConsole` and `WithFilecount` options. Retention uses `Rotation` only.
- Throttle, retry delay and timeouts are `time.Duration`.

### Added

- `ConfigInput` decodes durations from Go duration strings or milliseconds (`Duration`).
- GoDoc on every package and exported identifier, runnable examples, and pages under `docs/` with design decisions in `docs/decisions/`.
- `golangci-lint` (revive, godot, depguard) and `gofumpt` in the development shell.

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

[Unreleased]: https://github.com/vinialx/vloggo-go/compare/v2.1.0...HEAD
[2.1.0]: https://github.com/vinialx/vloggo-go/compare/v2.0.1...v2.1.0
[2.0.1]: https://github.com/vinialx/vloggo-go/compare/v2.0.0...v2.0.1
[2.0.0]: https://github.com/vinialx/vloggo-go/releases/tag/v2.0.0
