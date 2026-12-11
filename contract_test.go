// The SDK is checked against the pinned contract, not against itself.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// TestEveryContractCollectionKeyIsRecognised is the one that matters. It
// DERIVES the required set of page collection keys from the document rather
// than trusting CollectionKeys to be complete, because that list being
// trusted is exactly how SDK-DEFECT-01 happened: "keys" was missing from it
// in all four SDKs that existed, the API-keys listing returned an empty
// collection from a perfectly good response, and three green suites
// certified the bug because every fixture had been written from the code
// instead of from the contract.

package eventium

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// maxRefDepth bounds $ref following. A cycle must fail the test rather than
// the stack.
const maxRefDepth = 8

func resolveSchema(root, schema map[string]any, depth int) map[string]any {
	if schema == nil || depth > maxRefDepth {
		return nil
	}
	reference, _ := schema["$ref"].(string)
	const prefix = "#/components/schemas/"
	if strings.HasPrefix(reference, prefix) {
		components, _ := root["components"].(map[string]any)
		schemas, _ := components["schemas"].(map[string]any)
		target, _ := schemas[strings.TrimPrefix(reference, prefix)].(map[string]any)
		return resolveSchema(root, target, depth+1)
	}
	return schema
}

// contractCollectionKeys returns every array-valued property of a 2xx
// response body in the contract. These are the page collections a client
// must be able to read.
func contractCollectionKeys(t *testing.T) []string {
	t.Helper()
	root := ContractDocument()
	if root == nil {
		t.Fatal("the embedded contract did not parse")
	}
	found := map[string]bool{}

	paths, _ := root["paths"].(map[string]any)
	for _, item := range paths {
		operations, _ := item.(map[string]any)
		for _, operation := range operations {
			op, _ := operation.(map[string]any)
			responses, _ := op["responses"].(map[string]any)
			for status, response := range responses {
				if !strings.HasPrefix(status, "2") {
					continue
				}
				resp, _ := response.(map[string]any)
				content, _ := resp["content"].(map[string]any)
				media, _ := content["application/json"].(map[string]any)
				schema, _ := media["schema"].(map[string]any)
				resolved := resolveSchema(root, schema, 0)
				properties, _ := resolved["properties"].(map[string]any)
				for name, property := range properties {
					prop, _ := property.(map[string]any)
					resolvedProp := resolveSchema(root, prop, 0)
					if kind, _ := resolvedProp["type"].(string); kind == "array" {
						found[name] = true
					}
				}
			}
		}
	}

	out := make([]string, 0, len(found))
	for name := range found {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func TestTheContractStillDeclaresCollectionsToFind(t *testing.T) {
	// Guard the guard, asserted FIRST rather than relying on a neighbouring
	// test to notice. A derivation that silently stops matching the
	// document's shape requires nothing, and a requirement of nothing is
	// satisfied by anything -- which reads as green and is worse than
	// having no guard at all.
	derived := contractCollectionKeys(t)
	if len(derived) < 5 {
		t.Fatalf("the derivation found only %d collection keys (%v); it has stopped "+
			"matching the document's shape, so the guard below would require nothing",
			len(derived), derived)
	}
	found := false
	for _, key := range derived {
		if key == "keys" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the contract declares the API-keys listing with a `keys` array; a "+
			"derivation that cannot see it cannot protect against SDK-DEFECT-01: %v",
			derived)
	}
}

func TestEveryContractCollectionKeyIsRecognised(t *testing.T) {
	derived := contractCollectionKeys(t)
	if len(derived) == 0 {
		t.Fatal("nothing derived; see the companion test")
	}
	recognised := map[string]bool{}
	for _, key := range CollectionKeys {
		recognised[key] = true
	}
	for _, key := range derived {
		if !recognised[key] {
			t.Errorf("the page reader does not recognise %q, so that operation would "+
				"return an empty collection from a successful response. Append it to "+
				"CollectionKeys -- append, never insert, because precedence is "+
				"observable for a response carrying two.", key)
		}
	}
}

func TestTheRecognisedSetIsASupersetNotAnEqualSet(t *testing.T) {
	// Deliberately NOT equality. Several entries in CollectionKeys are
	// observed gateway behaviour the contract does not type, and tightening
	// this would delete tolerance the SDK needs.
	derived := contractCollectionKeys(t)
	if len(CollectionKeys) <= len(derived) {
		t.Errorf("CollectionKeys should also carry untyped-but-observed keys: %d vs %d",
			len(CollectionKeys), len(derived))
	}
}

func TestTheAPIKeysCollectionIsReadByCount(t *testing.T) {
	// The defect returned an EMPTY collection rather than a wrong one, so
	// the assertion is on the count. Checking items[0]["id"] cannot tell
	// "empty" from "absent".
	page := map[string]any{"keys": []any{
		map[string]any{"id": "k1"}, map[string]any{"id": "k2"},
	}}
	if got := len(PageItems(page)); got != 2 {
		t.Fatalf("the collection under `keys` was not read: got %d items", got)
	}
}

func TestANonArrayValueIsNotMistakenForAPage(t *testing.T) {
	// "keys" is an ordinary English word.
	for _, body := range []map[string]any{
		{"keys": "piano"},
		{"keys": map[string]any{"a": 1}},
		{"keys": nil},
		{"unrelated": 1},
	} {
		if items := PageItems(body); items != nil {
			t.Errorf("treated as a page: %v -> %v", body, items)
		}
	}
}

func TestKeysHasTheLowestPrecedence(t *testing.T) {
	// Appended, not inserted: a response carrying both resolves exactly as
	// it did before "keys" existed.
	page := map[string]any{"items": []any{1}, "keys": []any{1, 2, 3}}
	if got := len(PageItems(page)); got != 1 {
		t.Fatalf("precedence changed: got %d items, want 1", got)
	}
}

func TestEveryPathIsPublished(t *testing.T) {
	if len(Paths) == 0 {
		t.Fatal("the path table is empty")
	}
	for name, template := range Paths {
		if !ContractPublishes(template) {
			t.Errorf("%s -> %s is not in the published contract", name, template)
		}
	}
}

func TestTheContractPublishesThirtySevenPaths(t *testing.T) {
	// 37 since 2026-12-02: the contract grew to 37 paths / 42 operations on 2026-12-02 (Developer Agent Gateway)
	if got := len(ContractPaths()); got != 37 {
		t.Errorf("the pinned contract changed shape: %d paths, want 37. Re-pin "+
			"deliberately rather than relaxing this number.", got)
	}
	if got := ContractVersion(); got != "2026-12-10.1" {
		t.Errorf("contract version %q, want 2026-12-10.1", got)
	}
}

func TestNoProjectsOperationIsClaimed(t *testing.T) {
	published := ContractPaths()
	if len(published) == 0 {
		t.Fatal("no paths parsed; this assertion would be vacuous")
	}
	for _, path := range published {
		if strings.Contains(path, "project") {
			t.Errorf("the contract now publishes a project path (%s); the SDK may add one", path)
		}
	}
	for name, template := range Paths {
		if strings.Contains(template, "/projects") {
			t.Errorf("%s claims a /projects path the contract does not publish", name)
		}
	}
}

// pythonSource reads a file from the sibling Python SDK, or skips.
//
// A skipped parity test and a passing one are indistinguishable in a
// summary line, which is how both of these ran green for a whole day
// without ever comparing anything. Skipping is still correct when the
// Python source genuinely is not present -- a packaged module ships only
// its own directory -- so the skip stays, and
// EVENTIUM_SDK_PARITY_REQUIRED=1 turns it into a failure wherever the
// comparison is supposed to happen. CI sets it.
func pythonSource(t *testing.T, relative string) string {
	t.Helper()
	source, err := os.ReadFile(relative)
	if err == nil {
		return string(source)
	}
	if os.Getenv("EVENTIUM_SDK_PARITY_REQUIRED") == "1" {
		t.Fatalf("EVENTIUM_SDK_PARITY_REQUIRED is set, but the Python SDK source %s "+
			"is not readable (%v), so this cross-language check did not run", relative, err)
	}
	t.Skip("the Python SDK source is not present")
	return ""
}

func TestPathTableMatchesPythonSDK(t *testing.T) {
	// The cross-language check: the path tables must not diverge. Parsed out
	// of the Python source rather than copied, so a change there that is not
	// mirrored here fails rather than drifting.
	source := pythonSource(t, "../python/src/eventium/resources/_shared.py")
	_, after, found := strings.Cut(source, "PATHS: Dict[str, str] = {")
	if !found {
		t.Fatal("the Python PATHS table moved")
	}

	// Terminate on a "}" in the first column, not the first "}" in the
	// text: several values contain a {placeholder}.
	var body []string
	for _, line := range strings.Split(after, "\n") {
		if line == "}" {
			break
		}
		body = append(body, line)
	}

	entry := regexp.MustCompile(`^\s*"([^"]+)":\s*"([^"]+)",?\s*$`)
	python := map[string]string{}
	for _, line := range body {
		if match := entry.FindStringSubmatch(line); match != nil {
			python[match[1]] = match[2]
		}
	}

	if len(python) < 20 {
		t.Fatalf("parsed only %d entries from the Python table; the parser is broken, "+
			"not the tables", len(python))
	}
	if len(python) != len(Paths) {
		t.Errorf("table sizes differ: Go has %d, Python has %d", len(Paths), len(python))
	}
	for name, want := range python {
		if got, ok := Paths[name]; !ok {
			t.Errorf("Go is missing path %q", name)
		} else if got != want {
			t.Errorf("path %q: Go has %q, Python has %q", name, got, want)
		}
	}
	for name := range Paths {
		if _, ok := python[name]; !ok {
			t.Errorf("Go has an extra path %q the Python SDK does not", name)
		}
	}
}

func TestRedactionListMatchesPythonSDK(t *testing.T) {
	// Requirement 5: the SDKs redact using the SAME name lists. A value
	// redacted in one language and not another is a leak that depends on
	// which client someone happened to use.
	source := pythonSource(t, "../python/src/eventium/_redaction.py")
	_, after, found := strings.Cut(source, "SECRET_BODY_KEYS = frozenset(")
	if !found {
		t.Fatal("SECRET_BODY_KEYS moved in the Python source")
	}
	literal, _, _ := strings.Cut(after, ")")

	python := map[string]bool{}
	for _, line := range strings.Split(literal, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ","))
		if strings.HasPrefix(line, `"`) {
			python[strings.Trim(line, `"`)] = true
		}
	}
	if len(python) < 5 {
		t.Fatalf("parsed only %d names; the parser is broken, not the lists", len(python))
	}
	for name := range python {
		if !secretBodyKeys[name] {
			t.Errorf("Go does not redact %q but Python does", name)
		}
	}
	for name := range secretBodyKeys {
		if !python[name] {
			t.Errorf("Go redacts %q but Python does not", name)
		}
	}
}
