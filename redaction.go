// Secret redaction for logs and error text.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// A secret is redacted by WHERE it appears, not by trying to recognise it:
// an allow-list of body fields is a fixed, auditable set, whereas a pattern
// that spots "things that look like keys" fails open the first time the
// format changes.
//
// There is no header list here. This client logs no header value at all,
// which is stronger than redacting a set of known names -- a header this
// package has never heard of still cannot leak. The narrower question of
// which headers a caller may not SET is managedCredentialHeaders, and it is
// deliberately only the two this SDK sends itself, matching the Python, C
// and Rust SDKs.

package eventium

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const redacted = "[REDACTED]"

// secretBodyKeys are the JSON keys whose value is never printed, lower-case.
// The same list every official Eventium SDK uses: a value redacted in one
// language must be redacted in all of them.
var secretBodyKeys = map[string]bool{
	"key":            true,
	"api_key":        true,
	"apikey":         true,
	"secret":         true,
	"client_secret":  true,
	"signing_secret": true,
	"password":       true,
	"new_password":   true,
	"token":          true,
	"access_token":   true,
	"refresh_token":  true,
	"id_token":       true,
	"authorization":  true,
	"session":        true,
}

// managedCredentialHeaders are the two headers this SDK sets itself, and so
// the two a caller may not set through WithHeader.
var managedCredentialHeaders = map[string]bool{
	"authorization": true,
	"x-api-key":     true,
}

func isManagedCredentialHeader(name string) bool {
	return managedCredentialHeaders[strings.ToLower(name)]
}

// mask renders a known credential as a short, non-reusable fingerprint.
//
// The length is kept because "the key I configured is 0 characters long" is
// the single most common cause of a 401, and it cannot be read off a fully
// blanked value.
func mask(value string) string {
	const keep = 4
	count := utf8.RuneCountInString(value)
	if count == 0 {
		return "[empty]"
	}
	if count <= keep {
		return fmt.Sprintf("[redacted, len=%d]", count)
	}
	runes := []rune(value)
	return fmt.Sprintf("%s...[redacted, len=%d]", string(runes[:keep]), count)
}

// redactBody replaces the value of every secret key, at any depth.
func redactBody(value map[string]any) map[string]any {
	out := make(map[string]any, len(value))
	for key, inner := range value {
		if secretBodyKeys[strings.ToLower(key)] {
			out[key] = redacted
			continue
		}
		out[key] = redactAny(inner)
	}
	return out
}

func redactAny(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return redactBody(typed)
	case []any:
		// Arrays are walked too. A list of credential objects is exactly
		// the shape the API-keys listing returns, so stopping at the top
		// level would redact nothing on the one response that most needs it.
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = redactAny(item)
		}
		return out
	default:
		return value
	}
}
