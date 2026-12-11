// Every URL this package publishes must be one somebody fetched.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// Registry metadata is immutable per published version, so a dead link in
// it is permanent for that release. This package family has already shipped
// three: developer.eventium.ai/support/, /sdks/python/ and an invented
// developers@eventium.ai address, all of which looked plausible and none of
// which existed.
//
// The guard is an offline allow-list carrying the date each URL was
// actually fetched, plus a list of the three known-bad ones so they cannot
// come back. It walks the FILES for anything matching a URL shape rather
// than checking named fields, because the one that got through was in a
// field nobody thought to check.

package eventium

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// verifiedURLs are the URLs this package may publish, with the date each
// was last fetched and found to answer.
//
// Adding one means fetching it first. "It looks like the docs live there"
// is how /sdks/python/ got shipped.
var verifiedURLs = map[string]string{
	"https://api.eventium.ai":                                      "2026-11-11",
	"https://developer.eventium.ai/sdks/":                          "2026-11-11",
	"https://www.eventium.ai/contact":                              "2026-11-11",
	"https://www.apache.org/licenses/LICENSE-2.0":                  "2026-11-11",
	"https://keepachangelog.com/en/1.1.0/":                         "2026-11-12",
	"https://semver.org/":                                          "2026-11-12",
	"https://pkg.go.dev/github.com/TitanCognitive/eventium-sdk-go": "", // page exists once the module is published
}

// knownBadURLs have been published before and must never reappear.
var knownBadURLs = []string{
	"https://developer.eventium.ai/support/",
	"https://developer.eventium.ai/sdks/python/",
	"https://developer.eventium.ai/sdks/python/changelog/",
	"developers@eventium.ai",
}

// metadataFiles are the files whose contents reach a consumer.
var metadataFiles = []string{"go.mod", "README.md", "CHANGELOG.md", "NOTICE"}

var urlPattern = regexp.MustCompile(`https?://[^\s<>")\],;]+`)

func readMetadataFile(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("%s must ship with this module: %v", name, err)
	}
	return string(content)
}

// publishedURLs collects every URL-shaped string across the metadata files.
func publishedURLs(t *testing.T) []string {
	t.Helper()
	seen := map[string]bool{}
	for _, name := range metadataFiles {
		for _, match := range urlPattern.FindAllString(readMetadataFile(t, name), -1) {
			seen[strings.TrimRight(match, ".,)")] = true
		}
	}
	out := make([]string, 0, len(seen))
	for url := range seen {
		out = append(out, url)
	}
	sort.Strings(out)
	return out
}

func TestTheURLWalkerFindsSomethingToCheck(t *testing.T) {
	// Guard the guard, first. A walker that matches nothing approves
	// everything, and an empty result is indistinguishable from a clean one
	// in the test below.
	found := publishedURLs(t)
	if len(found) < 2 {
		t.Fatalf("the URL walker found only %d URLs (%v); it has stopped matching, "+
			"so the check below would approve anything", len(found), found)
	}
}

func TestEveryPublishedURLHasBeenFetched(t *testing.T) {
	for _, url := range publishedURLs(t) {
		if _, ok := verifiedURLs[url]; !ok {
			t.Errorf("%q appears in this module's metadata but is not on the "+
				"verified list. Fetch it, then add it with the date -- registry "+
				"metadata is immutable per version, so a dead link is permanent.", url)
		}
	}
}

func TestNoKnownBadURLComesBack(t *testing.T) {
	for _, name := range metadataFiles {
		content := readMetadataFile(t, name)
		for _, bad := range knownBadURLs {
			if strings.Contains(content, bad) {
				t.Errorf("%s contains %q, which this package family has already "+
					"shipped once and which does not exist", name, bad)
			}
		}
	}
}

func TestTheModulePathIsTheApprovedGitHubPath(t *testing.T) {
	// OD-5 is RESOLVED (owner directive 2026-12-09): the Go module path is the
	// GitHub distribution path, not a vanity eventium.ai path. A Go module path
	// IS its import path and is a one-way door for consumers, so this pins it.
	gomod := readMetadataFile(t, "go.mod")
	const want = "module github.com/TitanCognitive/eventium-sdk-go"
	if !strings.Contains(gomod, want) {
		t.Errorf("go.mod module path changed without this test; want %q", want)
	}
	// The provisional era is over; neither the old marker nor the retired
	// vanity path may linger and re-open a settled decision.
	if strings.Contains(gomod, "PROVISIONAL MODULE PATH") {
		t.Error("go.mod still marks the module path provisional, but OD-5 is resolved")
	}
	// Forbid the retired path as the module DIRECTIVE, not as any mention: the
	// comment above `module` legitimately explains why the vanity path was not
	// used, and a bare-substring check would flag that documentation.
	if strings.Contains(gomod, "module eventium.ai/sdk") {
		t.Error("go.mod still declares the retired vanity path as the module")
	}
}

func TestTheNoticeShipsAndNamesTheOwner(t *testing.T) {
	// Apache-2.0 section 4(d) obliges a redistributor to propagate NOTICE
	// if one is present. Writing the file is not what discharges that --
	// the artifact carrying it is, and a Go module ships its whole
	// directory, so the file being here IS the artifact check.
	notice := readMetadataFile(t, "NOTICE")
	if !strings.HasPrefix(notice, "Eventium SDK for Go") {
		t.Errorf("the NOTICE should open with the product and language, got %.40q", notice)
	}
	for _, required := range []string{
		"Copyright 2026 Titan Virtual Corp.",
		"Apache License, Version 2.0",
	} {
		if !strings.Contains(notice, required) {
			t.Errorf("the NOTICE must contain %q", required)
		}
	}
	if !regexp.MustCompile(`(?i)\b(no|zero)\s+dependencies\b`).MatchString(notice) {
		t.Error("the NOTICE must state that there are no dependencies")
	}
}

func TestTheReadmeLinksOnlyExamplesThatExist(t *testing.T) {
	// A README entry for a file that does not exist is the
	// documented-but-missing defect in miniature.
	readme := readMetadataFile(t, "README.md")
	named := regexp.MustCompile(`examples/(\w+)`).FindAllStringSubmatch(readme, -1)
	if len(named) == 0 {
		t.Skip("the README names no examples")
	}
	for _, match := range named {
		if _, err := os.Stat("examples/" + match[1]); err != nil {
			t.Errorf("the README names examples/%s, which does not exist", match[1])
		}
	}
}

func TestTheChangelogIsPresentAndVersioned(t *testing.T) {
	// STRENGTHENED 2026-12-11. The previous form asserted a hard-coded
	// "## [0.1.0]" plus mere MEMBERSHIP of Version in the changelog text.
	//
	// Membership is satisfied FOREVER by the first entry ever written, so
	// this guard stayed green while THIS TREE's Version sat at "0.1.0"
	// after its own changelog had released 0.1.1 -- a partial bump, and
	// Version feeds the User-Agent, so the literal and the release it
	// accompanies disagreed. Asserting that the NEWEST RELEASED heading
	// EQUALS Version makes both halves of a partial bump red, which is the
	// only form that catches it.
	//
	// Scope note, because it is the trap next door: this test compares the
	// tree against ITSELF, and that is all it can do. It is NOT evidence of
	// what is published -- the module proxy is append-only and is the only
	// authority for that. v0.1.2 through v0.1.4 exist on the proxy and
	// appear in NO branch of this monorepo, so a version derived from this
	// tree would have collided with a published one.
	changelog := readMetadataFile(t, "CHANGELOG.md")

	headings := regexp.MustCompile(`(?m)^## \[([^\]]+)\]`).FindAllStringSubmatch(changelog, -1)
	var released []string
	for _, match := range headings {
		if !strings.EqualFold(match[1], "Unreleased") {
			released = append(released, match[1])
		}
	}
	if len(released) == 0 {
		t.Fatal("no `## [version]` heading in CHANGELOG.md, so the check below proves nothing")
	}
	if released[0] != Version {
		t.Errorf("Version is %q but the newest released changelog entry is %q; "+
			"a partial bump leaves the User-Agent reporting the wrong release",
			Version, released[0])
	}
}
