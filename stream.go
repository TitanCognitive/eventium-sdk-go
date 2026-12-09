// NDJSON streaming for /api/chat/stream.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// Three things about this endpoint drive the design:
//
//   - It is NDJSON, not SSE. One JSON object per line.
//   - The HTTP status is sent BEFORE the first token exists, so a failure
//     arrives inside a 200 as an error event. A client that checks only the
//     status reports a failed turn as a success with no content.
//   - A stream that stops early looks exactly like one that finished. The
//     difference is the terminal done event, which is why Completed exists
//     and why ending without one is an error rather than an end.

package eventium

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
)

// ChatEvent is one event of a chat turn.
//
// The payload lives under "data", not at the top level: the envelope is
// {type, event_id, sequence, data: {...}}. That is observed behaviour --
// the contract types this operation as application/x-ndjson with no schema
// -- and it is kept identical to the Python and C SDKs.
type ChatEvent struct {
	Raw map[string]any
}

// Type is the event's type, or "".
func (e ChatEvent) Type() string {
	value, _ := e.Raw["type"].(string)
	return value
}

// Data is the event's payload object, or nil.
func (e ChatEvent) Data() map[string]any {
	value, _ := e.Raw["data"].(map[string]any)
	return value
}

// Text is the incremental text of a response.delta event, or "".
//
// The delta, text, content precedence is the same as every other official
// SDK's.
func (e ChatEvent) Text() string {
	if e.Type() != "response.delta" {
		return ""
	}
	data := e.Data()
	for _, key := range []string{"delta", "text", "content"} {
		if value, ok := data[key].(string); ok {
			return value
		}
	}
	return ""
}

// ID is the event id, used to resume.
func (e ChatEvent) ID() string {
	value, _ := e.Raw["event_id"].(string)
	return value
}

// Sequence is the event's monotonic sequence, and whether it had one.
func (e ChatEvent) Sequence() (int64, bool) {
	value, ok := e.Raw["sequence"].(float64)
	return int64(value), ok
}

// Terminal reports whether this event ends the stream.
func (e ChatEvent) Terminal() bool {
	switch e.Type() {
	case "done", "error", "request.cancelled":
		return true
	}
	return false
}

// ChatStream is a pull iterator over a chat turn. Close it when done.
type ChatStream struct {
	body         io.ReadCloser
	reader       *bufio.Reader
	completed    bool
	sourceDone   bool
	lastEventID  string
	requestID    string
	lastSequence int64
	haveSequence bool
	cancelled    atomic.Bool
}

func newChatStream(response *http.Response) *ChatStream {
	return &ChatStream{
		body:      response.Body,
		reader:    bufio.NewReader(response.Body),
		requestID: response.Header.Get("X-Request-ID"),
	}
}

// Close releases the connection. Safe to call more than once.
func (s *ChatStream) Close() error {
	if s.body == nil {
		return nil
	}
	err := s.body.Close()
	s.body = nil
	return err
}

// Cancel asks the stream to stop. Safe from another goroutine; the in-flight
// Next returns context.Canceled.
func (s *ChatStream) Cancel() { s.cancelled.Store(true) }

// LastEventID is the newest event id seen. Pass it back as lastEventID to
// RESUME a turn rather than re-run it.
func (s *ChatStream) LastEventID() string { return s.lastEventID }

// RequestID is the turn's correlation id, or "".
func (s *ChatStream) RequestID() string { return s.requestID }

// Completed reports whether a terminal event was seen.
//
// False after an early exit, which is the honest reading of a partial
// answer: it was not finished, it was stopped.
func (s *ChatStream) Completed() bool { return s.completed }

// Next returns the next event, or ok=false at the end of a COMPLETED turn.
//
// It fails for an in-stream error event, for events out of sequence order,
// and for a stream that ended without its terminal event.
func (s *ChatStream) Next(ctx context.Context) (ChatEvent, bool, error) {
	for {
		if s.cancelled.Load() {
			return ChatEvent{}, false, context.Canceled
		}
		if err := ctx.Err(); err != nil {
			return ChatEvent{}, false, err
		}

		line, err := s.reader.ReadString('\n')
		if len(line) > 0 {
			event, ok, handleErr := s.handleLine(line)
			if handleErr != nil {
				return ChatEvent{}, false, handleErr
			}
			if ok {
				return event, true, nil
			}
			// A blank or unparseable line is skipped rather than ending the
			// turn: a heartbeat must not look like an end.
			if err == nil {
				continue
			}
		}
		if err != nil {
			if err != io.EOF {
				return ChatEvent{}, false, &TransportError{Op: "read stream", Err: err}
			}
			s.sourceDone = true
			if !s.completed {
				// The connection closed between the last delta and the
				// terminal event. Reporting this as a clean end is how a
				// truncated reply gets stored as a complete one.
				return ChatEvent{}, false, &StreamError{Message: fmt.Sprintf(
					"the stream ended without its terminal event; the turn did not "+
						"finish. Resume from last_event_id=%q", s.lastEventID)}
			}
			return ChatEvent{}, false, nil
		}
	}
}

func (s *ChatStream) handleLine(line string) (ChatEvent, bool, error) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ChatEvent{}, false, nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return ChatEvent{}, false, nil
	}
	event := ChatEvent{Raw: raw}

	if sequence, ok := event.Sequence(); ok {
		if s.haveSequence && sequence <= s.lastSequence {
			// Out of order or replayed. Silently accepting it would
			// duplicate or reorder text in the rendered answer.
			return ChatEvent{}, false, &StreamError{Message: fmt.Sprintf(
				"event sequence went backwards: %d then %d", s.lastSequence, sequence)}
		}
		s.lastSequence, s.haveSequence = sequence, true
	}
	if id := event.ID(); id != "" {
		s.lastEventID = id
	}

	if event.Type() == "error" {
		s.completed = true
		message, _ := event.Data()["message"].(string)
		if message == "" {
			message = "the gateway reported an error inside the stream"
		}
		return ChatEvent{}, false, &StreamError{Message: message}
	}
	if event.Terminal() {
		s.completed = true
	}
	return event, true, nil
}

// CollectText accumulates the whole turn's text. It fails if the turn did
// not finish.
func (s *ChatStream) CollectText(ctx context.Context) (string, error) {
	var out strings.Builder
	for {
		event, ok, err := s.Next(ctx)
		if err != nil {
			return out.String(), err
		}
		if !ok {
			return out.String(), nil
		}
		out.WriteString(event.Text())
	}
}
