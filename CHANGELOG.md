# Changelog

All notable changes to the Eventium Go SDK.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

Nothing yet.

## [0.1.1] - 2026-12-10

Re-pins the embedded contract to `2026-12-09.3` (file sha256
`74c7a24b4cc2c5a9e5d67db63a3f6bff312a60ba8cfc2f7728e4b6c5c449fc28`, canonical
sha256 `9e54774c31ec4cd95f91c40f9144198da79c4fb3647086365747f78af8d55da7`),
replacing the `2026-08-11` contract embedded in v0.1.0. The surface is
unchanged at 37 paths / 42 operations — this is a re-pin, not an API change.

v0.1.0 was published to the module proxy (correcting the [0.1.0] note below,
which predates that) and is **retracted** in `go.mod`: it embedded a
superseded contract and should not be selected. Use v0.1.1 or later.

### Changed

- Embedded contract advanced from `2026-08-11` to `2026-12-09.3`.
- Contract-version literals in the tests and the `ContractVersion` doc comment
  updated to match the embedded document.

### Fixed

- SDK-DEFECT-01 for `GET /api/me/capabilities`: `access_overlays` and
  `privileged_grants` are arrays in the 2026-12-09.3 `CapabilityDocumentV1`,
  and were not in `CollectionKeys`, so the page reader returned an empty slice
  from a successful response. Appended (lowest precedence). The contract-derived
  guard now recognises every array collection in the pinned document.

## [0.1.0] - 2026-11-12

Initial release. **Not published**, and not yet `go get`-able: a Go module
path is its import path, and the one in `go.mod` is provisional pending
OD-5. See the status note in the README.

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
