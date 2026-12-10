// Resolving the collection out of a page response.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// The gateway does not use one property name for every collection. Which
// name a given operation uses is part of the contract, and a client that
// hardcodes one is correct for one endpoint and silently empty for the rest.

package eventium

// CollectionKeys are the keys the gateway has used for a page's collection,
// in precedence order.
//
// New keys are APPENDED, never inserted: precedence is observable behaviour
// for a response carrying two of them, so inserting one would silently
// change which collection an existing caller receives.
//
// "keys" was missing from this list in all four official SDKs until
// 2026-11-12 (SDK-DEFECT-01), which made the API-keys listing return an
// empty collection from a perfectly good response -- indistinguishable from
// an account with no keys. The guard against a repeat is not vigilance but
// TestEveryContractCollectionKeyIsRecognised, which derives the required set
// from the pinned contract instead of trusting this list to be complete.
var CollectionKeys = []string{
	"items", "data", "results", "threads", "scopes", "tools",
	"skills", "endpoints", "deliveries", "events", "listings", "keys",
	// api_key_scopes/models added 2026-12-02 with the 37/42 re-pin; appended, never inserted.
	"api_key_scopes", "models",
	// access_overlays/privileged_grants: GET /api/me/capabilities returns the
	// CapabilityDocumentV1 with both as arrays (2026-12-09.3 re-pin). Derived by
	// TestEveryContractCollectionKeyIsRecognised; appended, never inserted.
	"access_overlays", "privileged_grants",
}

// PageItems returns the collection inside a page response, or nil.
//
// A bare array is a collection. An object is searched for the first
// recognised key whose value is AN ARRAY -- the value check matters because
// "keys" is an ordinary English word and some other response may use it for
// a scalar or an object, which is not a page.
func PageItems(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case map[string]any:
		for _, key := range CollectionKeys {
			if items, ok := typed[key].([]any); ok {
				return items
			}
		}
	}
	return nil
}

// NextCursor returns the opaque cursor for the next page, if there is one.
func NextCursor(value any) string {
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"next_cursor", "nextCursor", "cursor", "next"} {
		if cursor, ok := object[key].(string); ok && cursor != "" {
			return cursor
		}
	}
	return ""
}

// Field reads a string field from a decoded object, or returns fallback.
func Field(value any, name, fallback string) string {
	object, ok := value.(map[string]any)
	if !ok {
		return fallback
	}
	text, ok := object[name].(string)
	if !ok {
		return fallback
	}
	return text
}

// HealthIsOK reports whether the gateway said it was healthy.
//
// /api/health has answered both {"status":"ok"} and {"ok":true} across
// releases, so both are accepted and anything else reads as not healthy
// rather than being guessed at.
func HealthIsOK(value any) bool {
	object, ok := value.(map[string]any)
	if !ok {
		return false
	}
	if healthy, ok := object["ok"].(bool); ok && healthy {
		return true
	}
	status, _ := object["status"].(string)
	return status == "ok" || status == "healthy"
}
