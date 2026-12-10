// The pinned API contract, embedded in the binary.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// A copy of the document the gateway serves at /api/openapi.json is compiled
// in, so a client can state which contract it implements without a file or a
// network call. sdk/contract/pipeline/pin_contract.py --check asserts this
// copy is byte-identical to the authoritative snapshot.

package eventium

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed contract/openapi.json
var contractJSON string

var (
	contractOnce   sync.Once
	contractDoc    map[string]any
	contractVer    string
	contractPaths  []string
	contractParsed bool
)

func loadContract() {
	contractOnce.Do(func() {
		if err := json.Unmarshal([]byte(contractJSON), &contractDoc); err != nil {
			// The document is compiled in, so a parse failure is a
			// build-time mistake rather than anything a caller did. Leaving
			// the fields empty would let a client report "contract unknown"
			// forever; the guard tests assert the parse succeeded.
			contractParsed = false
			return
		}
		contractParsed = true
		if info, ok := contractDoc["info"].(map[string]any); ok {
			contractVer, _ = info["version"].(string)
		}
		if paths, ok := contractDoc["paths"].(map[string]any); ok {
			contractPaths = make([]string, 0, len(paths))
			for path := range paths {
				contractPaths = append(contractPaths, path)
			}
		}
	})
}

// ContractVersion is the pinned contract's info.version, e.g. "2026-12-10.1".
func ContractVersion() string {
	loadContract()
	return contractVer
}

// ContractJSON is the pinned OpenAPI document, as JSON text.
func ContractJSON() string { return contractJSON }

// ContractDocument is the parsed document, or nil if it did not parse.
func ContractDocument() map[string]any {
	loadContract()
	return contractDoc
}

// ContractPaths lists every path the contract publishes, unordered.
func ContractPaths() []string {
	loadContract()
	out := make([]string, len(contractPaths))
	copy(out, contractPaths)
	return out
}

// ContractPublishes reports whether the contract publishes path.
func ContractPublishes(path string) bool {
	loadContract()
	for _, known := range contractPaths {
		if known == path {
			return true
		}
	}
	return false
}
