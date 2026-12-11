// The test gateway's conformance guard.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// WHY THIS FILE EXISTS, and it is the whole reason the 0.1.5 suite is worth
// more than the 0.1.4 one. Until 2026-12-11 the test gateway served its
// scripted response to whatever arrived and never looked at a header. The
// suite was green across four releases while POST /api/chat/threads answered,
// against the real gateway,
//
//	422 VALIDATION_FAILED, details.field = "Idempotency-Key"
//
// A mock that does not enforce the contract's required parameters certifies
// conformance it never tested, and that is WORSE than having no mock, because
// it produces evidence. Two rules are enforced here.

package eventium

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
)

var httpMethodNames = map[string]bool{
	"get": true, "post": true, "put": true, "patch": true,
	"delete": true, "head": true, "options": true,
}

type requiredHeaderRule struct {
	method   string
	template string
	headers  []string
}

var (
	requiredHeaderOnce  sync.Once
	requiredHeaderRules []requiredHeaderRule
)

// resolveRef follows a local $ref to the node it names.
//
// EVERY parameter in this contract is declared through $ref, so code that
// reads operation["parameters"] inline sees objects with no "name", no "in"
// and no "required": it finds ZERO required headers and reports a clean
// result. That blindness is the mechanism by which the SDK shipped four
// releases without a header the gateway enforces, so resolving is not a
// nicety here.
func resolveRef(document map[string]any, node any) any {
	for depth := 0; depth < 10; depth++ {
		object, ok := node.(map[string]any)
		if !ok {
			return node
		}
		pointer, ok := object["$ref"].(string)
		if !ok || !strings.HasPrefix(pointer, "#/") {
			return node
		}
		var cursor any = document
		for _, rawPart := range strings.Split(pointer[2:], "/") {
			part := strings.ReplaceAll(strings.ReplaceAll(rawPart, "~1", "/"), "~0", "~")
			container, ok := cursor.(map[string]any)
			if !ok {
				return node
			}
			next, ok := container[part]
			if !ok {
				return node
			}
			cursor = next
		}
		node = cursor
	}
	return node
}

// contractRequiredHeaders derives (METHOD, templated path) -> required header
// names from the PINNED contract, resolving $ref.
//
// Hand-listing the set is deliberately rejected: a hand-listed set goes stale
// the first time the contract adds an operation, and goes stale silently.
func contractRequiredHeaders() []requiredHeaderRule {
	requiredHeaderOnce.Do(func() {
		var document map[string]any
		if err := json.Unmarshal([]byte(contractJSON), &document); err != nil {
			return
		}
		paths, ok := document["paths"].(map[string]any)
		if !ok {
			return
		}
		for path, rawItem := range paths {
			item, ok := resolveRef(document, rawItem).(map[string]any)
			if !ok {
				continue
			}
			var shared []any
			if list, ok := item["parameters"].([]any); ok {
				for _, parameter := range list {
					shared = append(shared, resolveRef(document, parameter))
				}
			}
			for method, rawOperation := range item {
				if !httpMethodNames[strings.ToLower(method)] {
					continue
				}
				operation, ok := resolveRef(document, rawOperation).(map[string]any)
				if !ok {
					continue
				}
				parameters := append([]any{}, shared...)
				if list, ok := operation["parameters"].([]any); ok {
					for _, parameter := range list {
						parameters = append(parameters, resolveRef(document, parameter))
					}
				}
				seen := map[string]bool{}
				for _, rawParameter := range parameters {
					parameter, ok := rawParameter.(map[string]any)
					if !ok {
						continue
					}
					if parameter["in"] != "header" {
						continue
					}
					if required, ok := parameter["required"].(bool); !ok || !required {
						continue
					}
					if name, ok := parameter["name"].(string); ok && name != "" {
						seen[name] = true
					}
				}
				if len(seen) == 0 {
					continue
				}
				names := make([]string, 0, len(seen))
				for name := range seen {
					names = append(names, name)
				}
				sort.Strings(names)
				requiredHeaderRules = append(requiredHeaderRules, requiredHeaderRule{
					method: strings.ToUpper(method), template: path, headers: names,
				})
			}
		}
	})
	return requiredHeaderRules
}

// pathMatches reports whether a concrete request path matches a templated
// contract path. /api/workspaces/<uuid>/agent-selection has to be checked
// against the requirements of
// /api/workspaces/{workspace_id}/agent-selection.
func pathMatches(template, concrete string) bool {
	left := strings.Split(strings.Trim(template, "/"), "/")
	right := strings.Split(strings.Trim(concrete, "/"), "/")
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		isParameter := strings.HasPrefix(left[i], "{") && strings.HasSuffix(left[i], "}")
		if !isParameter && left[i] != right[i] {
			return false
		}
	}
	return true
}

// missingRequiredHeader applies both rules and returns the name of the
// missing header, or "" when the request is acceptable.
func missingRequiredHeader(method, path string, header func(string) string) string {
	upper := strings.ToUpper(method)

	// Rule 1: whatever the contract declares required for this operation.
	for _, rule := range contractRequiredHeaders() {
		if rule.method != upper || !pathMatches(rule.template, path) {
			continue
		}
		for _, name := range rule.headers {
			if strings.TrimSpace(header(name)) == "" {
				return name
			}
		}
	}

	// Rule 2: the rule the CONTRACT CANNOT EXPRESS, and the one that actually
	// protects us. The gateway's own idempotency guard runs with
	// required=True on roughly thirty non-test call sites while the contract
	// declares the header required on five operations, and the product's web
	// client sets it on every non-GET/HEAD request without consulting the
	// contract at all. An SDK that satisfied Rule 1 perfectly would therefore
	// still omit the header on every path where the two disagree. So: any
	// non-safe method must carry one, whatever path it is on.
	if !isSafeMethod(upper) && strings.TrimSpace(header("Idempotency-Key")) == "" {
		return "Idempotency-Key"
	}
	return ""
}

// write422 is the refusal, copied from the live response rather than
// invented: status 422, code VALIDATION_FAILED, the offending field named in
// details.
func write422(w http.ResponseWriter, field string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_, _ = fmt.Fprintf(w,
		`{"error":{"code":"VALIDATION_FAILED","message":%q,"details":{"field":%q}}}`,
		field+" is required.", field)
}
