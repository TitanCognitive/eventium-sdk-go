# Eventium Go SDK

The official Go client for the [Eventium API](https://api.eventium.ai).

```go
package main

import (
    "context"
    "fmt"

    eventium "github.com/TitanCognitive/eventium-sdk-go"
)

func main() {
    client, err := eventium.New(eventium.FromEnv())   // EVENTIUM_API_KEY
    if err != nil {
        panic(err)
    }

    scopes, err := client.Me().Scopes(context.Background())
    if err != nil {
        panic(err)
    }
    for _, scope := range scopes {
        fmt.Println(eventium.Field(scope, "kind", ""), eventium.Field(scope, "id", ""))
    }
}
```

Go 1.22 or newer. **Zero dependencies** — transport is `net/http`, JSON is
`encoding/json`, and `go.sum` is empty because there is nothing in it.

---

## Installing

```sh
go get github.com/TitanCognitive/eventium-sdk-go
```

The module is distributed from GitHub, so its import path **is** its module
path and `go get` resolves it directly — no vanity domain and no `go-import`
meta tag (OD-5, settled 2026-12-09). A Go module path is its import path and a
one-way door for consumers, so the name is fixed before the first tag.

The whole SDK is deliberately one package in the module root, so the path
lives in exactly one line of `go.mod` plus the example imports. There are no
intra-module imports to rewrite.

## What this covers

One method per operation in the **published** Eventium developer contract,
a byte-identical copy of which is embedded so `ContractVersion` needs no
network call. Operations the platform implements but does not publish are
deliberately absent: an undocumented route carries no compatibility
guarantee, and a client that called one would break its users on a
deployment they could not see.

| Namespace | Operations |
|---|---|
| `client.Health()` | `Check`, `Dependencies` |
| `client.Platform()` | `Config` |
| `client.Me()` | `Scopes`, `Capabilities`, `VerifyCredential`, `Allows` |
| `client.APIKeys()` | `List`, `Create`, `Delete` |
| `client.Webhooks()` | `EventTypes`, `ListEndpoints`, `CreateEndpoint`, `UpdateEndpoint`, `DeleteEndpoint`, `Deliveries`, `SendTest` |
| `client.Chat()` | `ListThreads`, `CreateThread`, `Stream` |
| `client.MCP()` | `ListTools`, `InstallTool`, `InvokeTool` |
| `client.Skills()` | `List`, `Install` |
| `client.Marketplace()` | `Listings`, `CreateListing`, `Install` |
| `client.Documents()` | `Ingest` |
| `client.Media()` | `InitUpload` |
| `client.Workspaces()` | `SelectAgent`, `SelectMemory` |

There is **no `Projects` namespace**, because the published contract has no
projects collection. `client.Me().Scopes` is the discovery operation.

`client.Do` with a hand-built `Request` is exported for the same reason: an
operation added to the contract after this release stays reachable without
waiting for a new version.

## Reading a response

Responses decode to `any` rather than generated structs. The gateway's
published schemas do not type every field, and a struct that silently drops
what it does not know is worse than a map you can see all of.

```go
page, err := client.Do(ctx, eventium.NewRequest("GET", "/api/api-keys"))
for _, item := range eventium.PageItems(page) {
    fmt.Println(eventium.Field(item, "id", ""))
}
```

**Never read a collection by name.** `GET /api/api-keys` returns its items
under `keys`, while others use `items`, `data`, `endpoints` and more — so a
caller that hardcodes one is correct for one endpoint and silently empty for
the rest. `PageItems` knows all of them.

## Errors

```go
keys, err := client.APIKeys().List(ctx)
if apiErr, ok := eventium.AsAPIError(err); ok {
    if apiErr.StatusCode == 401 { /* credential rejected */ }
    fmt.Println(apiErr.Code, apiErr.RequestID)
}
```

The gateway speaks three error dialects and documents one. The contract
describes `eventium.error.v1`; the credential layer answers before any
handler runs with a flat `{"error": "..."}` — every 401 looks like this —
and an unrouted path returns the framework's `{"code": 405, "message": ...}`.
All three normalise to `*APIError`, so an auth failure is not reported as
"unknown error".

**Read `Retryable` together with `RetryableStated`.** The gateway answers
`503` for a permanently closed entitlement gate as well as for a transient
failure. `RetryableStated` is true only when the *server* said so. Building a
retry policy on the first field alone is how a client retries forever against
a gate that will never open.

## Timeouts and retries

Separate connect, request and stream timeouts, because a streamed turn is
legitimately long while a connect that takes as long is broken. Every call
takes a `context.Context`, which cancels in-flight work including a stream.

Retries use **full jitter** — uniform over `[0, capped exponential]`, not
`half + jitter`, which leaves every client waking in the same half of the
window. `Retry-After` is honoured and capped.

A **non-idempotent** request without an idempotency key is **not** replayed
on a transient failure unless the server itself said `retryable: true`: it
may already have been applied, and a silent duplicate is worse than a visible
error.

## Streaming chat

`/api/chat/stream` is NDJSON, not SSE, and it carries failures *inside* a
200: the status is sent before the first token exists.

```go
stream, err := client.Chat().Stream(ctx, "hello", "", "", "")
if err != nil {
    return err
}
defer stream.Close()

for {
    event, ok, err := stream.Next(ctx)
    if err != nil {
        return err          // in-stream error, out-of-order, or truncated
    }
    if !ok {
        break               // end of a COMPLETED turn
    }
    fmt.Print(event.Text())
}

if !stream.Completed() {
    // The connection stopped; the turn did not finish.
    fmt.Println("resume from", stream.LastEventID())
}
```

The event payload lives under `data` (`data.delta`, then `data.text`, then
`data.content`). The envelope is observed behaviour: the contract types this
operation as `application/x-ndjson` with no schema.

## Authentication

`FromEnv()` reads `EVENTIUM_API_KEY`, `EVENTIUM_BEARER_TOKEN` and
`EVENTIUM_BASE_URL`. Options applied afterwards win.

Four refusals, all from `New` before any request exists: a credential over
plaintext outside loopback; an API key *and* a bearer token together; a
credential in the URL's userinfo; and `Authorization` or `X-Api-Key` supplied
through `WithHeader`, which would bypass the first three.

`Cookie` is **not** refused — a session cookie against a development gateway
is legitimate. Every official SDK refuses the same two and no more.

`client.IsAuthenticated()` reports whether a credential is **configured**,
not whether it is **accepted**. `client.Me().VerifyCredential(ctx)` is the
cheap way to ask, and returns `false` only for a genuine 401.

## Logging and secrets

`WithLogger` takes a callback. **No header value is ever logged**, secret or
not — stronger than redacting known names, since a header this package has
never heard of still cannot leak. The URL is logged in full, so do not put a
secret in a query parameter.

## Examples

| Directory | Shows |
|---|---|
| [`examples/health`](examples/health) | The smallest complete program; no credential required |
| [`examples/apikeys`](examples/apikeys) | Reading a paged collection through `PageItems` |
| [`examples/chatstream`](examples/chatstream) | NDJSON streaming, and how a 200 can still be a failed turn |

```bash
go run ./examples/health
EVENTIUM_API_KEY=evk_... go run ./examples/chatstream "what can you do?"
```

## Development

```bash
go test ./...              # no network required
go vet ./...
gofmt -l .                 # must print nothing
```

The transport tests run a real `httptest` server and reach it through the
same `net/http` path used in production, because a stubbed `RoundTripper`
would test the stub.

## License

Apache-2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
