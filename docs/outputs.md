# Events and local outputs

## Event

Every call such as `logger.Info(code, message, metadata...)` builds one event, sanitizes it once, and hands the same event to every enabled output.

| Field | Content |
|---|---|
| `eventId` | Random UUID v4, shared by all outputs of the event |
| `client` | `Config.Client` |
| `level` | `DEBUG`, `INFO`, `WARN`, `ERROR` or `FATAL` |
| `timestamp` | UTC, millisecond precision: `2026-11-12T17:32:09.041Z` |
| `code` | Stable identifier chosen by the caller, such as `HTTP_START`. Must be nonempty |
| `caller` | `file.go:line` of the logging call |
| `message` | Human-readable text. It is never redacted, so keep values out of it |
| `context` | Fields added by `Child`, omitted when empty |
| `data` | Fields from the metadata arguments, omitted when empty |
| `error` | The first `error` in the metadata, omitted when none ([redaction.md](redaction.md)) |

Metadata arguments are maps, `vloggo.Data`, structs (exported fields, named by their `json` tag) or errors. Maps and structs are merged into `data` in order; a value that is not an object is stored under `data.value`. An error passed directly, or under the `error` key of a map, becomes the event `error`.

Events below `Config.Level` are dropped before any work. `Fatal` never exits the process.

## Child loggers

`Child(vloggo.Data{...})` returns a logger that adds those fields to `context`. Values are copied and redacted when the child is created; keys of a child override those of its parent. A child shares the configuration, outputs and lifecycle of its parent: `Update` or `Close` on either affects both.

## Console

`Outputs.Console` writes each event as one line. `DEBUG` and `INFO` go to `ConsoleOut` (default stdout); `WARN`, `ERROR`, `FATAL` and the logger's own diagnostics go to `ConsoleErr` (default stderr). `WithConsoleWriters(os.Stderr, os.Stderr)` keeps stdout free for a program's output.

Text format (default):

```text
[api] [12/11/2026 14:32:08.125] [evt-550e8400] [INFO ] [HTTP_START] : Request received > requestId=req-8f21 > method=POST
```

- The date uses `Format.Timezone`. The ID is `evt-` plus the first eight hex digits of the event ID.
- Context and data follow as `key=value`, sorted by key, context first. Only the name and message of an error are shown.
- Control characters, line breaks and the Unicode line separators are escaped, so a value cannot forge a second line.

JSON format (`WithConsoleFormat(vloggo.ConsoleJSON)`) writes the same object as the JSONL files, for log shippers and platforms that read stdout:

```json
{"eventId":"550e8400-e29b-41d4-a716-446655440000","client":"api","level":"INFO","timestamp":"2026-11-12T17:32:08.125Z","code":"HTTP_START","caller":"routes.go:42","message":"Request received","context":{"requestId":"req-8f21"},"data":{"method":"POST"}}
```

## Text and JSONL files

`Outputs.Text` and `Outputs.JSON` write the text line and the JSON object, one event per line, to daily files in `Directory.Text` and `Directory.JSON`. The outputs are independent: with both off, no directory is created. See [rotation.md](rotation.md) for file names and limits.

Writes are synchronous. A failing directory is reported once on the console as a `FILE_INIT` or `FILE_WRITE` diagnostic, and again only after it recovers and fails anew; the other outputs keep working.

## Diagnostics

Problems of the logger itself (a file that cannot be written, an incomplete SMTP configuration, a failed email) are written to `ConsoleErr` as `ERROR` events with caller `(internal)`. They are never sent to the output that failed.
