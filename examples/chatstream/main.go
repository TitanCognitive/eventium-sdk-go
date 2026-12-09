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

	// threadID, workspaceID and lastEventID are all optional. Passing a
	// lastEventID RESUMES an interrupted turn instead of re-running it.
	stream, err := client.Chat().Stream(ctx, message, "", "", "")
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
		fmt.Fprintf(os.Stderr,
			"warning: the stream ended without its terminal event; the answer above "+
				"is incomplete. Resume from last_event_id=%s\n", stream.LastEventID())
		os.Exit(1)
	}
	if stream.RequestID() != "" {
		fmt.Fprintln(os.Stderr, "request_id="+stream.RequestID())
	}
}
