// When a request may be sent again, and how long to wait.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// The rule that matters is the second one. A non-idempotent request that
// failed TRANSIENTLY may already have been applied -- the gateway could have
// processed it and lost the response -- so replaying it risks a silent
// duplicate. A duplicate is worse than a visible error, so this SDK does not
// retry one unless the caller supplied an idempotency key or the server
// itself said retryable: true.

package eventium

import (
	"math/rand"
	"strings"
	"time"
)

func isIdempotent(method string) bool {
	switch strings.ToUpper(method) {
	case "GET", "HEAD", "OPTIONS", "PUT", "DELETE":
		return true
	}
	return false
}

func shouldRetry(err error, method, idempotencyKey string, attempt, maxRetries int) bool {
	if attempt >= maxRetries {
		return false
	}
	if !IsRetryable(err) {
		return false
	}
	if isIdempotent(method) || idempotencyKey != "" {
		return true
	}
	// Non-idempotent, no key: only an explicit server statement unlocks a
	// replay. An inferred retryable is this SDK's guess, and a guess is not
	// a good enough reason to risk applying a write twice.
	if apiErr, ok := AsAPIError(err); ok {
		return apiErr.RetryableStated && apiErr.Retryable
	}
	return false
}

// backoff returns how long to wait before the next attempt.
//
// Full jitter: uniform over [0, capped exponential] rather than
// capped/2 + jitter. Full jitter spreads a thundering herd properly; the
// half-and-jitter variant leaves every client waking in the same half of the
// window.
func backoff(cfg *config, attempt int, stated time.Duration, hasStated bool) time.Duration {
	if hasStated {
		// Honoured, but capped: a mistaken or hostile Retry-After must not
		// be able to park a caller for an hour.
		if stated < 0 {
			return 0
		}
		if stated > cfg.maxRetryAfter {
			return cfg.maxRetryAfter
		}
		return stated
	}
	ceiling := cfg.initialBackoff
	for i := 0; i < attempt && ceiling < cfg.maxBackoff; i++ {
		ceiling *= 2
	}
	if ceiling > cfg.maxBackoff {
		ceiling = cfg.maxBackoff
	}
	if ceiling <= 0 {
		return 0
	}
	return time.Duration(rand.Int63n(int64(ceiling) + 1))
}
