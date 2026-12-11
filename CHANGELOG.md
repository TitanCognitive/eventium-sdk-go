# Changelog

All notable changes to the Eventium Go SDK.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

Nothing yet.

## [0.1.6] - 2026-12-11

Three operations the contract publishes had no named path in this SDK.

### Added - `dev_agent_models`, `dev_agent_turn`, `developer_mcp_test_catalog`

The path table carried 27 of the 30 entries the other SDKs name. The three absent
keys are all published by the pinned contract (`2026-12-10.1`, 37 paths) and were
already embedded in this package:

```
dev_agent_models            GET   /api/dev/agent/models
dev_agent_turn              POST  /api/dev/agent/turn
developer_mcp_test_catalog  GET   /api/developer/mcp-test/catalog
```

Nothing became unreachable while they were missing — a caller could pass the path
string directly — so this is a completeness fix rather than a defect repair. It was
found by independent certification reading the DISTRIBUTED artifact, not the
repository.

**`TestPathTableMatchesPythonSDK` is the test that detects this, and it had been
reporting the divergence correctly — to nobody.** It resolves the Python SDK by the
monorepo-relative path `../python/src/eventium/resources/_shared.py`, which is never
present in a published module, so it skipped. The skip is honest and
`EVENTIUM_SDK_PARITY_REQUIRED=1` turns it into a failure — but **the default path is
the one that runs, and the default was the skip.** An override that CI sets and a
release does not is a guard for CI, not for the artifact.

Verified with both arms, against the **published PyPI `eventium` 0.1.5 wheel** rather
than a monorepo sibling, so this is parity between two distributed artifacts:

```
parity REQUIRED, Python source hidden    exit 1, both parity tests FAIL
parity REQUIRED, published Python given  exit 0, both parity tests PASS
```

The control arm matters: without it, a pass only shows the test ran, not that it
could have failed.

### Changed - a test name said thirty-four while its body asserted thirty-seven

`TestTheContractPublishesThirtyFourPaths` is now
`TestTheContractPublishesThirtySevenPaths`. The assertion was already correct (37
paths, version `2026-12-10.1`); only the name was stale, which is the kind of thing a
reader trusts and a compiler never checks.

## [0.1.5] - 2026-12-11

Both headline chat operations were unusable against the deployed service, and
the offline suite certified them anyway. Measured against production on
2026-12-11, not reasoned about.

> **Why this is 0.1.5, and why 0.1.2 to 0.1.4 have no entries below.**
> Those three versions are tagged in this repository and published on the Go
> module proxy (`@latest` was `v0.1.4` on 2026-12-10), and **each was tagged
> with `const Version = "0.1.0"` and a changelog whose newest entry was
> `[0.1.1]`** — no bump, no entry. The gap below is that history, left visible
> rather than back-filled.
>
> The module proxy and `sum.golang.org` are **append-only**: re-pointing a
> published tag does not replace it, it breaks the checksum for every `go get`
> of that version, and there is no unpublish. So the next version is `0.1.5`.

### Fixed

- **Every successful thread create returned a thread with no id, and nothing
  failed.** `POST /api/chat/threads` answers
  `{"schema_version": "1.0", "thread": {...}}`, and `CreateThread` handed that
  envelope straight back, so a caller reading `created["id"]` — exactly what
  this README demonstrated — got `nil` from a **201**. No error, no warning,
  no log line: the call looked like it worked. The envelope is now unwrapped,
  and the flat shape is still accepted, because the contract declares **no
  schema** for that 201 and so cannot adjudicate which is canonical.

  It stayed invisible because it was **masked** by the next defect: the same
  call was refused before it ever returned a body. *You cannot find a parsing
  bug on a request that never succeeds.*

- **`Chat.CreateThread` sent no `Idempotency-Key`, and the gateway requires
  one.** Measured:

  ```
  POST /api/chat/threads   no Idempotency-Key -> 422 VALIDATION_FAILED
                                                 details.field = "Idempotency-Key"
                                                 "Idempotency-Key is required."
                           with the header    -> 201, thread created
  ```

  A doc comment recorded the omission as deliberate — sending the header would
  unlock automatic retry in this SDK alone, and an operation that retries in
  one language and not another is a portability trap. The reasoning was
  coherent and its premise was false: the header is not an optimisation, it is
  the difference between a thread and a refusal.

- **`Chat.Stream` sent a body the operation rejects outright.** It sent
  `{"message": "<text>"}`; the gateway answers `422 VALIDATION_FAILED`,
  `"message must be an object."`, then names each further missing field in
  turn. The real required set is `schema_version`, `thread_id`,
  `client_request_id`, `message` (an **object** whose `id` is a UUID) and
  `mode`. `message.id` is **not surfaced at the top level of the published
  schema**, so a reader of the contract alone would not know to send it.

- **`Workspaces.SelectAgent` and `Workspaces.SelectMemory` used `PUT`, which
  is not routed.** Measured: `PUT /api/workspaces/<uuid>/agent-selection` is
  `405 method not allowed`; `POST` is routed, and the pinned contract declares
  `POST` for both. The 405 arrives in the **proxy's** envelope
  (`{"code":405,...}`) rather than `eventium.error.v1`, so it never reached
  this SDK's error handling as a recognisable API error — which is much of why
  a wrong verb survived four releases on two operations.

- **`Version` was `0.1.0` in every release from `v0.1.1` through `v0.1.4`, so
  those four releases each reported `eventium-go/0.1.0` as their
  `User-Agent`.** Read directly from this repository's own tags. Anyone who
  shipped `v0.1.4` and looked at their request logs saw `0.1.0`, which makes a
  version mismatch look like a dependency problem on their side.

  The guard that should have caught it asserted mere *membership* of `Version`
  in the changelog text — and since `Version` stayed `"0.1.0"` while the
  `## [0.1.0]` entry remained in the file, it was satisfied forever. It now
  asserts the **newest released heading equals `Version`**, so a partial bump
  is red.

### Added

- **`Idempotency-Key` is now sent on every non-safe request**, minted once per
  logical call and re-sent unchanged across this SDK's own retries, so a
  replayed attempt is deduplicated by the server rather than applied twice.
  This answers the portability objection the old comment raised instead of
  overriding it: a key stable for the call makes a retry safe in *every*
  language, so doing it everywhere removes the asymmetry rather than creating
  one.

  It is deliberately **not** scoped to the five operations the contract marks
  the header required on. The gateway's own idempotency guard runs with
  `required=True` on roughly thirty non-safe paths, and the product's web
  client sets the header on every non-`GET`/`HEAD` request without consulting
  the contract at all. An SDK implementing the contract exactly would still
  omit the header wherever the two disagree, and would break again the day a
  thirty-first path is added.

  The mint can fail here (`crypto/rand`), and the error is returned rather
  than swallowed: a failed mint would otherwise send the request with no key
  and surface as a confusing 422 standing in for "this machine has no entropy
  source".

- `NewClientRequestID()`, because resuming a turn requires re-sending the
  **same** `client_request_id`, so a caller who intends to reconnect must be
  able to mint one and keep it.

- `StreamOptions`, carrying `Mode`, `ClientRequestID`, `MessageID`,
  `WorkspaceID` and `LastEventID`.

### Changed

- **`Chat.Stream`'s signature changed and `threadID` is now required.**
  `Stream(ctx, message, threadID string, options StreamOptions)` replaces five
  positional strings. `threadID` was one of those five and defaulted to
  absent, which made the call printed in this README construct a request that
  cannot succeed. Create a thread, then stream against its id.

  `Mode` is `auto` | `write` | `rule` — a **different** closed set from
  `ThreadOptions.Mode`'s `single` | `multi`. The two do not overlap, so
  conflating them sends a value this operation accepts none of; it is now
  refused in the client, before any request is sent, rather than by the
  gateway. (`mode` is optional server-side and defaults to `auto`, so the SDK
  defaults and sends it rather than demanding it.)

- **A minted key does not widen retry eligibility.** Only a caller-supplied
  key, or the server's own `retryable: true`, does — exactly as before. This
  is load-bearing: `shouldRetry` unlocks replay for a non-idempotent method
  that carries a key, so feeding a *minted* key into that rule would have
  silently opted every `POST` in this SDK into automatic retry, and a replay
  is a genuine duplicate write on any path where the server keeps no claim to
  deduplicate against. The observable retry behaviour of this module is
  unchanged from `v0.1.4`; only the headers changed.

- README and `examples/chatstream` show the corrected flow — create a thread,
  then stream against its id — and both now state that resuming requires
  re-sending the same `ClientRequestID`.

### The test gateway was the real defect

`client_test.go`'s gateway served its scripted response to whatever arrived
and never looked at a header, so the suite was green across four releases
while the real gateway refused the request. **A mock that does not enforce the
contract's required parameters certifies conformance it never tested, and that
is worse than having no mock, because it produces evidence.** The new
`contract_guard_test.go` refuses as production does — 422,
`VALIDATION_FAILED`, the field named in `details.field` — under two rules:

1. the required-header set **derived from the pinned contract by resolving
   `$ref`**. Every parameter in that document is a `$ref`, so an inline read of
   `operation["parameters"]` finds **zero** required headers and reports a
   clean result; that blindness is the mechanism by which this shipped four
   times. Hand-listing the set is rejected because a hand-listed set goes
   stale silently, so a test asserts the derived set is non-empty and still
   names exactly five `Idempotency-Key` operations.
2. the rule the contract **cannot** express: any non-safe method must carry an
   `Idempotency-Key` whatever path it is on.

Proven by re-introducing the defect rather than asserted:

```
defect + new guard + new tests        16 FAIL
defect + guard disabled (old mock)     5 FAIL
fix restored                           0 FAIL
```

So the contract guard accounts for **11** of the 16 — failures a header-blind
mock lets through by construction. The remaining 5 are new direct assertions
that did not exist before, and the third row is the real finding: **with the
guard disabled, the previous suite is fully green while the defect is
present.** It was not that the old suite was weak; it certified a request
production refuses.

One test asserted the header was **absent**. It encoded the defect as the
expectation, so it would have failed this fix and passed the bug; it is
inverted, with the reversal noted in place.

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
