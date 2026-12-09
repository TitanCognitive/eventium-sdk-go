//go:build live

// Checks against the real gateway.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// Behind a build tag, exactly as `pytest -m live` and `npm run test:live`
// are. Run them with:
//
//	go test -tags=live -run TestLive -v ./...
//
// The checks that need no credential run anywhere. The ones that do SKIP
// when EVENTIUM_API_KEY is unset, and say so. A skip is the honest outcome
// for a check that could not run; asserting something weaker so the suite
// stays green would be a fabricated pass.

package eventium

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func liveContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), 45*time.Second)
}

func publicClient(t *testing.T) *Client {
	t.Helper()
	base := os.Getenv("EVENTIUM_BASE_URL")
	if base == "" {
		base = DefaultBaseURL
	}
	client, err := New(WithBaseURL(base))
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	return client
}

func authedClient(t *testing.T) *Client {
	t.Helper()
	key := os.Getenv("EVENTIUM_API_KEY")
	if key == "" {
		t.Skip("EVENTIUM_API_KEY is not set")
	}
	client, err := New(FromEnv(), WithAPIKey(key))
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	return client
}

func TestLiveHealthAnswersAndReportsOK(t *testing.T) {
	ctx, cancel := liveContext(t)
	defer cancel()

	health, err := publicClient(t).Health().Check(ctx)
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	if !HealthIsOK(health) {
		t.Errorf("the gateway reported unhealthy: %v", health)
	}
}

func TestLiveHealthDependenciesAnswer(t *testing.T) {
	ctx, cancel := liveContext(t)
	defer cancel()
	if _, err := publicClient(t).Health().Dependencies(ctx); err != nil {
		t.Fatalf("GET /api/health/deps: %v", err)
	}
}

func TestLivePublicConfigAnswers(t *testing.T) {
	ctx, cancel := liveContext(t)
	defer cancel()
	if _, err := publicClient(t).Platform().Config(ctx); err != nil {
		t.Fatalf("GET /api/public-config: %v", err)
	}
}

func TestLiveContractStillMatchesThePin(t *testing.T) {
	// Not a drift check -- check_drift.py does that properly. This asserts
	// the one thing a client must not get wrong: that the version it claims
	// to implement is the version being served.
	ctx, cancel := liveContext(t)
	defer cancel()

	live, err := publicClient(t).Do(ctx, NewRequest("GET", "/api/openapi.json"))
	if err != nil {
		t.Fatalf("GET /api/openapi.json: %v", err)
	}
	document, _ := live.(map[string]any)
	info, _ := document["info"].(map[string]any)
	served, _ := info["version"].(string)
	if served != ContractVersion() {
		t.Errorf("the gateway serves contract %q but this build pins %q",
			served, ContractVersion())
	}
}

func TestLiveUnauthenticatedCallIsATyped401(t *testing.T) {
	// The flat credential-layer dialect, live. This is the one the
	// documented envelope does not describe, and the reason a client that
	// understands only the documented shape reports every auth failure as
	// "unknown error".
	ctx, cancel := liveContext(t)
	defer cancel()

	_, err := publicClient(t).APIKeys().List(ctx)
	if err == nil {
		t.Fatal("an unauthenticated listing must fail")
	}
	apiErr, ok := AsAPIError(err)
	if !ok {
		t.Fatalf("expected an APIError, got %v", err)
	}
	if apiErr.StatusCode != 401 {
		t.Errorf("expected 401, got %d", apiErr.StatusCode)
	}
	if apiErr.Message == "" {
		t.Error("a 401 with no message means the dialect was not parsed")
	}
	if apiErr.Retryable {
		t.Error("a 401 must never be retryable")
	}
}

func TestLiveUnroutedPathIsTypedToo(t *testing.T) {
	// The framework's own {"code": 405, "message": ...} dialect.
	ctx, cancel := liveContext(t)
	defer cancel()

	_, err := publicClient(t).Do(ctx, NewRequest("GET", "/api/definitely-not-a-route-9f3a"))
	apiErr, ok := AsAPIError(err)
	if !ok {
		t.Fatalf("expected an APIError, got %v", err)
	}
	if apiErr.StatusCode < 400 || apiErr.StatusCode >= 500 {
		t.Errorf("expected a 4xx, got %d", apiErr.StatusCode)
	}
	if apiErr.Code == "" {
		t.Error("an error with no code was not normalised")
	}
}

func TestLiveRejectedCredentialIsNotEchoedBack(t *testing.T) {
	ctx, cancel := liveContext(t)
	defer cancel()

	client, err := New(WithBaseURL(DefaultBaseURL), WithAPIKey("evk_live_NOTAREALKEY_000111"))
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	_, err = client.APIKeys().List(ctx)
	if err == nil {
		t.Fatal("a fabricated key must be rejected")
	}
	if strings.Contains(err.Error(), "NOTAREALKEY") {
		t.Errorf("the rejected credential was echoed back: %v", err)
	}
}

func TestLiveVerifyCredentialDistinguishesABadKeyFromAnOutage(t *testing.T) {
	ctx, cancel := liveContext(t)
	defer cancel()

	client, err := New(WithBaseURL(DefaultBaseURL), WithAPIKey("evk_live_NOTAREALKEY_000111"))
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	// A genuine 401 is (false, nil). Anything else must be an error,
	// because "the gateway is down" and "your key is wrong" are different
	// answers.
	accepted, err := client.Me().VerifyCredential(ctx)
	if err != nil {
		t.Fatalf("expected (false, nil) for a 401, got error %v", err)
	}
	if accepted {
		t.Error("a fabricated key was accepted")
	}
}

func TestLiveScopesAreReadableWithACredential(t *testing.T) {
	client := authedClient(t)
	ctx, cancel := liveContext(t)
	defer cancel()

	scopes, err := client.Me().Scopes(ctx)
	if err != nil {
		t.Fatalf("GET /api/me/scopes: %v", err)
	}
	t.Logf("%d addressable scope(s)", len(scopes))
}

func TestLiveAPIKeysCollectionIsReadableWithACredential(t *testing.T) {
	// The live form of SDK-DEFECT-01. An empty result here is legitimate --
	// an account may genuinely have no keys -- so this asserts the call
	// succeeds, NOT that the collection is non-empty. Asserting non-empty
	// would fail honestly-empty accounts; asserting nothing would be the
	// defect all over again.
	client := authedClient(t)
	ctx, cancel := liveContext(t)
	defer cancel()

	keys, err := client.APIKeys().List(ctx)
	if err != nil {
		t.Fatalf("GET /api/api-keys: %v", err)
	}
	t.Logf("%d API key(s) visible", len(keys))
}
