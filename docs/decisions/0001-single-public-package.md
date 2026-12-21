# 0001. One public package, implementation in internal/

Status: accepted (2026-12-20).

## Context

v2 split the API across three packages: `vloggo` (logger), `config` (options) and `types` (structs). Every caller imported all three, names stuttered (`types.VLoggoConfig`, `config.WithOutputs(types.VLoggoOutputs{...})`), and `internal` used a package named `services` that imported `config`, so options and services depended on each other.

## Decision

- Everything a caller uses lives in the root package `vloggo`: `Logger`, `Config`, options, `ConfigInput`, levels, `Data`.
- The implementation lives in `internal/`, one package per subject: `record`, `format`, `redact`, `file`, `email`, `remote`. Internal packages never import the root package; each has its own small configuration struct that the root fills.
- `depguard` keeps `record` and `redact` as leaves, `format` free of outputs, and the outputs independent of each other and of `redact` (values are redacted before they reach an output).

## Consequences

- One import: `vloggo "github.com/vinialx/vloggo-go/v3"`.
- The internal event type (`record.Entry`) is not public; no caller needed it.
- `email.SMTP` mirrors `vloggo.SMTP` field by field and the root converts with a type conversion, so the compiler reports any drift.
