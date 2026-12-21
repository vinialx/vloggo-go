# Migrating from v2 to v3

v3 has one public package, no global registry, no legacy aliases and `time.Duration` timings, and adds remote outputs ([docs/remote.md](docs/remote.md)). It requires Go 1.26. The event format (console, text, JSONL, email) is unchanged. Notes for upgrading from v1 are in the [v2.1.0 MIGRATION.md](https://github.com/vinialx/vloggo-go/blob/v2.1.0/MIGRATION.md).

## Module and imports

```sh
go get github.com/vinialx/vloggo-go/v3
```

```go
// v2
import (
	vloggo "github.com/vinialx/vloggo-go/v2"
	"github.com/vinialx/vloggo-go/v2/config"
	"github.com/vinialx/vloggo-go/v2/types"
)

// v3
import vloggo "github.com/vinialx/vloggo-go/v3"
```

Every `config.WithX` becomes `vloggo.WithX`, and every `types.X` becomes `vloggo.X` with the new name below.

## Constructors and registry

| v2 | v3 |
|---|---|
| `NewInstanceE(client, opts...)` | `New(client, opts...)` |
| `NewInstance(client, opts...)` (fallback logger on error) | `New`; handle the error |
| `NewInstanceFromInputE(input)`, `NewInstanceFromInput(input)` | `NewFromInput(input)` |
| `NewInstanceFromConfigE(cfg)`, `NewInstanceFromConfig(cfg)` | `New(client, opts...)` or `NewFromInput` |
| `Clone(base, client, opts...)` | `New` with the same options |
| `RemoveInstance`, `ClearInstances`, `GetAllInstances` | Removed. Keep the logger you created and call `Close` |

`New` always returns a new logger. In v2 a second `NewInstance` with the same client returned the first logger and ignored the new options.

## Types and methods

| v2 | v3 |
|---|---|
| `*vloggo.VLoggo` | `*vloggo.Logger` |
| `logger.GetConfig()` | `logger.Config()` |
| `types.VLoggoConfig` | `vloggo.Config` |
| `types.VLoggoConfigInput` | `vloggo.ConfigInput` |
| `types.VLoggoOutputs`, `types.VLoggoOutputsInput` | `vloggo.Outputs`, `vloggo.OutputsInput` |
| `types.VLoggoFormat`, `types.VLoggoFormatInput` | `vloggo.Format`, `vloggo.FormatInput` |
| `types.VLoggoRotation`, `types.VLoggoRotationInput` | `vloggo.Rotation`, `vloggo.RotationInput` |
| `types.VLoggoSMTP`, `types.VLoggoSMTPInput` | `vloggo.SMTP`, `vloggo.SMTPInput` |
| `types.Paths{Txt, Json}`, `types.PathsInput` | `vloggo.Paths{Text, JSON}`, `vloggo.PathsInput` |
| `types.LogLevel`, `types.Debug` ... `types.Fatal` | `vloggo.Level`, `vloggo.LevelDebug` ... `vloggo.LevelFatal` |
| `types.LogData` | `vloggo.Data` |
| `types.ConsoleText`, `types.ConsoleJSON`, `types.ConsoleFormat` | `vloggo.ConsoleText`, `vloggo.ConsoleJSON`, `vloggo.ConsoleFormat` |
| `types.LogEntry`, `types.LogError` | Internal; not needed by callers |
| `config.DefaultDirectory`, `config.DefaultRetentionDay` | `vloggo.DefaultDirectory`, `vloggo.DefaultRetentionDays` |

## Removed legacy options and fields

| v2 | v3 |
|---|---|
| `WithConsole(b)`, `Config.Console` | `WithOutputs(vloggo.Outputs{Console: b, ...})` |
| `WithJSON(b)`, `Config.Json` | `WithOutputs(vloggo.Outputs{JSON: b, ...})` |
| `WithDebug(true)`, `Config.Debug` | `WithLevel(vloggo.LevelDebug)` |
| `WithFilecount`, `Config.Filecount`, input `filecount` | Removed. Use `Rotation.RetentionDays` and `Rotation.MaxTotalSize` |
| `...Set` fields (`ClientSet`, `SecureSet`, ...) | Removed. Explicit values are tracked internally |
| `NotificationIssue` | Removed. The problem is reported as an `SMTP_CONFIG` diagnostic |
| `config.Normalize`, `Resolve`, `Validate`, `ValidateSMTP`, `FromInput`, `ApplyInput`, `Date` | Removed. `New`, `NewFromInput` and `Update` validate |

`WithOutputs` sets all three flags, so list every output you want.

## Durations

Timings are `time.Duration` instead of milliseconds:

```go
// v2
config.WithThrottle(300_000)
config.WithNotificationTimeout(10_000)
types.VLoggoSMTP{ConnectionTimeout: 5000}

// v3
vloggo.WithThrottle(5 * time.Minute)
vloggo.WithNotificationTimeout(10 * time.Second)
vloggo.SMTP{ConnectionTimeout: 5 * time.Second}
```

In JSON input they accept Go duration strings (`"5m"`) and still accept numbers of milliseconds, so v2 JSON keeps its meaning.

## JSON input

| v2 key | v3 key |
|---|---|
| `json`, `console`, `debug` | `outputs.json`, `outputs.console`, `level` |
| `filecount` | removed |
| `directory.txt` | `directory.text` |

Explicit invalid values still fail validation. A zero SMTP timeout now selects the default instead of failing.

## Option behavior

- `WithFormat` keeps the current value of an empty field, so `WithFormat(vloggo.Format{Timezone: "UTC"})` no longer resets the console format. Order with `WithConsoleFormat` no longer matters.
- `WithDirectory` keeps the current path of an empty field.
- `WithSMTP` with `Secure: false` on port 465 still infers TLS. Use `SMTPInput.Secure` or `SMTP_SECURE=false` to force a plain connection on that port.
- SMTP debug traces go to the console writer instead of stdout directly.
