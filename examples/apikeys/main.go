// List the API keys this credential can see.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
//	EVENTIUM_API_KEY=evk_... go run ./examples/apikeys
//
// Note what this does NOT do: it never reads the response's "keys" property
// by name. GET /api/api-keys returns its collection under "keys", while
// others use "items", "data", "endpoints" and more -- so a caller that
// hardcodes one is correct for one endpoint and silently empty for the rest.
// APIKeys().List goes through PageItems, which knows all of them. Reaching
// past it is how SDK-DEFECT-01 happened.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	eventium "github.com/TitanCognitive/eventium-sdk-go"
)

func main() {
	client, err := eventium.New(eventium.FromEnv())
	if err != nil {
		fmt.Fprintln(os.Stderr, "client:", err)
		os.Exit(1)
	}

	// Whether a credential is CONFIGURED, not whether it is accepted.
	// Failing here gives a usable message instead of a 401 to decode.
	if !client.IsAuthenticated() {
		fmt.Fprintln(os.Stderr, "No credential. Set EVENTIUM_API_KEY or EVENTIUM_BEARER_TOKEN.")
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	keys, err := client.APIKeys().List(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "GET /api/api-keys:", err)
		os.Exit(1)
	}

	plural := "s"
	if len(keys) == 1 {
		plural = ""
	}
	fmt.Printf("%d key%s\n", len(keys), plural)
	for _, key := range keys {
		// The secret is returned once, at creation, and never again -- so
		// there is nothing here to redact.
		fmt.Printf("  %-28s %-24s %s\n",
			eventium.Field(key, "id", "(no id)"),
			eventium.Field(key, "name", "(unnamed)"),
			eventium.Field(key, "created_at", ""))
	}
}
