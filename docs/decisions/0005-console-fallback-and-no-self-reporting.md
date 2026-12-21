# 0005. Problems of an output are reported on the console only

Status: accepted (2026-12-20).

## Context

When an output fails (a directory without permission, an SMTP server that refuses, a remote receiver that is down), the logger must say so somewhere. Logging the failure as an ordinary event sends it through every output, including the failing one: a remote output would queue an event about its own failure, which fails again, and so on.

## Decision

- Diagnostics are `ERROR` events with caller `(internal)` written only to `ConsoleErr`, and only when the console output is enabled.
- A failing file directory is reported once until it recovers. An SMTP configuration problem is reported once per distinct problem. Remote send failures are counted in `Stats()` and reported at most once per failure streak.
- Applications that ship remotely keep the console on, so the platform's log capture holds the events a remote output lost.

## Consequences

- No feedback loop between an output and its own errors.
- With the console disabled, the only signal of a failing remote output is `Stats()`.
