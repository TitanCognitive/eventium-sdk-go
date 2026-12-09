// NDJSON streaming behaviour.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0

package eventium

import (
	"context"
	"net/http"
	"strings"
	"testing"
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

	stream, err := client.Chat().Stream(context.Background(), "hi", "", "", "")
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

	stream, err := client.Chat().Stream(context.Background(), "hi", "", "", "")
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

	stream, err := client.Chat().Stream(context.Background(), "hi", "", "", "")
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

	stream, err := client.Chat().Stream(context.Background(), "hi", "", "", "")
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

	stream, err := client.Chat().Stream(context.Background(), "hi", "", "", "e7")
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

	stream, err := client.Chat().Stream(context.Background(), "hi", "", "", "")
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

	stream, err := client.Chat().Stream(context.Background(), "hi", "", "", "")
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

	if _, err := client.Chat().Stream(context.Background(), "hi", "", "", ""); err == nil {
		t.Fatal("expected an error")
	} else if apiErr, ok := AsAPIError(err); !ok || apiErr.StatusCode != 401 {
		t.Errorf("expected a typed 401, got %v", err)
	}
}
