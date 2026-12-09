// One error type over three wire dialects.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
// The gateway speaks three and documents one:
//
//  1. eventium.error.v1 -- {"error": {"code", "message", "retryable", ...}},
//     the documented envelope.
//  2. A flat {"error": "Invalid API key"}, produced by the credential layer
//     before any handler runs. Every 401 looks like this.
//  3. The framework's own {"code": 405, "message": ...} for an unrouted path.
//
// A client that understands only the documented envelope reports every
// authentication failure as "unknown error".

package eventium

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// APIError is a non-2xx response, normalised.
type APIError struct {
	StatusCode int
	// Code is the server's code, or a synthetic HTTP_<status>.
	Code    string
	Message string
	// Retryable reports whether a retry may succeed. Read it together with
	// RetryableStated: the gateway answers 503 both for a transient failure
	// and for a permanently closed entitlement gate, so this is only
	// trustworthy when the server actually said it.
	Retryable bool
	// RetryableStated is true when the SERVER said so, false when this SDK
	// inferred it from the status.
	RetryableStated bool
	RequestID       string
	// Capability is the capability a 403 named, if it named one.
	Capability    string
	RetryAfter    time.Duration
	hasRetryAfter bool
	// Details is the remaining error object, with secrets redacted.
	Details map[string]any
}

func (e *APIError) Error() string {
	text := fmt.Sprintf("eventium: [%d %s] %s", e.StatusCode, e.Code, e.Message)
	if e.RequestID != "" {
		text += " (request_id=" + e.RequestID + ")"
	}
	return text
}

// TransportError means no HTTP response was produced.
type TransportError struct {
	Op  string
	Err error
}

func (e *TransportError) Error() string {
	return fmt.Sprintf("eventium: %s failed before a response arrived: %v", e.Op, e.Err)
}
func (e *TransportError) Unwrap() error { return e.Err }

// RedirectError means a redirect was refused. Following it would have sent
// the credential to a host the caller never named.
type RedirectError struct{ Location string }

func (e *RedirectError) Error() string {
	return fmt.Sprintf("eventium: refused a redirect to %s", e.Location)
}

// StreamError means a stream failed after its 200. A 200 is not a completed
// turn.
type StreamError struct{ Message string }

func (e *StreamError) Error() string { return "eventium: " + e.Message }

// AsAPIError returns the APIError in err, if there is one.
func AsAPIError(err error) (*APIError, bool) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr, true
	}
	return nil, false
}

// IsRetryable reports whether retrying err could help. Transport failures
// qualify; an API error answers for itself.
func IsRetryable(err error) bool {
	if apiErr, ok := AsAPIError(err); ok {
		return apiErr.Retryable
	}
	var transport *TransportError
	return errors.As(err, &transport)
}

func retryAfterOf(err error) (time.Duration, bool) {
	if apiErr, ok := AsAPIError(err); ok && apiErr.hasRetryAfter {
		return apiErr.RetryAfter, true
	}
	return 0, false
}

// statusIsRetryable lists the statuses this SDK retries when the server made
// no statement.
//
// 503 is here, and that is exactly why RetryableStated exists: a 503 from a
// fail-closed entitlement gate is permanent, and only the server can say
// which kind it is.
func statusIsRetryable(status int) bool {
	switch status {
	case 408, 425, 429, 500, 502, 503, 504:
		return true
	}
	return false
}

func apiErrorFrom(response *http.Response, decoded any) *APIError {
	err := &APIError{
		StatusCode: response.StatusCode,
		RequestID:  response.Header.Get("X-Request-ID"),
	}

	body, _ := decoded.(map[string]any)
	switch inner := body["error"].(type) {
	case map[string]any:
		// Dialect 1: the documented envelope.
		err.Code, _ = inner["code"].(string)
		err.Message, _ = inner["message"].(string)
		if stated, ok := inner["retryable"].(bool); ok {
			err.Retryable, err.RetryableStated = stated, true
		}
		err.Capability, _ = inner["capability"].(string)
		if err.RequestID == "" {
			err.RequestID, _ = inner["request_id"].(string)
		}
		if seconds, ok := inner["retry_after"].(float64); ok {
			err.RetryAfter, err.hasRetryAfter = time.Duration(seconds*float64(time.Second)), true
		}
		err.Details = redactBody(inner)
	case string:
		// Dialect 2: the flat credential-layer string.
		err.Message = inner
	default:
		// Dialect 3: the framework's own shape. Its "code" is an integer
		// status, not a string code, so it is not used as one -- that would
		// produce codes like "405" that collide with nothing and mean
		// nothing.
		err.Message, _ = body["message"].(string)
	}

	if !err.hasRetryAfter {
		if header := response.Header.Get("Retry-After"); header != "" {
			// Only delta-seconds. The HTTP-date form is ignored on purpose:
			// acting on an absolute timestamp means trusting the client
			// clock, and a skewed clock turns a polite wait into a hot loop.
			if seconds, parseErr := strconv.ParseFloat(header, 64); parseErr == nil {
				err.RetryAfter, err.hasRetryAfter = time.Duration(seconds*float64(time.Second)), true
			}
		}
	}
	if err.Message == "" {
		err.Message = fmt.Sprintf("HTTP %d", response.StatusCode)
	}
	if err.Code == "" {
		err.Code = fmt.Sprintf("HTTP_%d", response.StatusCode)
	}
	if !err.RetryableStated {
		err.Retryable = statusIsRetryable(response.StatusCode)
	}
	return err
}
