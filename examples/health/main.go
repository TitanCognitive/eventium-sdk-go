// Is the gateway reachable, and what does this build implement?
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
//	go run ./examples/health
//
// The smallest complete program: /api/health needs no credential, so this
// runs against a stock install with nothing configured. Set
// EVENTIUM_BASE_URL to point somewhere other than the public gateway.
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

	fmt.Printf("eventium %s, contract %s\ngateway: %s\n",
		eventium.Version, client.ContractVersion(), client.BaseURL())

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	health, err := client.Health().Check(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "GET /api/health:", err)
		os.Exit(1)
	}

	// Not "the call returned nil error". A 200 says the gateway answered,
	// not that it is well; the body says that, and it has used two shapes
	// across releases -- which is why this is a function and not a field
	// read.
	if eventium.HealthIsOK(health) {
		fmt.Println("health: ok")
		return
	}
	fmt.Printf("health: NOT ok\n%v\n", health)
	os.Exit(1)
}
