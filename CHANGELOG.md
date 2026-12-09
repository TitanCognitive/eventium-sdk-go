# Changelog

All notable changes to the Eventium Go SDK.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

Nothing yet.

## [0.1.0] - 2026-11-12

Initial release. **Not published to a registry yet.** The module path is now
SETTLED (OD-5 resolved, 2026-12-09): `github.com/TitanCognitive/eventium-sdk-go`,
which the toolchain can `go get` directly once this repository is public. No
vanity domain and no go-import meta tag are involved.

### Added

- A client for every operation in the published Eventium developer
  contract, across twelve namespaces, with the contract pinned at
  `2026-08-11` and embedded via `go:embed`.
- **Zero dependencies.** Transport is `net/http`, JSON is `encoding/json`.
- One error type over the gateway's three wire dialects, carrying `Code`,
  `Retryable` and `RetryableStated` — the last of which records whether the
  *server* stated retryability or the SDK inferred it, because a 503 is
  returned both for a transient failure and for a permanently closed
  entitlement gate.
- NDJSON chat streaming with `Last-Event-ID` resumption, cancellation,
  out-of-order detection, and a truncated-stream error: a 200 is not a
  completed turn.
- Bounded, full-jitter retries that refuse to replay a non-idempotent
  request without an idempotency key or an explicit server statement.
- `context.Context` on every call, as a Go API should have.

### Notes

- The contract-derived SDK-DEFECT-01 guard is present from the first
  commit, and the streaming payload is read from `data` — both of which
  earlier SDKs in this family got wrong.
