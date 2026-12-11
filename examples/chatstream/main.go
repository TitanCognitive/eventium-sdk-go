// Stream one chat turn and print it as it arrives.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
//	EVENTIUM_API_KEY=evk_... go run ./examples/chatstream "what can you do?"
//
// The thing worth copying is the end. /api/chat/stream sends its 200 before
// the first token exists, so a failure arrives INSIDE the stream and a turn
// that was cut off looks exactly like one that finished. Checking the HTTP
// status reports a failed turn as a success with no content.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	eventium "github.com/TitanCognitive/eventium-sdk-go"
)

func main() {
	message := "Hello."
	if len(os.Args) > 1 {
		message = os.Args[1]
	}

	client, err := eventium.New(eventium.FromEnv())
	if err != nil {
		fmt.Fprintln(os.Stderr, "client:", err)
		os.Exit(1)
	}
	if !client.IsAuthenticated() {
		fmt.Fprintln(os.Stderr, "No credential. Set EVENTIUM_API_KEY or EVENTIUM_BEARER_TOKEN.")
		os.Exit(2)
	}

	// Ctrl-C cancels the turn rather than killing the process mid-write.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// A STREAM NEEDS A THREAD. threadID is required: through 0.1.4 this
	// example passed "" for it and built a request the gateway refuses with
	// 422. Create the thread first, then stream against its id.
	//
	// The two Mode enums are DIFFERENT and the names do not overlap:
	// ThreadOptions.Mode takes "single"/"multi", StreamOptions.Mode takes
	// "auto"/"write"/"rule".
	created, err := client.Chat().CreateThread(ctx, eventium.ThreadOptions{})
	if err != nil {
		fmt.Fprintln(os.Stderr, "POST /api/chat/threads:", err)
		os.Exit(1)
	}
	thread, _ := created.(map[string]any)
	threadID, _ := thread["id"].(string)
	if threadID == "" {
		fmt.Fprintf(os.Stderr, "the gateway returned a thread with no id: %v\n", created)
		os.Exit(1)
	}

	// Minted here, rather than letting Stream mint it, so that it can be
	// PRINTED below. ClientRequestID is the turn's DURABLE EXECUTION
	// IDENTITY: resuming requires re-sending this EXACT value alongside
	// LastEventID. A reconnect carrying an unknown one does not fail loudly
	// -- the server treats it as a new turn and dispatches a SECOND execution
	// instead of re-attaching, which is a silent duplicate run rather than a
	// visible error.
	clientRequestID, err := eventium.NewClientRequestID()
	if err != nil {
		fmt.Fprintln(os.Stderr, "client_request_id:", err)
		os.Exit(1)
	}

	stream, err := client.Chat().Stream(ctx, message, threadID, eventium.StreamOptions{
		ClientRequestID: clientRequestID,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "POST /api/chat/stream:", err)
		os.Exit(1)
	}
	defer stream.Close()

	for {
		event, ok, err := stream.Next(ctx)
		if err != nil {
			// Includes an in-stream error event and a stream that stopped
			// early -- both arrive long after the 200.
			fmt.Println()
			fmt.Fprintln(os.Stderr, "stream:", err)
			os.Exit(1)
		}
		if !ok {
			break
		}
		fmt.Print(event.Text())
	}
	fmt.Println()

	// The stream ended without error, which is still not the same as the
	// turn having finished: a connection dropped between the last delta and
	// the terminal event ends the loop cleanly with a partial answer.
	if !stream.Completed() {
		// ALL THREE values are needed to resume, and the client_request_id is
		// the one that is easy to lose: without it the reconnect is a new
		// turn, not a reconnect.
		fmt.Fprintf(os.Stderr,
			"warning: the stream ended without its terminal event; the answer above "+
				"is incomplete.\nResume with thread_id=%s client_request_id=%s "+
				"last_event_id=%s\nRe-send the SAME client_request_id, or the server "+
				"dispatches a second execution instead of re-attaching to this one.\n",
			threadID, clientRequestID, stream.LastEventID())
		os.Exit(1)
	}
	if stream.RequestID() != "" {
		fmt.Fprintln(os.Stderr, "request_id="+stream.RequestID())
	}
}
