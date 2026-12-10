// Module path SETTLED 2026-12-09 (OD-5 resolved, owner directive): the Go SDK
// is distributed from GitHub, so the module path IS a github.com path the
// toolchain can `go get` directly. No vanity eventium.ai/sdk path and no
// go-import meta tag -- that route needed apex DNS nobody committed to, and the
// GitHub path needs nothing. A Go module path is its import path and a one-way
// door for consumers, which is why the name was pinned before the first tag.
//
// The whole SDK is deliberately ONE package in the module root, so the path
// lives in exactly this line plus the example imports; there are no
// intra-module imports to rewrite.
module github.com/TitanCognitive/eventium-sdk-go

go 1.22

// v0.1.0 embedded a superseded contract and should not be selected; it is
// replaced by v0.1.1, which pins the current contract. Retracted so the
// module proxy does not resolve a stale release. The reason is kept generic
// on purpose: a retraction notice is public.
retract v0.1.0
