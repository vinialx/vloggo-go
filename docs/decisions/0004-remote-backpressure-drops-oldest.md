# 0004. Remote outputs never block the caller; a full queue drops the oldest event

Status: accepted (2026-12-20).

## Context

A remote receiver can be slow, down or refusing data. The logging call runs on the application's request path. Waiting for the network there turns a logging outage into an application outage; buffering without limit turns it into a memory leak.

## Decision

- Each remote output has its own bounded queue and worker. A log call only enqueues the sanitized event; the worker encodes and sends it, so the call never waits for the network.
- When the queue is full, the oldest queued event is dropped to make room and counted in `Stats().Dropped`. Recent events are the ones needed to understand an ongoing problem.
- One output never delays another: a slow receiver fills only its own queue.
- Retries use exponential backoff with jitter and a cap, honor `Retry-After`, and happen only for network errors, 429 and 5xx. Other 4xx answers are final and counted as failed.
- `Flush` and `Close` send what is queued until their deadline; what is left is counted as dropped.

## Consequences

- Logging cost is bounded and predictable under any receiver failure.
- Events can be lost remotely. The console output stays on as a fallback ([0005](0005-console-fallback-and-no-self-reporting.md)), and the counters show the loss.
