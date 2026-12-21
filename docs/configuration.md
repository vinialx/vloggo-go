# Configuration

A logger is configured once by [`New`](https://pkg.go.dev/github.com/vinialx/vloggo-go/v3#New) with options, or by [`NewFromInput`](https://pkg.go.dev/github.com/vinialx/vloggo-go/v3#NewFromInput) with a partial configuration decoded from JSON. Both return an error when the result is invalid; there is no fallback logger.

```go
logger, err := vloggo.New("api",
	vloggo.WithLevel(vloggo.LevelWarn),
	vloggo.WithOutputs(vloggo.Outputs{Console: true, Text: true, JSON: true}),
	vloggo.WithDirectory(vloggo.Paths{Text: "/var/log/api/text", JSON: "/var/log/api/json"}),
	vloggo.WithFormat(vloggo.Format{Timezone: "America/Sao_Paulo"}),
	vloggo.WithRotation(vloggo.Rotation{RetentionDays: 14}),
	vloggo.WithRedact("password", "headers.authorization"),
)
```

Each call to `New` returns a new, independent logger. Keep the one you need; two loggers writing to the same directories do not coordinate rotation.

## Defaults

| Field | Default | Meaning |
|---|---|---|
| `Client` | `CLIENT_NAME`, else `VLoggo` | Application name: the `client` field and the default directory name |
| `Level` | `INFO` | Lowest level written |
| `Outputs.Console` | `true` | Console events |
| `Outputs.Text` | `true` | Daily text files |
| `Outputs.JSON` | `false` | Daily JSONL files |
| `Directory.Text` | `~/<client>/logs` | Text directory |
| `Directory.JSON` | `~/<client>/json` | JSONL directory |
| `Format.Timezone` | Local time zone | Text dates and file days (IANA name) |
| `Format.Console` | `text` | Console format: `text` or `json` |
| `Rotation.RetentionDays` | `31` | Days of files kept, today included |
| `Rotation.MaxFileSize` | 20 MiB | Size that starts a new segment |
| `Rotation.MaxTotalSize` | 1 GiB | Total size of all managed files |
| `Redact` | none | Paths replaced by `[REDACTED]` ([redaction.md](redaction.md)) |
| `StartupMessage` | `false` | Writes `APP_START` when the logger is created |
| `Notify` | `true` only when SMTP is complete | FATAL emails ([smtp.md](smtp.md)) |
| `Throttle` | 30s | Minimum interval between two emails |
| `NotificationTimeout` | 10s | Bound of one email attempt |
| `RetryDelay` | 1s | Wait after a failed email |
| `SMTP.*Timeout` | 10s | Connection, greeting and command timeouts |
| `ConsoleOut`, `ConsoleErr` | stdout, stderr | Console writers ([outputs.md](outputs.md)) |
| `RemoteOutputs` | none | HTTP log receivers ([remote.md](remote.md)) |

The default directories follow the client name, also after `Update(WithClient(...))`, unless a directory was set explicitly.

## Options

Options apply in order. Struct options merge: an empty string or zero number keeps the current value.

| Option | Sets |
|---|---|
| `WithClient` | `Client` |
| `WithLevel` | `Level` (case-insensitive) |
| `WithOutputs` | All three `Outputs` flags |
| `WithDirectory` | Nonempty `Paths` fields |
| `WithFormat` | Nonempty `Format` fields |
| `WithConsoleFormat` | `Format.Console` |
| `WithConsoleWriters` | `ConsoleOut`, `ConsoleErr` (nil restores the default) |
| `WithRotation` | Nonzero `Rotation` fields |
| `WithRedact` | Replaces `Redact` |
| `WithStartupMessage` | `StartupMessage` |
| `WithNotify` | `Notify`, explicitly |
| `WithThrottle`, `WithRetryDelay`, `WithNotificationTimeout` | Notification timing |
| `WithSMTP` | `SMTP`, and stops reading `SMTP_*` |
| `WithRemoteOutputs` | Replaces `RemoteOutputs` |
| `WithInput` | The fields set in a `ConfigInput` |

## JSON input

`ConfigInput` mirrors `Config` with pointer fields, so an omitted field keeps its value and an explicit `false`, `0` or `""` is applied and validated. Keys are camelCase. Durations are Go duration strings (`"250ms"`, `"5s"`, `"1m"`) or numbers of milliseconds.

```json
{
  "client": "worker",
  "level": "warn",
  "outputs": { "console": true, "text": false, "json": true },
  "directory": { "json": "/var/log/worker" },
  "format": { "timezone": "UTC", "console": "json" },
  "rotation": { "retentionDays": 14, "maxFileSize": 10485760 },
  "redact": ["password", "headers.authorization"],
  "notify": true,
  "throttle": "5m",
  "smtp": { "host": "smtp.example.com", "port": 465, "to": ["ops@example.com"] }
}
```

```go
var input vloggo.ConfigInput
if err := json.Unmarshal(data, &input); err != nil {
	return err
}
logger, err := vloggo.NewFromInput(input)
```

`Config` itself has no JSON encoding: it holds writers and secrets.

## Validation

`New`, `NewFromInput` and `Update` reject:

- an empty client, or one with `/`, `\`, `.` or `..` while a default directory is in use;
- a level other than `DEBUG`, `INFO`, `WARN`, `ERROR`, `FATAL`;
- a time zone that is empty or unknown to `time.LoadLocation`;
- a console format other than `text` or `json`;
- a retention or size limit below 1;
- a negative throttle, retry delay or SMTP timeout, and a notification timeout below or equal to zero;
- empty directories or redaction paths, or values with control characters.

Missing SMTP settings are not an error: see [smtp.md](smtp.md).

## Environment variables

| Variable | Use |
|---|---|
| `CLIENT_NAME` | Default client when `New` receives `""` |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM`, `SMTP_TO`, `SMTP_SECURE` | SMTP settings when none were given and notifications are not disabled. `SMTP_TO` is comma separated |

VLoggo does not load `.env` files.

## Updating a running logger

`Update` applies options to the current configuration and validates the result before anything changes. On error the logger keeps its configuration. Events already being written finish with the previous outputs; the email throttle and the in-flight guard are kept.

```go
if err := logger.Update(vloggo.WithLevel(vloggo.LevelDebug)); err != nil {
	return err
}
```

`Config` returns a copy of the resolved configuration. Changing it has no effect on the logger.
