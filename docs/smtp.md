# FATAL notifications by email

Only `FATAL` events send email. `Fatal` writes the event to every output, then waits for the email. It never exits the process and does not return the delivery error; `FatalContext` bounds the attempt with a context and returns it.

```go
logger, err := vloggo.New("api",
	vloggo.WithNotify(true),
	vloggo.WithThrottle(5*time.Minute),
	vloggo.WithSMTP(vloggo.SMTP{
		Host:     "smtp.example.com",
		Port:     465,
		Username: "service-account",
		Password: os.Getenv("SMTP_PASSWORD"),
		From:     "Logs <logs@example.com>",
		To:       []string{"ops@example.com"},
	}),
)

if err := logger.FatalContext(ctx, "DB_UNAVAILABLE", "Database is unavailable"); err != nil {
	// The event was logged; the email was not sent.
}
```

## When notifications are on

| `Notify` | SMTP settings | Result |
|---|---|---|
| `WithNotify(false)` | any | No email. `SMTP_*` variables are not read |
| not set | none given | `SMTP_*` variables are read. Complete settings turn notifications on; partial ones stay silent |
| not set | complete | Notifications on |
| `WithNotify(true)` | incomplete or invalid | Logging continues. One `SMTP_CONFIG` diagnostic per distinct problem, on the console |

Complete means host, port 1–65535, username, password, a valid `From` address and at least one valid recipient.

## Delivery

- One email at a time. A FATAL event during a delivery, or within `Throttle` of the last successful one, sends nothing.
- After a failure, nothing is sent for `RetryDelay`.
- One attempt lasts at most `NotificationTimeout`. `ConnectionTimeout`, `GreetingTimeout` and `SocketTimeout` bound each step.
- `Update` keeps the throttle and in-flight state.

## Transport security

- `Secure` uses implicit TLS (TLS 1.2 or later). It is inferred for port 465; `SMTPInput.Secure` or `SMTP_SECURE` set it explicitly.
- Otherwise STARTTLS is used when the server offers it. `RequireTLS` fails the delivery when it does not.
- `SMTP.Debug` writes a connection trace to the console.

## Message

The email is `multipart/alternative` with a plain-text and an HTML body. The subject is `[FATAL] <client> - <code>`. Both bodies list the full event ID, the timestamp in `Format.Timezone`, client, level, code, caller and message, then the redacted context, data and error as JSON. All values are HTML-escaped.
