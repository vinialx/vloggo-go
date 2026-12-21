# 0002. No global logger registry

Status: accepted (2026-12-20).

## Context

v2 kept a process-wide map from client name to logger. `NewInstance("api")` returned the existing logger when one was registered, silently ignoring the options of the second call; `Update(WithClient(...))` had to rename the registry entry and fail on collisions; tests had to call `ClearInstances`; and the gateway had to call `RemoveInstance` before creating its logger to make its options take effect.

## Decision

`New` and `NewFromInput` always return a new logger owned by the caller. `NewInstance*`, `RemoveInstance`, `ClearInstances`, `Clone` and `GetAllInstances` are removed. An application that wants one shared logger keeps it in a variable or passes it down, like any other dependency. `Child` covers per-request loggers.

## Consequences

- Options always apply. Renaming a client has no global effect.
- Nothing stops two loggers from writing to the same directories; their rotation does not coordinate. The documentation says to give each logger its own directories.
