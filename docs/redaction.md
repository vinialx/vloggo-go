# Redaction

`WithRedact(paths...)` lists the fields whose values are replaced by `"[REDACTED]"` in every output. Redaction runs once per event, before any output sees it, on a copy: the caller's maps and structs are never changed.

## Paths

Matching is case-insensitive.

| Path | Matches |
|---|---|
| `password` | A key named `password` at any depth, in context, data and error fields |
| `headers.authorization` | `authorization` directly under a key `headers`, at any depth |
| `users.*.token` | `token` in every element of `users`; `*` matches one key or array index |
| `data.password`, `context.password`, `error.code` | A leading `data`, `context` or `error` part is ignored, so these equal `password` and `code` |
| `error.message` | The message of the event error and of its causes, and the message line of its stack |

A dotted path matches the end of the field path, so `headers.authorization` also matches `request.headers.authorization`.

## Values

- Maps, slices, arrays, pointers and structs are copied. Struct fields use their `json` tag name; unexported fields and `json:"-"` are skipped.
- `[]byte` becomes base64. `time.Time` becomes RFC 3339. NaN and infinities become strings. Functions become `"[Function]"`, channels `"[chan]"`.
- A value that contains itself becomes `"[Circular]"`. Nesting deeper than 20 levels becomes `"[MaxDepth]"`.

## Errors

The first error in the metadata becomes the event `error`:

| Field | Source |
|---|---|
| `name` | Type name; `Error` for `errors.New` and `fmt.Errorf` |
| `message` | `err.Error()` |
| `stack` | `StackTrace() string`, when the error implements it. Go has no standard stack |
| `cause` | `errors.Unwrap(err)`, recursively |
| `causes` | `Unwrap() []error` (for example `errors.Join`) |
| other keys | Exported fields of the error struct |

When `error.message` is redacted, the message is also removed from the start of the stack, including every line of a multi-line message. If the stack has an unknown layout, only its indented frame lines are kept.

## Limits

Redaction works on field names. It cannot find a secret inside the event message, inside a string value of another field, or in a stack frame. Keep secrets out of messages and free text.
