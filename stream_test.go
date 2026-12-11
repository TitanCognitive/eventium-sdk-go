// NDJSON streaming behaviour.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0

package eventium

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Stream requires a thread id and validates it as a UUID, so the streaming
// tests need a real one. The operation was previously callable with an empty
// threadID, which is precisely the call that cannot succeed.
const (
	testThread    = "11111111-2222-4333-8444-555555555555"
	testRequestID = "99999999-8888-4777-8666-555555555555"
)

// ndjson serves the lines as an application/x-ndjson body.
func ndjson(lines ...string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(strings.Join(lines, "\n") + "\n"))
	}
}

func TestACompleteTurnStreamsAndReportsCompleted(t *testing.T) {
	// The real envelope: the payload is under "data", not at the top level.
	g := newGateway(t, ndjson(
		`{"type":"response.delta","data":{"delta":"Hel"},"sequence":1,"event_id":"e1"}`,
		`{"type":"response.delta","data":{"delta":"lo"},"sequence":2,"event_id":"e2"}`,
		`{"type":"done","sequence":3,"event_id":"e3"}`,
	))
	client := clientFor(t, g, 0)

	stream, err := client.Chat().Stream(context.Background(), "hi", testThread, StreamOptions{})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer stream.Close()

	text, err := stream.CollectText(context.Background())
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if text != "Hello" {
		t.Errorf("text = %q, want %q", text, "Hello")
	}
	if !stream.Completed() {
		t.Error("a terminal event was seen")
	}
	if stream.LastEventID() != "e3" {
		t.Errorf("last event id = %q", stream.LastEventID())
	}
	if accept := g.last().headers.Get("Accept"); accept != "application/x-ndjson" {
		t.Errorf("Accept = %q", accept)
	}
}

func TestATopLevelTextIsNotThePayload(t *testing.T) {
	// The assertion that fails if the payload is read from the top level.
	// The Rust SDK shipped that bug with fixtures written to match it --
	// SDK-DEFECT-01's failure mode, inside the programme built to prevent
	// it. This is the guard against the same thing here.
	flat := ChatEvent{Raw: map[string]any{"type": "response.delta", "text": "hi"}}
	if got := flat.Text(); got != "" {
		t.Errorf("a top-level `text` is not the event payload, got %q", got)
	}
	for _, key := range []string{"delta", "text", "content"} {
		nested := ChatEvent{Raw: map[string]any{
			"type": "response.delta",
			"data": map[string]any{key: "hi"},
		}}
		if got := nested.Text(); got != "hi" {
			t.Errorf("data.%s not read: got %q", key, got)
		}
	}
	// Precedence, same as every other official SDK.
	both := ChatEvent{Raw: map[string]any{
		"type": "response.delta",
		"data": map[string]any{"content": "c", "text": "t", "delta": "d"},
	}}
	if got := both.Text(); got != "d" {
		t.Errorf("precedence is delta, text, content: got %q", got)
	}
	// Only a delta carries text.
	done := ChatEvent{Raw: map[string]any{
		"type": "done", "data": map[string]any{"delta": "hi"},
	}}
	if got := done.Text(); got != "" {
		t.Errorf("only response.delta carries text, got %q", got)
	}
}

func TestATurnThatStopsEarlyIsAnErrorNotAnEnd(t *testing.T) {
	// No done event. A 200 is not a completed turn, and reporting this as a
	// clean end is how a truncated reply gets stored as a complete one.
	g := newGateway(t, ndjson(
		`{"type":"response.delta","data":{"delta":"par"},"sequence":1,"event_id":"e1"}`,
	))
	client := clientFor(t, g, 0)

	stream, err := client.Chat().Stream(context.Background(), "hi", testThread, StreamOptions{})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer stream.Close()

	text, err := stream.CollectText(context.Background())
	if err == nil {
		t.Fatal("a truncated turn must be an error")
	}
	if !strings.Contains(err.Error(), "terminal") {
		t.Errorf("error = %v", err)
	}
	if text != "par" {
		t.Errorf("the partial text should still be returned, got %q", text)
	}
	if stream.Completed() {
		t.Error("the turn did not finish and must not claim it did")
	}
	if stream.LastEventID() != "e1" {
		t.Errorf("the resume point must survive the failure, got %q", stream.LastEventID())
	}
}

func TestAnErrorEventInsideA200IsAnError(t *testing.T) {
	g := newGateway(t, ndjson(
		`{"type":"response.delta","data":{"delta":"x"},"sequence":1}`,
		`{"type":"error","data":{"message":"the model refused"},"sequence":2}`,
	))
	client := clientFor(t, g, 0)

	stream, err := client.Chat().Stream(context.Background(), "hi", testThread, StreamOptions{})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer stream.Close()

	seen := 0
	for {
		_, ok, err := stream.Next(context.Background())
		if err != nil {
			if !strings.Contains(err.Error(), "refused") {
				t.Errorf("the server's own message must survive: %v", err)
			}
			break
		}
		if !ok {
			t.Fatal("the stream ended cleanly despite an error event")
		}
		seen++
	}
	if seen != 1 {
		t.Errorf("events before the error = %d, want 1", seen)
	}
}

func TestEventsOutOfOrderAreRefused(t *testing.T) {
	g := newGateway(t, ndjson(
		`{"type":"response.delta","data":{"delta":"a"},"sequence":2}`,
		`{"type":"response.delta","data":{"delta":"b"},"sequence":1}`,
	))
	client := clientFor(t, g, 0)

	stream, err := client.Chat().Stream(context.Background(), "hi", testThread, StreamOptions{})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer stream.Close()

	if _, ok, err := stream.Next(context.Background()); err != nil || !ok {
		t.Fatalf("first event: ok=%v err=%v", ok, err)
	}
	if _, _, err := stream.Next(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "backwards") {
		t.Fatalf("out-of-order must be refused, got %v", err)
	}
}

func TestAResumeSendsTheLastEventID(t *testing.T) {
	g := newGateway(t, ndjson(`{"type":"done","sequence":1}`))
	client := clientFor(t, g, 0)

	stream, err := client.Chat().Stream(context.Background(), "hi", testThread, StreamOptions{ClientRequestID: testRequestID, LastEventID: "e7"})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer stream.Close()
	_, _ = stream.CollectText(context.Background())

	if got := g.last().headers.Get("Last-Event-ID"); got != "e7" {
		t.Errorf("Last-Event-ID = %q", got)
	}
}

func TestABlankLineIsAHeartbeatNotAnEnd(t *testing.T) {
	g := newGateway(t, ndjson(
		`{"type":"response.delta","data":{"delta":"a"},"sequence":1}`,
		``,
		`{"type":"done","sequence":2}`,
	))
	client := clientFor(t, g, 0)

	stream, err := client.Chat().Stream(context.Background(), "hi", testThread, StreamOptions{})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer stream.Close()

	text, err := stream.CollectText(context.Background())
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if text != "a" {
		t.Errorf("text = %q", text)
	}
	if !stream.Completed() {
		t.Error("a heartbeat must not end the turn")
	}
}

func TestAStreamCanBeCancelled(t *testing.T) {
	g := newGateway(t, ndjson(
		`{"type":"response.delta","data":{"delta":"a"},"sequence":1}`,
		`{"type":"done","sequence":2}`,
	))
	client := clientFor(t, g, 0)

	stream, err := client.Chat().Stream(context.Background(), "hi", testThread, StreamOptions{})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer stream.Close()

	stream.Cancel()
	if _, _, err := stream.Next(context.Background()); err == nil {
		t.Fatal("a cancelled stream must report it")
	}
	if stream.Completed() {
		t.Error("a cancelled turn did not finish and must not claim it did")
	}
}

func TestAnAuthFailureIsAnErrorNotAnEmptyStream(t *testing.T) {
	// The status is checked before the stream is handed back, so a 401 is
	// an error here rather than a stream that yields nothing.
	g := newGateway(t, status(401, `{"error":"Invalid API key"}`))
	client := clientFor(t, g, 0)

	if _, err := client.Chat().Stream(context.Background(), "hi", testThread, StreamOptions{}); err == nil {
		t.Fatal("expected an error")
	} else if apiErr, ok := AsAPIError(err); !ok || apiErr.StatusCode != 401 {
		t.Errorf("expected a typed 401, got %v", err)
	}
}

// -------------------------------------------------------------------------
// The wire body of POST /api/chat/stream.
//
// Added in 0.1.5. There was no test of this body at all, which is how the SDK
// shipped {"message": "<text>"} through four releases against an operation
// that answers 422 VALIDATION_FAILED, "message must be an object.". The body
// is the SUBJECT of a test now, not an assumption.
// -------------------------------------------------------------------------

func isUUIDish(value string) bool {
	parts := strings.Split(value, "-")
	widths := []int{8, 4, 4, 4, 12}
	if len(parts) != len(widths) {
		return false
	}
	for i, part := range parts {
		if len(part) != widths[i] {
			return false
		}
		for _, c := range part {
			isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
			if !isHex {
				return false
			}
		}
	}
	return true
}

func TestAStreamSendsEveryFieldTheOperationRequires(t *testing.T) {
	g := newGateway(t, ndjson(`{"type":"done","sequence":1}`))
	client := clientFor(t, g, 0)

	stream, err := client.Chat().Stream(
		context.Background(), "hello", testThread, StreamOptions{})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	_, _ = stream.CollectText(context.Background())
	stream.Close()

	var body map[string]any
	if err := json.Unmarshal([]byte(g.last().body), &body); err != nil {
		t.Fatalf("stream body is not JSON (%v): %s", err, g.last().body)
	}

	// The five fields walked out of production, in the order the gateway
	// names them as each previous one is satisfied.
	if body["schema_version"] != "1.0" {
		t.Errorf("schema_version must be \"1.0\", got %v", body["schema_version"])
	}
	if body["thread_id"] != testThread {
		t.Errorf("thread_id must be sent, got %v", body["thread_id"])
	}
	if id, _ := body["client_request_id"].(string); !isUUIDish(id) {
		t.Errorf("client_request_id must be a UUID, got %v", body["client_request_id"])
	}
	if body["mode"] != "auto" {
		t.Errorf("mode defaults to auto, and its enum is auto/write/rule -- NOT "+
			"ThreadOptions.Mode's single/multi; got %v", body["mode"])
	}

	// message is an OBJECT, not a string. This is the assertion whose absence
	// let the defect ship.
	message, ok := body["message"].(map[string]any)
	if !ok {
		t.Fatalf("message must be an object, which is the literal text of the "+
			"422; got %T: %s", body["message"], g.last().body)
	}
	if message["content"] != "hello" {
		t.Errorf("message.content must carry the text, got %v", message["content"])
	}
	if id, _ := message["id"].(string); !isUUIDish(id) {
		t.Errorf("message.id must be a UUID -- required by the server and NOT "+
			"surfaced at the top level of the published schema; got %v", message["id"])
	}

	// And the header, on the operation the contract also declares it required for.
	if g.last().headers.Get("Idempotency-Key") == "" {
		t.Error("chat.stream requires Idempotency-Key")
	}
}

func TestABadStreamArgumentIsRefusedBeforeAnythingIsSent(t *testing.T) {
	g := newGateway(t, ndjson(`{"type":"done","sequence":1}`))
	client := clientFor(t, g, 0)

	// "single" is ThreadOptions.Mode's enum. Sending it here reaches an
	// operation that accepts none of it, so it is refused in the client.
	// `mode` is OPTIONAL server-side and defaults to "auto", so the SDK
	// defaults and sends it rather than demanding it -- but a value from the
	// WRONG enum is refused here, where the error can name the argument.
	if _, err := client.Chat().Stream(context.Background(), "hi", testThread,
		StreamOptions{Mode: "single"}); err == nil {
		t.Error("a thread mode must not be accepted by Stream")
	}
	if _, err := client.Chat().Stream(context.Background(), "hi", "not-a-uuid",
		StreamOptions{}); err == nil {
		t.Error("a non-UUID threadID must be refused")
	}
	if g.count() != 0 {
		t.Errorf("client-side validation must happen BEFORE the request, not "+
			"after a 422; got %d requests", g.count())
	}
}

func TestAResumeReSendsTheCallersClientRequestIDUnchanged(t *testing.T) {
	// Resumption is why ClientRequestID is an option rather than always
	// minted. The gateway uses it to decide whether an arriving request is a
	// new turn or a reconnect to one already running, so a reconnect carrying
	// an unknown value makes the server dispatch a SECOND execution instead
	// of re-attaching -- a silent duplicate run, not a visible error.
	g := newGateway(t, ndjson(`{"type":"done","sequence":1}`))
	client := clientFor(t, g, 0)

	stream, err := client.Chat().Stream(context.Background(), "hi", testThread,
		StreamOptions{ClientRequestID: testRequestID, LastEventID: "e7"})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	_, _ = stream.CollectText(context.Background())
	stream.Close()

	var body map[string]any
	if err := json.Unmarshal([]byte(g.last().body), &body); err != nil {
		t.Fatalf("stream body is not JSON: %v", err)
	}
	if body["client_request_id"] != testRequestID {
		t.Errorf("a supplied client_request_id must go out unchanged, or a "+
			"resume starts a duplicate execution; got %v", body["client_request_id"])
	}
	if g.last().headers.Get("Last-Event-ID") != "e7" {
		t.Errorf("Last-Event-ID must be sent, got %q",
			g.last().headers.Get("Last-Event-ID"))
	}
}
