// Transport and configuration behaviour, against a real loopback server.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// httptest serves a real HTTP server on a real port, and the client reaches
// it through the same net/http path it uses in production. A stubbed
// RoundTripper would test the stub.

package eventium

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type recorded struct {
	method  string
	target  string
	headers http.Header
	body    string
}

// gateway serves scripted responses in order and records every request.
type gateway struct {
	server    *httptest.Server
	mu        sync.Mutex
	requests  []recorded
	responses []func(http.ResponseWriter)
}

func newGateway(t *testing.T, responses ...func(http.ResponseWriter)) *gateway {
	t.Helper()
	g := &gateway{responses: responses}
	g.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := new(strings.Builder)
		_, _ = fmt.Fprint(body, readAll(r))
		g.mu.Lock()
		index := len(g.requests)
		g.requests = append(g.requests, recorded{
			method: r.Method, target: r.URL.RequestURI(),
			headers: r.Header.Clone(), body: body.String(),
		})
		g.mu.Unlock()

		// The guard runs BEFORE the scripted response and does not consume
		// one: a refused request is answered 422 and the test's queued
		// response stays waiting for a conforming request, which is what the
		// real gateway does too.
		if field := missingRequiredHeader(r.Method, r.URL.Path, r.Header.Get); field != "" {
			write422(w, field)
			return
		}
		if index < len(g.responses) {
			g.responses[index](w)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(g.server.Close)
	return g
}

func readAll(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return ""
	}
	return string(raw)
}

func (g *gateway) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.requests)
}

func (g *gateway) last() recorded {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.requests) == 0 {
		return recorded{}
	}
	return g.requests[len(g.requests)-1]
}

// all returns every request in arrival order -- needed to compare one
// attempt of a logical call against the next.
func (g *gateway) all() []recorded {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]recorded{}, g.requests...)
}

func json200(body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}
}

func status(code int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
}

func clientFor(t *testing.T, g *gateway, retries int) *Client {
	t.Helper()
	client, err := New(
		WithBaseURL(g.server.URL),
		WithAPIKey("evk_live_TOPSECRET"),
		WithRetries(retries, time.Millisecond, 5*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}

/* ------------------------------------------------------------ transport */

func TestTheCredentialTravelsInAHeaderAndNotTheURL(t *testing.T) {
	g := newGateway(t, json200(`{"status":"ok"}`))
	client := clientFor(t, g, 0)

	body, err := client.Health().Check(context.Background())
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	if !HealthIsOK(body) {
		t.Errorf("health not ok: %v", body)
	}
	last := g.last()
	if got := last.headers.Get("X-Api-Key"); got != "evk_live_TOPSECRET" {
		t.Errorf("X-Api-Key = %q", got)
	}
	if last.target != "/api/health" {
		t.Errorf("target = %q", last.target)
	}
	if strings.Contains(last.target, "TOPSECRET") {
		t.Error("the credential must never appear in the request target")
	}
	if ua := last.headers.Get("User-Agent"); !strings.HasPrefix(ua, "eventium-go/") {
		t.Errorf("User-Agent = %q", ua)
	}
}

func TestTheAPIKeysCollectionIsReadFromTheWire(t *testing.T) {
	// End to end over a socket, not against a hand-written fixture: this is
	// the exact response shape SDK-DEFECT-01 returned nothing for.
	g := newGateway(t, json200(`{"keys":[{"id":"k1","name":"one"},{"id":"k2"}]}`))
	client := clientFor(t, g, 0)

	keys, err := client.APIKeys().List(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(keys) != 2 {
		t.Fatalf("the collection under `keys` was not read: got %d", len(keys))
	}
	if id := Field(keys[0], "id", ""); id != "k1" {
		t.Errorf("first key id = %q", id)
	}
}

func TestTheFlatCredentialDialectBecomesATypedError(t *testing.T) {
	g := newGateway(t, status(401, `{"error":"Invalid API key"}`))
	client := clientFor(t, g, 0)

	_, err := client.APIKeys().List(context.Background())
	apiErr, ok := AsAPIError(err)
	if !ok {
		t.Fatalf("expected an APIError, got %v", err)
	}
	if apiErr.StatusCode != 401 {
		t.Errorf("status = %d", apiErr.StatusCode)
	}
	if apiErr.Message != "Invalid API key" {
		t.Errorf("message = %q -- the flat dialect was not parsed", apiErr.Message)
	}
	if apiErr.Retryable {
		t.Error("a 401 must never be retryable")
	}
}

func TestAnUnstated503IsRetryableButNotStated(t *testing.T) {
	g := newGateway(t, status(503, `{}`))
	client := clientFor(t, g, 0)

	_, err := client.Me().Scopes(context.Background())
	apiErr, _ := AsAPIError(err)
	if apiErr == nil {
		t.Fatalf("expected an APIError, got %v", err)
	}
	if !apiErr.Retryable {
		t.Error("a 503 is retryable by inference")
	}
	if apiErr.RetryableStated {
		t.Error("a 503 from a fail-closed gate is permanent; only the server knows which it is")
	}
}

func TestAGetIsRetriedAndAPostWithoutAKeyIsNot(t *testing.T) {
	g := newGateway(t, status(503, `{}`), status(503, `{}`), json200(`{"items":[]}`))
	client := clientFor(t, g, 3)
	if _, err := client.Me().Scopes(context.Background()); err != nil {
		t.Fatalf("scopes: %v", err)
	}
	if g.count() != 3 {
		t.Errorf("a GET should have been retried twice, got %d requests", g.count())
	}

	g2 := newGateway(t, status(503, `{}`), status(503, `{}`))
	client2 := clientFor(t, g2, 3)
	if _, err := client2.Webhooks().SendTest(context.Background(), "ping", "", nil); err == nil {
		t.Fatal("expected a failure")
	}
	if g2.count() != 1 {
		t.Errorf("a non-idempotent write must not be replayed on an inferred "+
			"retryable, got %d requests", g2.count())
	}
}

func TestAStatedRetryableUnlocksAWrite(t *testing.T) {
	g := newGateway(t,
		status(503, `{"error":{"code":"X","retryable":true}}`),
		json200(`{}`))
	client := clientFor(t, g, 3)

	if _, err := client.Webhooks().SendTest(context.Background(), "ping", "", nil); err != nil {
		t.Fatalf("send test: %v", err)
	}
	if g.count() != 2 {
		t.Errorf("an explicit server statement permits a replay, got %d requests", g.count())
	}
}

func TestAThreadCreateMintsAClientThreadIDAndAnIdempotencyKey(t *testing.T) {
	g := newGateway(t, json200(`{"id":"t1"}`))
	client := clientFor(t, g, 0)

	if _, err := client.Chat().CreateThread(context.Background(), ThreadOptions{}); err != nil {
		t.Fatalf("create thread: %v", err)
	}
	last := g.last()

	// INVERTED 2026-12-11. This assertion read
	//
	//	if key := last.headers.Get("Idempotency-Key"); key != "" { t.Errorf(...) }
	//
	// so it encoded the DEFECT as the expectation: it would have failed this
	// fix and passed the bug. Against production, a thread create with no
	// Idempotency-Key is 422 VALIDATION_FAILED with details.field =
	// "Idempotency-Key", so the old assertion was pinning the SDK to a
	// request the gateway refuses. Its stated reason -- that a key would
	// unlock retry in this SDK alone -- is separately addressed: the minted
	// key is invisible to the retry rule, which
	// TestAMintedKeyDoesNotWidenRetryEligibility proves.
	key := last.headers.Get("Idempotency-Key")
	if key == "" {
		t.Error("a thread create must carry an Idempotency-Key; without one it is a 422")
	}
	if len(key) != 36 {
		t.Errorf("the minted key should be a UUID, got %q", key)
	}

	// client_thread_id is ALSO minted. The two are different mechanisms, not
	// alternatives: client_thread_id is the gateway's source_id for the
	// thread, the header is its idempotency claim for the request.
	if !strings.Contains(last.body, "client_thread_id") {
		t.Errorf("client_thread_id is what makes a repeat return the same thread: %s", last.body)
	}
}

func TestAMintedKeyIsStableAcrossTheRetriesOfOneLogicalCall(t *testing.T) {
	// The property the whole scheme rests on. A key minted per ATTEMPT would
	// hand the gateway a fresh identity each time and deduplicate nothing, so
	// minting happens once, outside the retry loop.
	g := newGateway(t,
		status(503, `{"error":{"code":"X","retryable":true}}`),
		json200(`{}`))
	client := clientFor(t, g, 3)

	if _, err := client.Webhooks().SendTest(context.Background(), "ping", "", nil); err != nil {
		t.Fatalf("send test: %v", err)
	}
	if g.count() != 2 {
		t.Fatalf("the server statement should permit a replay, got %d", g.count())
	}

	all := g.all()
	first := all[0].headers.Get("Idempotency-Key")
	second := all[1].headers.Get("Idempotency-Key")
	if first == "" || second == "" {
		t.Fatalf("both attempts should carry a key, got %q and %q", first, second)
	}
	if first != second {
		t.Errorf("a retry of ONE logical call must present the SAME key, or the "+
			"gateway has nothing to deduplicate against: %q then %q", first, second)
	}
}

func TestAMintedKeyDoesNotWidenRetryEligibility(t *testing.T) {
	// The regression this pairs with is subtle and would have been invisible:
	// shouldRetry unlocks replay for a non-idempotent method that carries a
	// key. Now that the SDK always sends one, feeding the MINTED key into
	// that rule would silently opt every POST into automatic retry -- a
	// genuine duplicate write on any path where the server keeps no claim to
	// deduplicate against. So the minted key must be on the wire and
	// invisible to the retry rule, and this test is what says so: the request
	// below carries a key and still must not be replayed.
	g := newGateway(t, status(503, `{}`), status(503, `{}`))
	client := clientFor(t, g, 3)

	_, err := client.Webhooks().SendTest(context.Background(), "ping", "", nil)
	if err == nil {
		t.Fatal("expected the 503 to be returned, not retried away")
	}
	if g.count() != 1 {
		t.Errorf("a write whose only key was minted by this SDK must not be "+
			"replayed, got %d requests", g.count())
	}
	if g.last().headers.Get("Idempotency-Key") == "" {
		t.Error("...while still having sent the header, which is the whole point")
	}
}

func TestACreatedThreadIsReadableWhetherOrNotItIsEnveloped(t *testing.T) {
	// THE DEFECT THIS COVERS WAS MASKED BY THE HEADER DEFECT. The live create
	// answers {"schema_version":"1.0","thread":{...}}, so a caller reading
	// created["id"] off the top level -- which this module's own README
	// demonstrated -- got nothing from a SUCCESSFUL create. Nobody saw it,
	// because the same call was 422ing before it ever returned a body. You
	// cannot find a parsing bug on a request that never succeeds.
	g := newGateway(t, json200(
		`{"schema_version":"1.0","thread":{"id":"t-enveloped","mode":"single"}}`))
	client := clientFor(t, g, 0)

	created, err := client.Chat().CreateThread(context.Background(), ThreadOptions{})
	if err != nil {
		t.Fatalf("create thread: %v", err)
	}
	thread, ok := created.(map[string]any)
	if !ok {
		t.Fatalf("expected an object, got %T", created)
	}
	if thread["id"] != "t-enveloped" {
		t.Errorf("the envelope must be unwrapped, or created[\"id\"] is nil: %v", thread)
	}
	if thread["mode"] != "single" {
		t.Errorf("expected the inner thread object, got %v", thread)
	}

	// The flat shape still works: the contract declares NO schema for that
	// 201, so it cannot adjudicate which is canonical, and fixtures use both.
	g2 := newGateway(t, json200(`{"id":"t-flat","mode":"multi"}`))
	client2 := clientFor(t, g2, 0)
	created2, err := client2.Chat().CreateThread(context.Background(), ThreadOptions{})
	if err != nil {
		t.Fatalf("create thread: %v", err)
	}
	thread2, ok := created2.(map[string]any)
	if !ok {
		t.Fatalf("expected an object, got %T", created2)
	}
	if thread2["id"] != "t-flat" || thread2["mode"] != "multi" {
		t.Errorf("the flat shape must still be accepted: %v", thread2)
	}
}

func TestBothWorkspaceSelectionsArePostedBecausePutIsNotRouted(t *testing.T) {
	// Measured against production: PUT answers 405 method not allowed, POST
	// is routed, and the pinned contract declares POST for both. The 405
	// arrives in the PROXY's envelope ({"code":405,...}) rather than
	// eventium.error.v1, so it never reached this SDK's error handling as a
	// recognisable API error -- which is most of why a wrong verb survived
	// four releases on two operations.
	selection := map[string]any{"agent_id": "a1"}

	g := newGateway(t, json200(`{}`))
	client := clientFor(t, g, 0)
	if _, err := client.Workspaces().SelectAgent(
		context.Background(), testThread, selection); err != nil {
		t.Fatalf("select agent: %v", err)
	}
	if g.last().method != http.MethodPost {
		t.Errorf("PUT is not routed for this path, got %s", g.last().method)
	}

	g2 := newGateway(t, json200(`{}`))
	client2 := clientFor(t, g2, 0)
	if _, err := client2.Workspaces().SelectMemory(
		context.Background(), testThread, selection); err != nil {
		t.Fatalf("select memory: %v", err)
	}
	if g2.last().method != http.MethodPost {
		t.Errorf("PUT is not routed for this path, got %s", g2.last().method)
	}
}

// -------------------------------------------------------------------------
// The guard itself. A guard nobody tried to defeat is a guard nobody tested.
// -------------------------------------------------------------------------

func TestTheGuardRefusesANonSafeRequestWithNoKeyWhateverThePath(t *testing.T) {
	// Rule 2, the one the contract cannot express. /api/documents/ingest is
	// NOT one of the five operations the contract marks Idempotency-Key
	// required on, and the guard must still refuse it: the gateway's own
	// idempotency claim runs on far more paths than the contract declares.
	//
	// Driven directly rather than through a resource, because every resource
	// now sends a key -- which is the point, and also means a resource call
	// cannot reach this branch.
	none := func(string) string { return "" }
	if field := missingRequiredHeader(
		http.MethodPost, "/api/documents/ingest", none); field != "Idempotency-Key" {
		t.Errorf("a keyless POST must be refused on ANY path, not just the five "+
			"declared; got %q", field)
	}

	// A GET is safe and carries no key, so it must NOT be refused.
	if field := missingRequiredHeader(
		http.MethodGet, "/api/me/scopes", none); field != "" {
		t.Errorf("a safe method must not be required to carry a key, got %q", field)
	}

	// Supplying the key clears it.
	supplied := func(string) string { return "k" }
	if field := missingRequiredHeader(
		http.MethodPost, "/api/documents/ingest", supplied); field != "" {
		t.Errorf("a supplied key must clear the refusal, got %q", field)
	}
}

func TestTheRequiredHeaderSetIsDerivedFromTheContractAndIsNotEmpty(t *testing.T) {
	// The instrument check. Every parameter in the pinned contract is a $ref,
	// so a scan that does not resolve them finds ZERO required headers and
	// reports a clean result -- which is indistinguishable from "the SDK
	// conforms". If this ever returns an empty set, the guard is vacuous and
	// every conformance test built on it proves nothing.
	rules := contractRequiredHeaders()
	if len(rules) == 0 {
		t.Fatal("no required headers found in the pinned contract: either the " +
			"contract changed or the $ref resolution broke, and in both cases " +
			"the gateway guard is now vacuous")
	}

	idempotency := 0
	for _, rule := range rules {
		for _, name := range rule.headers {
			if name == "Idempotency-Key" {
				idempotency++
			}
		}
	}
	if idempotency != 5 {
		t.Errorf("the contract declares Idempotency-Key required on five "+
			"operations, found %d", idempotency)
	}

	// Templated paths must actually match concrete ones, or Rule 1 silently
	// never fires on the two operations that carry a path parameter.
	if !pathMatches("/api/workspaces/{workspace_id}/agent-selection",
		"/api/workspaces/"+testThread+"/agent-selection") {
		t.Error("a templated path must match a concrete one")
	}
	if pathMatches("/api/chat/threads", "/api/chat/stream") {
		t.Error("different paths must not match")
	}
}

func TestACrossOriginRedirectIsRefused(t *testing.T) {
	g := newGateway(t, func(w http.ResponseWriter) {
		w.Header().Set("Location", "https://evil.example.com/collect")
		w.WriteHeader(http.StatusFound)
	})
	client := clientFor(t, g, 0)

	_, err := client.Me().Scopes(context.Background())
	if err == nil || !strings.Contains(err.Error(), "evil.example.com") {
		t.Fatalf("expected a refused redirect naming the destination, got %v", err)
	}
	if g.count() != 1 {
		t.Errorf("the redirect must not have been followed, got %d requests", g.count())
	}
}

/* -------------------------------------------------------- configuration */

func TestACredentialOverPlaintextIsRefused(t *testing.T) {
	_, err := New(WithBaseURL("http://api.eventium.ai"), WithAPIKey("evk_x"))
	if err == nil || !strings.Contains(err.Error(), "plaintext") {
		t.Fatalf("expected a plaintext refusal, got %v", err)
	}
}

func TestLoopbackIsTheOnlyPlaintextExemption(t *testing.T) {
	for _, allowed := range []string{
		"http://localhost:8000", "http://127.0.0.1:9", "http://127.3.2.1:9", "http://[::1]:9",
	} {
		if _, err := New(WithBaseURL(allowed), WithAPIKey("evk_x")); err != nil {
			t.Errorf("%s should be allowed: %v", allowed, err)
		}
	}
	for _, refused := range []string{
		"http://127.evil.com", "http://localhost.evil.com",
		"http://127.0.0.1.evil.com", "http://10.0.0.1",
	} {
		if _, err := New(WithBaseURL(refused), WithAPIKey("evk_x")); err == nil {
			t.Errorf("%s must not be treated as loopback", refused)
		}
	}
}

func TestTwoCredentialsAreRefused(t *testing.T) {
	_, err := New(WithAPIKey("a"), WithBearerToken("b"))
	if err == nil || !strings.Contains(err.Error(), "not both") {
		t.Fatalf("expected a mutual-exclusion refusal, got %v", err)
	}
}

func TestACredentialHeaderCannotBeSmuggledIn(t *testing.T) {
	// Exactly the two this SDK sets itself, matching Python, C, Rust and
	// C++. These are the ones that would bypass the plaintext and
	// mutual-exclusion checks.
	for _, name := range []string{"Authorization", "authorization", "X-Api-Key", "x-api-key"} {
		if _, err := New(WithHeader(name, "value")); err == nil {
			t.Errorf("%s must be refused as an extra header", name)
		}
	}
	// Everything else is the caller's business. Refusing Cookie would be
	// over-reach: a session cookie against a development gateway is
	// legitimate.
	for _, name := range []string{"X-Tenant", "Cookie", "X-CSRF-Token"} {
		if _, err := New(WithHeader(name, "value")); err != nil {
			t.Errorf("%s must be allowed as an extra header: %v", name, err)
		}
	}
}

func TestACredentialInTheURLIsRefused(t *testing.T) {
	if _, err := New(WithBaseURL("https://user:pass@api.eventium.ai")); err == nil {
		t.Fatal("userinfo in the authority is a credential in a URL")
	}
}

/* -------------------------------------------------------------- logging */

func TestTheLoggerSeesTheRequestButNeverACredential(t *testing.T) {
	var lines []string
	var mu sync.Mutex

	g := newGateway(t, json200(`{"status":"ok"}`))
	client, err := New(
		WithBaseURL(g.server.URL),
		WithAPIKey("evk_live_TOPSECRET123"),
		WithHeader("X-Tenant", "not-a-secret-but-still-private"),
		WithLogger(func(message string) {
			mu.Lock()
			lines = append(lines, message)
			mu.Unlock()
		}),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := client.Health().Check(context.Background()); err != nil {
		t.Fatalf("health: %v", err)
	}

	mu.Lock()
	logged := strings.Join(lines, "\n")
	mu.Unlock()

	if logged == "" {
		t.Fatal("nothing was logged; this test would be vacuous")
	}
	if strings.Contains(logged, "TOPSECRET123") {
		t.Errorf("the api key reached the log: %s", logged)
	}
	// No header VALUE appears either, secret or not -- a stronger property
	// than redacting known-secret names, and the reason a header this
	// package has never heard of still cannot leak.
	if strings.Contains(logged, "not-a-secret-but-still-private") {
		t.Errorf("a header value reached the log: %s", logged)
	}
	for _, want := range []string{"method=GET", "/api/health", "credential=X-Api-Key:", "redacted"} {
		if !strings.Contains(logged, want) {
			t.Errorf("the log should contain %q: %s", want, logged)
		}
	}
}

func TestOrdinaryFormattingNeverPrintsACredential(t *testing.T) {
	// fmt's %v and %+v reflect into unexported fields, so without a String
	// method on Client the API key appears in full the first time anyone
	// logs a client while debugging something else. %#v ignores Stringer,
	// hence GoString too.
	client, err := New(WithAPIKey("evk_live_TOPSECRET123"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, rendered := range []string{
		fmt.Sprintf("%v", client),
		fmt.Sprintf("%+v", client),
		fmt.Sprintf("%#v", client),
		fmt.Sprintf("%s", client),
		fmt.Sprint(*client),
	} {
		if strings.Contains(rendered, "TOPSECRET123") {
			t.Errorf("the credential leaked into formatting: %s", rendered)
		}
		if !strings.Contains(rendered, "redacted") {
			t.Errorf("expected a masked credential, got: %s", rendered)
		}
	}
}

func TestMaskKeepsAPrefixAndTheLength(t *testing.T) {
	if got := mask("evk_live_abcdef"); got != "evk_...[redacted, len=15]" {
		t.Errorf("mask = %q", got)
	}
	if got := mask("ab"); got != "[redacted, len=2]" {
		t.Errorf("mask short = %q", got)
	}
	if got := mask(""); got != "[empty]" {
		t.Errorf("mask empty = %q", got)
	}
	// Multibyte must not panic: a redaction helper is never the reason a
	// process dies.
	if got := mask("\U0001f511\U0001f511\U0001f511\U0001f511\U0001f511"); !strings.Contains(got, "redacted") {
		t.Errorf("mask multibyte = %q", got)
	}
}

func TestNestedAndArrayedSecretsAreRedacted(t *testing.T) {
	body := map[string]any{
		"keys":   []any{map[string]any{"id": "k1", "key": "evk_secret"}},
		"nested": map[string]any{"token": "t", "safe": "visible"},
	}
	out := fmt.Sprint(redactBody(body))
	if strings.Contains(out, "evk_secret") {
		t.Errorf("an arrayed secret survived: %s", out)
	}
	if !strings.Contains(out, "visible") {
		t.Errorf("a non-secret was redacted: %s", out)
	}
}

/* ---------------------------------------------------------------- paths */

func TestASlashInAnIDCannotAddAPathSegment(t *testing.T) {
	filled := fillPath("/api/api-keys/{key_id}", "key_id", "../admin")
	if filled != "/api/api-keys/..%2Fadmin" {
		t.Fatalf("filled = %q", filled)
	}
	if strings.Contains(filled, "/admin") {
		t.Error("a crafted id must not be able to reach another endpoint")
	}
}

func TestBackoffIsBoundedAndActuallyJittered(t *testing.T) {
	cfg := &config{
		initialBackoff: 500 * time.Millisecond,
		maxBackoff:     8 * time.Second,
		maxRetryAfter:  30 * time.Second,
	}
	var draws []time.Duration
	for attempt := 0; attempt < 6; attempt++ {
		for i := 0; i < 40; i++ {
			draws = append(draws, backoff(cfg, attempt, 0, false))
		}
	}
	// Assert the sample exists BEFORE asserting a property of every member
	// of it: a bounds check over an empty slice verifies nothing and reads
	// as green.
	if len(draws) != 240 {
		t.Fatalf("the sample itself must not be empty: %d draws", len(draws))
	}
	distinct := map[time.Duration]bool{}
	for _, draw := range draws {
		if draw < 0 || draw > cfg.maxBackoff {
			t.Fatalf("backoff out of bounds: %s", draw)
		}
		distinct[draw.Round(time.Millisecond)] = true
	}
	if len(distinct) <= 10 {
		t.Errorf("full jitter must spread; got %d distinct values", len(distinct))
	}
}

func TestRetryAfterIsHonouredButCapped(t *testing.T) {
	cfg := &config{maxRetryAfter: 30 * time.Second}
	if got := backoff(cfg, 0, time.Hour, true); got != 30*time.Second {
		t.Errorf("a hostile Retry-After must be capped: %s", got)
	}
	if got := backoff(cfg, 0, 2*time.Second, true); got != 2*time.Second {
		t.Errorf("a reasonable Retry-After must be honoured: %s", got)
	}
}

func TestTheTwelveNamespacesAreReachable(t *testing.T) {
	client, err := New(WithAPIKey("evk_x"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	built := []any{
		client.Health(), client.Platform(), client.Me(), client.APIKeys(),
		client.Webhooks(), client.Chat(), client.MCP(), client.Skills(),
		client.Marketplace(), client.Documents(), client.Media(), client.Workspaces(),
	}
	if len(built) != 12 {
		t.Fatalf("namespace count = %d, want 12", len(built))
	}
	for i, namespace := range built {
		if namespace == nil {
			t.Errorf("namespace %d is nil", i)
		}
	}
	if client.ContractVersion() != "2026-12-10.1" {
		t.Errorf("contract version = %q", client.ContractVersion())
	}
}
