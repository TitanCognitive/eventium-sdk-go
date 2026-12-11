// Every gateway path this SDK calls, named once.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// TestEveryPathIsPublished asserts each one is in the pinned document, so a
// typo or an operation that was never published cannot reach a release.
// TestPathTableMatchesPythonSDK asserts this table has not diverged from the
// Python SDK's, which is the cross-language check the behaviour contract
// asks for.
//
// There is deliberately NO /projects entry: the published contract has no
// projects collection. Addressable workspace, project and channel contexts
// come back from /api/me/scopes.

package eventium

import (
	"fmt"
	"strings"
)

// Paths maps an operation name to its gateway path. Entries containing a
// {placeholder} are filled in by fillPath.
var Paths = map[string]string{
	"health":                     "/api/health",
	"health_deps":                "/api/health/deps",
	"public_config":              "/api/public-config",
	"auth_session":               "/api/auth/session",
	"auth_logout":                "/api/auth/logout",
	"me_scopes":                  "/api/me/scopes",
	"me_capabilities":            "/api/me/capabilities",
	"api_keys":                   "/api/api-keys",
	"api_key_item":               "/api/api-keys/{key_id}",
	"chat_threads":               "/api/chat/threads",
	"chat_stream":                "/api/chat/stream",
	"webhook_events":             "/api/webhooks/events",
	"webhook_endpoints":          "/api/webhooks/endpoints",
	"webhook_endpoint_item":      "/api/webhooks/endpoints/{endpoint_id}",
	"webhook_deliveries":         "/api/webhooks/deliveries",
	"webhook_test":               "/api/webhooks/test",
	"mcp_tools":                  "/api/mcp/tools",
	"mcp_tools_install":          "/api/mcp/tools/install",
	"mcp_tools_invoke":           "/api/mcp/tools/invoke",
	"skills":                     "/api/skills",
	"skills_install":             "/api/skills/install",
	"marketplace_listings":       "/api/marketplace/listings",
	"marketplace_install":        "/api/marketplace/listings/{listing_id}/install",
	"documents_ingest":           "/api/documents/ingest",
	"media_uploads_init":         "/api/media/uploads/init",
	"workspace_agent_selection":  "/api/workspaces/{workspace_id}/agent-selection",
	"workspace_memory_selection": "/api/workspaces/{workspace_id}/memory-selection",
	"dev_agent_models":           "/api/dev/agent/models",
	"dev_agent_turn":             "/api/dev/agent/turn",
	"developer_mcp_test_catalog": "/api/developer/mcp-test/catalog",
}

// pathFor returns the path registered under name.
//
// It panics if the name is unknown. Every call site is a literal in this
// package, so a miss is a programming error here and not something a caller
// can cause.
func pathFor(name string) string {
	path, ok := Paths[name]
	if !ok {
		panic(fmt.Sprintf("eventium: unknown path name %q", name))
	}
	return path
}

// fillPath substitutes one {placeholder}, percent-encoding the value.
func fillPath(template, placeholder, value string) string {
	return strings.ReplaceAll(template, "{"+placeholder+"}", percentEncode(value))
}

// percentEncode encodes a path segment.
//
// Everything outside RFC 3986's unreserved set is encoded, "/" included: an
// identifier containing a slash must not be able to add a path segment,
// which is how a crafted id reaches an endpoint the caller never addressed.
// net/url's PathEscape leaves several of those characters alone, so this is
// written out rather than delegated.
func percentEncode(value string) string {
	var out strings.Builder
	for _, b := range []byte(value) {
		switch {
		case b >= 'A' && b <= 'Z', b >= 'a' && b <= 'z', b >= '0' && b <= '9',
			b == '-', b == '.', b == '_', b == '~':
			out.WriteByte(b)
		default:
			fmt.Fprintf(&out, "%%%02X", b)
		}
	}
	return out.String()
}
