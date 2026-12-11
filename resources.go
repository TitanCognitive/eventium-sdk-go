// The twelve namespaces, one method per published operation.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// Operations the platform implements but does not publish are ABSENT. That
// is a boundary, not an omission: an undocumented route carries no
// compatibility guarantee, and a client that called one would break its
// users on a deployment they could not see.
//
// There is no Projects namespace, because the published contract has no
// projects collection. Me.Scopes is the discovery operation.

package eventium

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

func requireText(value, name string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("eventium: %s must not be empty", name)
	}
	return nil
}

func requireUUID(value, name string) error {
	if err := requireText(value, name); err != nil {
		return err
	}
	parts := strings.Split(value, "-")
	want := []int{8, 4, 4, 4, 12}
	if len(parts) != len(want) {
		return fmt.Errorf("eventium: %s must be a UUID, got %q", name, value)
	}
	for i, part := range parts {
		if len(part) != want[i] {
			return fmt.Errorf("eventium: %s must be a UUID, got %q", name, value)
		}
		for _, r := range part {
			isHex := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
			if !isHex {
				return fmt.Errorf("eventium: %s must be a UUID, got %q", name, value)
			}
		}
	}
	return nil
}

// newUUIDv4 mints a UUIDv4 from the OS entropy source.
//
// Not a uuid dependency: one function is not worth a module in a library
// other people's builds must fetch.
func newUUIDv4() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", fmt.Errorf("eventium: no entropy source for a generated id: %w", err)
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40 // version 4
	bytes[8] = (bytes[8] & 0x3f) | 0x80 // variant 1
	hexed := hex.EncodeToString(bytes[:])
	return hexed[0:8] + "-" + hexed[8:12] + "-" + hexed[12:16] + "-" +
		hexed[16:20] + "-" + hexed[20:32], nil
}

// newClientThreadID mints a client-side thread id, the gateway's source_id.
func newClientThreadID() (string, error) { return newUUIDv4() }

// NewClientRequestID mints a client_request_id for one streamed turn.
//
// This is the turn's DURABLE EXECUTION IDENTITY, not a trace id. The gateway
// uses it to decide whether an arriving request is a new turn or a reconnect
// to one already running, so a reconnect carrying an unknown value makes the
// server dispatch a SECOND execution rather than re-attaching to the first --
// a silent duplicate run, billed and answered twice, rather than a visible
// error.
//
// Stream mints one when you pass an empty string, which is correct for a turn
// you will not resume. This is exported because resuming requires re-sending
// the SAME value, so a caller who intends to reconnect must be able to mint
// one and keep it.
func NewClientRequestID() (string, error) { return newUUIDv4() }

// unwrapThread unwraps the envelope POST /api/chat/threads returns.
//
// Measured on the live gateway, the create answers
// {"schema_version": "1.0", "thread": {...}}, while GET /api/chat/threads
// yields bare thread objects inside `items`. A caller reading created["id"]
// off the top level -- which is what this module's own README demonstrated --
// got nothing from a SUCCESSFUL create.
//
// This defect was MASKED by the missing Idempotency-Key: the same call 422'd,
// so the response path was never reached. You cannot find a parsing bug on a
// request that never succeeds, which is why fixing the header revealed it.
//
// Both shapes are accepted rather than the enveloped one alone: the contract
// declares NO schema for that 201, so it cannot adjudicate which is
// canonical, and several fixtures return the thread flat.
func unwrapThread(payload any) any {
	outer, ok := payload.(map[string]any)
	if !ok {
		return payload
	}
	if inner, ok := outer["thread"].(map[string]any); ok {
		return inner
	}
	return payload
}

type namespace struct{ client *Client }

// Health covers liveness and dependency status. No credential required.
type Health namespace

// Platform covers public configuration. No credential required.
type Platform namespace

// Me covers identity, scopes and capabilities.
type Me namespace

// APIKeys covers developer API keys.
type APIKeys namespace

// Webhooks covers endpoints, event types and deliveries.
type Webhooks namespace

// Chat covers threads and streamed turns.
type Chat namespace

// MCP covers MCP tools.
type MCP namespace

// Skills covers installable skills.
type Skills namespace

// Marketplace covers listings and installation.
type Marketplace namespace

// Documents covers document ingestion.
type Documents namespace

// Media covers media uploads.
type Media namespace

// Workspaces covers per-workspace agent and memory selection.
type Workspaces namespace

// Health returns the health namespace.
func (c *Client) Health() *Health { return &Health{client: c} }

// Platform returns the platform namespace.
func (c *Client) Platform() *Platform { return &Platform{client: c} }

// Me returns the identity namespace.
func (c *Client) Me() *Me { return &Me{client: c} }

// APIKeys returns the API-keys namespace.
func (c *Client) APIKeys() *APIKeys { return &APIKeys{client: c} }

// Webhooks returns the webhooks namespace.
func (c *Client) Webhooks() *Webhooks { return &Webhooks{client: c} }

// Chat returns the chat namespace.
func (c *Client) Chat() *Chat { return &Chat{client: c} }

// MCP returns the MCP namespace.
func (c *Client) MCP() *MCP { return &MCP{client: c} }

// Skills returns the skills namespace.
func (c *Client) Skills() *Skills { return &Skills{client: c} }

// Marketplace returns the marketplace namespace.
func (c *Client) Marketplace() *Marketplace { return &Marketplace{client: c} }

// Documents returns the documents namespace.
func (c *Client) Documents() *Documents { return &Documents{client: c} }

// Media returns the media namespace.
func (c *Client) Media() *Media { return &Media{client: c} }

// Workspaces returns the workspaces namespace.
func (c *Client) Workspaces() *Workspaces { return &Workspaces{client: c} }

/* ----------------------------------------------------------- operations */

// Check calls GET /api/health.
func (n *Health) Check(ctx context.Context) (any, error) {
	return n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("health")))
}

// Dependencies calls GET /api/health/deps.
func (n *Health) Dependencies(ctx context.Context) (any, error) {
	return n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("health_deps")))
}

// Config calls GET /api/public-config.
func (n *Platform) Config(ctx context.Context) (any, error) {
	return n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("public_config")))
}

// Scopes calls GET /api/me/scopes -- the contexts this credential can
// address. This is the project-discovery operation.
func (n *Me) Scopes(ctx context.Context) ([]any, error) {
	body, err := n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("me_scopes")))
	if err != nil {
		return nil, err
	}
	return PageItems(body), nil
}

// Capabilities calls GET /api/me/capabilities. workspaceID may be empty.
//
// It answers 404 for a scope the credential does not own, and 503 when the
// entitlement authority is unreachable -- it fails closed, so do NOT read a
// 503 as "no access".
func (n *Me) Capabilities(ctx context.Context, workspaceID string) (any, error) {
	if workspaceID != "" {
		if err := requireUUID(workspaceID, "workspaceID"); err != nil {
			return nil, err
		}
	}
	request := NewRequest(http.MethodGet, pathFor("me_capabilities")).
		WithQuery("workspace_id", workspaceID)
	return n.client.Do(ctx, request)
}

// VerifyCredential confirms the configured credential is accepted, cheaply.
//
// It returns false only for a genuine 401. Any other failure is an error,
// because "the gateway is down" and "your key is wrong" are different
// answers, and collapsing them is how a service tells someone to rotate a
// key that was fine.
func (n *Me) VerifyCredential(ctx context.Context) (bool, error) {
	_, err := n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("me_scopes")))
	if err == nil {
		return true, nil
	}
	if apiErr, ok := AsAPIError(err); ok && apiErr.StatusCode == http.StatusUnauthorized {
		return false, nil
	}
	return false, err
}

// Allows reports whether a capability document grants the named capability.
func (n *Me) Allows(document any, capability string) bool {
	object, ok := document.(map[string]any)
	if !ok {
		return false
	}
	for _, granted := range PageItems(object["capabilities"]) {
		if name, ok := granted.(string); ok && name == capability {
			return true
		}
	}
	return false
}

// List calls GET /api/api-keys.
//
// The collection is read through PageItems rather than by naming "keys"
// here. Reaching past that abstraction is how SDK-DEFECT-01 happened.
func (n *APIKeys) List(ctx context.Context) ([]any, error) {
	body, err := n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("api_keys")))
	if err != nil {
		return nil, err
	}
	return PageItems(body), nil
}

// Create calls POST /api/api-keys.
//
// The response carries the secret ONCE and never again. Store it before
// discarding the value, and do not log the whole response.
func (n *APIKeys) Create(ctx context.Context, name string, scopes []string) (any, error) {
	if err := requireText(name, "name"); err != nil {
		return nil, err
	}
	body := map[string]any{"name": name}
	if len(scopes) > 0 {
		body["scopes"] = scopes
	}
	return n.client.Do(ctx, NewRequest(http.MethodPost, pathFor("api_keys")).WithBody(body))
}

// Delete calls DELETE /api/api-keys/{key_id}.
func (n *APIKeys) Delete(ctx context.Context, keyID string) (any, error) {
	if err := requireText(keyID, "keyID"); err != nil {
		return nil, err
	}
	path := fillPath(pathFor("api_key_item"), "key_id", keyID)
	return n.client.Do(ctx, NewRequest(http.MethodDelete, path))
}

// EventTypes calls GET /api/webhooks/events.
func (n *Webhooks) EventTypes(ctx context.Context) ([]any, error) {
	body, err := n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("webhook_events")))
	if err != nil {
		return nil, err
	}
	return PageItems(body), nil
}

// ListEndpoints calls GET /api/webhooks/endpoints.
func (n *Webhooks) ListEndpoints(ctx context.Context) ([]any, error) {
	body, err := n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("webhook_endpoints")))
	if err != nil {
		return nil, err
	}
	return PageItems(body), nil
}

// CreateEndpoint calls POST /api/webhooks/endpoints.
func (n *Webhooks) CreateEndpoint(ctx context.Context, url string, events []string,
	description string) (any, error) {
	if err := requireText(url, "url"); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(url, "https://") {
		return nil, errors.New(
			"eventium: a webhook destination must be https://: the gateway posts " +
				"signed payloads to it")
	}
	body := map[string]any{"url": url, "events": events}
	if description != "" {
		body["description"] = description
	}
	return n.client.Do(ctx,
		NewRequest(http.MethodPost, pathFor("webhook_endpoints")).WithBody(body))
}

// UpdateEndpoint calls PATCH /api/webhooks/endpoints/{endpoint_id}. Omitted
// fields are left unchanged.
func (n *Webhooks) UpdateEndpoint(ctx context.Context, endpointID string,
	patch map[string]any) (any, error) {
	if err := requireText(endpointID, "endpointID"); err != nil {
		return nil, err
	}
	path := fillPath(pathFor("webhook_endpoint_item"), "endpoint_id", endpointID)
	return n.client.Do(ctx, NewRequest(http.MethodPatch, path).WithBody(patch))
}

// DeleteEndpoint calls DELETE /api/webhooks/endpoints/{endpoint_id}.
//
// hard requests permanent removal; false deactivates and is reversible.
func (n *Webhooks) DeleteEndpoint(ctx context.Context, endpointID string, hard bool) (any, error) {
	if err := requireText(endpointID, "endpointID"); err != nil {
		return nil, err
	}
	path := fillPath(pathFor("webhook_endpoint_item"), "endpoint_id", endpointID)
	request := NewRequest(http.MethodDelete, path)
	if hard {
		request = request.WithQuery("hard", "true")
	}
	return n.client.Do(ctx, request)
}

// Deliveries calls GET /api/webhooks/deliveries. A limit of 0 or less omits
// the parameter.
func (n *Webhooks) Deliveries(ctx context.Context, limit int) ([]any, error) {
	request := NewRequest(http.MethodGet, pathFor("webhook_deliveries"))
	if limit > 0 {
		request = request.WithQuery("limit", strconv.Itoa(limit))
	}
	body, err := n.client.Do(ctx, request)
	if err != nil {
		return nil, err
	}
	return PageItems(body), nil
}

// SendTest calls POST /api/webhooks/test. Every argument may be empty.
func (n *Webhooks) SendTest(ctx context.Context, eventType, endpointID string,
	data map[string]any) (any, error) {
	body := map[string]any{}
	if eventType != "" {
		body["event_type"] = eventType
	}
	if endpointID != "" {
		body["endpoint_id"] = endpointID
	}
	if data != nil {
		body["data"] = data
	}
	return n.client.Do(ctx,
		NewRequest(http.MethodPost, pathFor("webhook_test")).WithBody(body))
}

// ListThreads calls GET /api/chat/threads.
func (n *Chat) ListThreads(ctx context.Context) ([]any, error) {
	body, err := n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("chat_threads")))
	if err != nil {
		return nil, err
	}
	return PageItems(body), nil
}

// ThreadOptions are the optional fields of a thread create. Every one may be
// left zero.
type ThreadOptions struct {
	Mode           string
	ClientThreadID string
	Title          string
	WorkspaceID    string
	ProjectID      string
	ChannelID      string
}

// CreateThread calls POST /api/chat/threads.
//
// ClientThreadID is stored by the gateway as the thread's source_id, so
// re-sending the same value returns the existing thread rather than creating
// a second one -- which is what makes a retried create safe. One is minted
// when empty.
//
// CORRECTED 2026-12-11. What stood here said no Idempotency-Key was sent,
// "matching the Python and C SDKs", and argued that sending one would be a
// portability trap because it would unlock automatic retry in this SDK alone.
// The reasoning was coherent and its premise was false. Measured against
// production:
//
//	POST /api/chat/threads, no Idempotency-Key
//	  -> 422 VALIDATION_FAILED, details.field = "Idempotency-Key",
//	     "Idempotency-Key is required."
//	with the header
//	  -> 201, thread created
//
// So the header is not an optional optimisation, it is the difference between
// a thread and a refusal. A key is now minted in the transport layer for every
// non-safe method. The portability objection is answered rather than
// overridden, on two counts: the key is minted in every language, so no
// asymmetry is created; and a MINTED key deliberately does not widen retry
// eligibility, so the retry behaviour the old comment was protecting is
// unchanged. See Request.mintedIdempotencyKey.
func (n *Chat) CreateThread(ctx context.Context, options ThreadOptions) (any, error) {
	mode := options.Mode
	if mode == "" {
		mode = "single"
	}
	if mode != "single" && mode != "multi" {
		return nil, fmt.Errorf("eventium: mode must be \"single\" or \"multi\", got %q", mode)
	}
	if options.WorkspaceID != "" {
		if err := requireUUID(options.WorkspaceID, "WorkspaceID"); err != nil {
			return nil, err
		}
	}
	// ProjectID is validated the same way WorkspaceID is: the server refuses a
	// non-UUID project_id with a 422, and refusing it client-side names the
	// field in the error rather than letting a gateway 422 arrive opaque. The
	// field name is passed so a ProjectID refusal is distinguishable from a
	// WorkspaceID one -- two refusals that differ only by the field are what
	// made a whole class of mismatch invisible.
	if options.ProjectID != "" {
		if err := requireUUID(options.ProjectID, "ProjectID"); err != nil {
			return nil, err
		}
	}
	clientThreadID := options.ClientThreadID
	if clientThreadID == "" {
		minted, err := newClientThreadID()
		if err != nil {
			return nil, err
		}
		clientThreadID = minted
	}

	body := map[string]any{"mode": mode, "client_thread_id": clientThreadID}
	for key, value := range map[string]string{
		"title":        options.Title,
		"workspace_id": options.WorkspaceID,
		"project_id":   options.ProjectID,
		"channel_id":   options.ChannelID,
	} {
		if value != "" {
			body[key] = value
		}
	}
	created, err := n.client.Do(ctx,
		NewRequest(http.MethodPost, pathFor("chat_threads")).WithBody(body))
	if err != nil {
		return nil, err
	}
	return unwrapThread(created), nil
}

// StreamOptions carries the optional arguments of Stream.
//
// A struct rather than more positional strings: Stream already took five, and
// the correct body needs three more. ThreadOptions sets the precedent.
type StreamOptions struct {
	// Mode is "auto", "write" or "rule" -- a DIFFERENT closed set from
	// ThreadOptions.Mode's "single"/"multi". The two do not overlap, so
	// conflating them sends a value this operation accepts none of. Empty
	// means "auto", which is also the server's default.
	Mode string
	// ClientRequestID is the turn's DURABLE EXECUTION IDENTITY, not a trace
	// id. To resume, pass the SAME value you sent originally together with
	// LastEventID. A reconnect carrying an unknown value makes the server
	// dispatch a SECOND execution instead of re-attaching to the first -- a
	// silent duplicate run rather than a visible error. One is minted when
	// empty; use NewClientRequestID to mint one you can keep.
	ClientRequestID string
	// MessageID is the message's own UUID. Required by the server and NOT
	// surfaced at the top level of the published schema, so a reader of the
	// contract alone would not know to send it. One is minted when empty.
	MessageID string
	// WorkspaceID is not a contract field for this operation; see Stream.
	WorkspaceID string
	// LastEventID resumes an interrupted turn. Send ClientRequestID with it.
	LastEventID string
}

// Stream opens a streamed turn with POST /api/chat/stream.
//
// The HTTP status is checked before this returns, so an authentication or
// entitlement failure is an error here rather than an empty stream. Close
// the returned stream when done.
//
// THE BODY WAS WRONG IN EVERY RELEASE THROUGH 0.1.4. It sent
// {"message": "<text>"}, which the gateway refuses outright with
// 422 VALIDATION_FAILED, "message must be an object.". Walked against
// production, the real required set is schema_version, thread_id,
// client_request_id, message (an OBJECT whose id is a UUID) and mode.
//
// threadID is now REQUIRED. It was one of five positional strings and
// defaulted to absent, which made the documented call construct a request
// that cannot succeed. Create a thread first and stream against its id.
func (n *Chat) Stream(ctx context.Context, message, threadID string,
	options StreamOptions) (*ChatStream, error) {
	if err := requireText(message, "message"); err != nil {
		return nil, err
	}
	// REQUIRED, and it was not. threadID was one of five positional strings
	// and defaulted to absent, which made the documented call construct a
	// request that cannot succeed.
	if err := requireUUID(threadID, "threadID"); err != nil {
		return nil, err
	}
	mode := options.Mode
	if mode == "" {
		// OPTIONAL server-side, where it also defaults to "auto". The SDK
		// defaults and sends it rather than demanding it.
		mode = "auto"
	}
	if mode != "auto" && mode != "write" && mode != "rule" {
		return nil, fmt.Errorf(
			"eventium: mode must be \"auto\", \"write\" or \"rule\", got %q", mode)
	}
	if options.WorkspaceID != "" {
		if err := requireUUID(options.WorkspaceID, "WorkspaceID"); err != nil {
			return nil, err
		}
	}

	clientRequestID := options.ClientRequestID
	if clientRequestID == "" {
		minted, err := NewClientRequestID()
		if err != nil {
			return nil, err
		}
		clientRequestID = minted
	} else if err := requireUUID(clientRequestID, "ClientRequestID"); err != nil {
		return nil, err
	}

	messageID := options.MessageID
	if messageID == "" {
		minted, err := newUUIDv4()
		if err != nil {
			return nil, err
		}
		messageID = minted
	} else if err := requireUUID(messageID, "MessageID"); err != nil {
		return nil, err
	}

	body := map[string]any{
		"schema_version":    "1.0",
		"thread_id":         threadID,
		"client_request_id": clientRequestID,
		"message": map[string]any{
			"id":      messageID,
			"content": message,
		},
		"mode": mode,
	}
	// NOT a contract field for this operation -- workspace_id belongs to
	// thread creation. Kept because it was already being sent and removing it
	// would break a caller for no measured gain.
	if options.WorkspaceID != "" {
		body["workspace_id"] = options.WorkspaceID
	}

	request := NewRequest(http.MethodPost, pathFor("chat_stream")).WithBody(body)
	request.Accept = "application/x-ndjson"
	// This path builds its own http.Request instead of going through Do, so
	// it does not inherit Do's minting and has to ask for the key itself.
	// Without this the one operation that most needs the header would be the
	// only one not sending it.
	if err := request.mintIdempotencyKeyOnce(); err != nil {
		return nil, err
	}

	httpRequest, err := n.client.newHTTPRequest(ctx, request)
	if err != nil {
		return nil, err
	}
	lastEventID := options.LastEventID
	if lastEventID != "" {
		httpRequest.Header.Set("Last-Event-ID", lastEventID)
	}

	response, err := n.client.http.Do(httpRequest)
	if err != nil {
		return nil, &TransportError{Op: "POST /api/chat/stream", Err: err}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer response.Body.Close()
		var decoded any
		_ = decodeBody(response, &decoded)
		return nil, apiErrorFrom(response, decoded)
	}
	return newChatStream(response), nil
}

// ListTools calls GET /api/mcp/tools.
func (n *MCP) ListTools(ctx context.Context) ([]any, error) {
	body, err := n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("mcp_tools")))
	if err != nil {
		return nil, err
	}
	return PageItems(body), nil
}

// InstallTool calls POST /api/mcp/tools/install. scope may be empty.
func (n *MCP) InstallTool(ctx context.Context, tool, scope string) (any, error) {
	if err := requireText(tool, "tool"); err != nil {
		return nil, err
	}
	body := map[string]any{"tool": tool}
	if scope != "" {
		body["scope"] = scope
	}
	return n.client.Do(ctx,
		NewRequest(http.MethodPost, pathFor("mcp_tools_install")).WithBody(body))
}

// InvokeTool calls POST /api/mcp/tools/invoke.
func (n *MCP) InvokeTool(ctx context.Context, tool string, arguments map[string]any) (any, error) {
	if err := requireText(tool, "tool"); err != nil {
		return nil, err
	}
	body := map[string]any{"tool": tool, "arguments": arguments}
	return n.client.Do(ctx,
		NewRequest(http.MethodPost, pathFor("mcp_tools_invoke")).WithBody(body))
}

// List calls GET /api/skills.
func (n *Skills) List(ctx context.Context) ([]any, error) {
	body, err := n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("skills")))
	if err != nil {
		return nil, err
	}
	return PageItems(body), nil
}

// Install calls POST /api/skills/install. scope may be empty.
func (n *Skills) Install(ctx context.Context, skill, scope string) (any, error) {
	if err := requireText(skill, "skill"); err != nil {
		return nil, err
	}
	body := map[string]any{"skill": skill}
	if scope != "" {
		body["scope"] = scope
	}
	return n.client.Do(ctx,
		NewRequest(http.MethodPost, pathFor("skills_install")).WithBody(body))
}

// Listings calls GET /api/marketplace/listings.
func (n *Marketplace) Listings(ctx context.Context) ([]any, error) {
	body, err := n.client.Do(ctx, NewRequest(http.MethodGet, pathFor("marketplace_listings")))
	if err != nil {
		return nil, err
	}
	return PageItems(body), nil
}

// CreateListing calls POST /api/marketplace/listings.
func (n *Marketplace) CreateListing(ctx context.Context, listing map[string]any) (any, error) {
	return n.client.Do(ctx,
		NewRequest(http.MethodPost, pathFor("marketplace_listings")).WithBody(listing))
}

// Install calls POST /api/marketplace/listings/{listing_id}/install.
func (n *Marketplace) Install(ctx context.Context, listingID string,
	options map[string]any) (any, error) {
	if err := requireText(listingID, "listingID"); err != nil {
		return nil, err
	}
	path := fillPath(pathFor("marketplace_install"), "listing_id", listingID)
	return n.client.Do(ctx, NewRequest(http.MethodPost, path).WithBody(options))
}

// Ingest calls POST /api/documents/ingest. Supply content or url.
func (n *Documents) Ingest(ctx context.Context, document map[string]any) (any, error) {
	if document["content"] == nil && document["url"] == nil {
		return nil, errors.New("eventium: document ingestion needs content or url")
	}
	return n.client.Do(ctx,
		NewRequest(http.MethodPost, pathFor("documents_ingest")).WithBody(document))
}

// InitUpload calls POST /api/media/uploads/init.
func (n *Media) InitUpload(ctx context.Context, descriptor map[string]any,
	idempotencyKey string) (any, error) {
	request := NewRequest(http.MethodPost, pathFor("media_uploads_init")).WithBody(descriptor)
	if idempotencyKey != "" {
		request = request.WithIdempotencyKey(idempotencyKey)
	}
	return n.client.Do(ctx, request)
}

// SelectAgent calls POST /api/workspaces/{workspace_id}/agent-selection.
//
// WAS PUT THROUGH 0.1.4, AND PUT IS NOT ROUTED. Measured against production:
// PUT answers 405 method not allowed, POST is routed, and the pinned contract
// declares POST for both selection operations. The 405 arrives in the PROXY's
// envelope ({"code":405,...}) rather than eventium.error.v1, so it never
// reached this SDK's error handling as a recognisable API error -- which is
// much of why a wrong verb survived four releases on two operations.
func (n *Workspaces) SelectAgent(ctx context.Context, workspaceID string,
	selection map[string]any) (any, error) {
	if err := requireUUID(workspaceID, "workspaceID"); err != nil {
		return nil, err
	}
	path := fillPath(pathFor("workspace_agent_selection"), "workspace_id", workspaceID)
	return n.client.Do(ctx, NewRequest(http.MethodPost, path).WithBody(selection))
}

// SelectMemory calls POST /api/workspaces/{workspace_id}/memory-selection.
//
// WAS PUT THROUGH 0.1.4. See SelectAgent: the contract declares POST for both
// selection operations and PUT is not routed.
func (n *Workspaces) SelectMemory(ctx context.Context, workspaceID string,
	selection map[string]any) (any, error) {
	if err := requireUUID(workspaceID, "workspaceID"); err != nil {
		return nil, err
	}
	path := fillPath(pathFor("workspace_memory_selection"), "workspace_id", workspaceID)
	return n.client.Do(ctx, NewRequest(http.MethodPost, path).WithBody(selection))
}
