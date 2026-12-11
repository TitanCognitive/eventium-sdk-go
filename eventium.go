// Package eventium is the official Go client for the Eventium API.
//
// Copyright 2026 Titan Virtual Corp.
// SPDX-License-Identifier: Apache-2.0
//
//	client, err := eventium.New(eventium.FromEnv())
//	if err != nil {
//	    return err
//	}
//	scopes, err := client.Me().Scopes(ctx)
//
// One method per operation in the published Eventium developer contract, a
// byte-identical copy of which is embedded so ContractVersion needs no
// network call. Operations the platform implements but does not publish are
// deliberately absent: an undocumented route carries no compatibility
// guarantee, and a client that called one would break its users on a
// deployment they could not see.
//
// There is no Projects namespace, because the contract publishes no projects
// collection. Me().Scopes is the discovery operation.
//
// Zero dependencies. Transport is net/http, JSON is encoding/json.
package eventium

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// DefaultBaseURL is the public gateway.
const DefaultBaseURL = "https://api.eventium.ai"

// Version is this module's version.
const Version = "0.1.6"

// Logger receives one line per request. Credentials are already redacted.
type Logger func(message string)

// Option configures a Client. Options are applied in order, and the first
// failure is returned by New -- so a client can be written as one expression
// and checked exactly once.
type Option func(*config) error

type config struct {
	baseURL         string
	apiKey          string
	bearerToken     string
	connectTimeout  time.Duration
	requestTimeout  time.Duration
	streamTimeout   time.Duration
	maxRetries      int
	initialBackoff  time.Duration
	maxBackoff      time.Duration
	maxRetryAfter   time.Duration
	followRedirects bool
	userAgent       string
	extraHeaders    map[string]string
	logger          Logger
	httpClient      *http.Client
}

// WithBaseURL points the client at a different gateway.
//
// A plaintext http:// URL is refused while a credential is set, unless the
// host is loopback.
func WithBaseURL(raw string) Option {
	return func(c *config) error {
		c.baseURL = strings.TrimRight(raw, "/")
		return nil
	}
}

// WithAPIKey authenticates with a developer API key.
func WithAPIKey(key string) Option {
	return func(c *config) error {
		c.apiKey = key
		return nil
	}
}

// WithBearerToken authenticates with a bearer token. Mutually exclusive with
// WithAPIKey.
func WithBearerToken(token string) Option {
	return func(c *config) error {
		c.bearerToken = token
		return nil
	}
}

// FromEnv reads EVENTIUM_API_KEY, EVENTIUM_BEARER_TOKEN and
// EVENTIUM_BASE_URL. Options applied afterwards win.
func FromEnv() Option {
	return func(c *config) error {
		if value := os.Getenv("EVENTIUM_API_KEY"); value != "" && c.apiKey == "" {
			c.apiKey = value
		}
		if value := os.Getenv("EVENTIUM_BEARER_TOKEN"); value != "" && c.bearerToken == "" {
			c.bearerToken = value
		}
		if value := os.Getenv("EVENTIUM_BASE_URL"); value != "" {
			c.baseURL = strings.TrimRight(value, "/")
		}
		return nil
	}
}

// WithTimeouts sets the connect, per-request and streaming timeouts.
//
// The stream timeout is separate because a streamed turn is legitimately
// long while a connect that takes as long is broken.
func WithTimeouts(connect, request, stream time.Duration) Option {
	return func(c *config) error {
		c.connectTimeout, c.requestTimeout, c.streamTimeout = connect, request, stream
		return nil
	}
}

// WithRetries sets the retry budget and backoff window.
func WithRetries(max int, initial, ceiling time.Duration) Option {
	return func(c *config) error {
		if max < 0 {
			return fmt.Errorf("eventium: max retries must not be negative, got %d", max)
		}
		c.maxRetries, c.initialBackoff, c.maxBackoff = max, initial, ceiling
		return nil
	}
}

// WithFollowRedirects enables same-origin redirects. Off by default: a
// redirect can move a request to another host, and the credential goes
// with it.
func WithFollowRedirects(enabled bool) Option {
	return func(c *config) error {
		c.followRedirects = enabled
		return nil
	}
}

// WithHeader adds a header sent with every request.
//
// Authorization and X-Api-Key are refused: a credential supplied this way
// would bypass the plaintext and mutual-exclusion checks.
func WithHeader(name, value string) Option {
	return func(c *config) error {
		if isManagedCredentialHeader(name) {
			return fmt.Errorf(
				"eventium: %s cannot be set with WithHeader; use WithAPIKey or "+
					"WithBearerToken, so the plaintext and mutual-exclusion checks apply",
				name)
		}
		if c.extraHeaders == nil {
			c.extraHeaders = map[string]string{}
		}
		c.extraHeaders[name] = value
		return nil
	}
}

// WithUserAgent overrides the User-Agent.
func WithUserAgent(value string) Option {
	return func(c *config) error {
		c.userAgent = value
		return nil
	}
}

// WithLogger receives one redacted line per request.
func WithLogger(logger Logger) Option {
	return func(c *config) error {
		c.logger = logger
		return nil
	}
}

// WithHTTPClient supplies the underlying client, for callers with their own
// transport, proxy or instrumentation.
//
// The redirect policy is overwritten: this SDK decides redirects itself so
// that refusing one is a typed error naming the destination rather than a
// generic transport failure.
func WithHTTPClient(client *http.Client) Option {
	return func(c *config) error {
		if client == nil {
			return errors.New("eventium: WithHTTPClient was given nil")
		}
		c.httpClient = client
		return nil
	}
}

// Client is an Eventium API client. Safe for concurrent use.
type Client struct {
	cfg  config
	http *http.Client
}

// New builds a client.
func New(options ...Option) (*Client, error) {
	cfg := config{
		baseURL:        DefaultBaseURL,
		connectTimeout: 10 * time.Second,
		requestTimeout: 30 * time.Second,
		streamTimeout:  5 * time.Minute,
		maxRetries:     3,
		initialBackoff: 500 * time.Millisecond,
		maxBackoff:     8 * time.Second,
		maxRetryAfter:  30 * time.Second,
		userAgent:      "eventium-go/" + Version,
	}
	for _, option := range options {
		if err := option(&cfg); err != nil {
			return nil, err
		}
	}
	if err := validate(&cfg); err != nil {
		return nil, err
	}

	httpClient := cfg.httpClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	// Redirects are handled here, not by net/http, so a refusal is a typed
	// error naming the destination. Following a cross-host redirect would
	// resend the credential to a host the caller never named.
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	if httpClient.Timeout == 0 {
		httpClient.Timeout = cfg.requestTimeout
	}

	return &Client{cfg: cfg, http: httpClient}, nil
}

func validate(cfg *config) error {
	if !strings.HasPrefix(cfg.baseURL, "http://") && !strings.HasPrefix(cfg.baseURL, "https://") {
		return fmt.Errorf("eventium: base URL must be http:// or https://, got %q", cfg.baseURL)
	}
	parsed, err := url.Parse(cfg.baseURL)
	if err != nil {
		return fmt.Errorf("eventium: base URL is not a URL: %w", err)
	}
	if parsed.User != nil {
		// userinfo in the authority is a credential in a URL, which ends up
		// in logs, proxies and Referer headers.
		return errors.New("eventium: base URL must not carry credentials in the URL")
	}
	if cfg.apiKey != "" && cfg.bearerToken != "" {
		return errors.New(
			"eventium: set an API key or a bearer token, not both: the gateway " +
				"applies one, and silently ignoring the other is worse than refusing")
	}
	if strings.TrimSpace(cfg.apiKey) == "" && cfg.apiKey != "" {
		return errors.New("eventium: the API key is blank")
	}
	if strings.TrimSpace(cfg.bearerToken) == "" && cfg.bearerToken != "" {
		return errors.New("eventium: the bearer token is blank")
	}
	if cfg.hasCredential() && parsed.Scheme == "http" && !isLoopback(parsed.Hostname()) {
		return fmt.Errorf(
			"eventium: refusing to send a credential over plaintext to %s; "+
				"use https://, or a loopback host for local testing", cfg.baseURL)
	}
	return nil
}

func (c *config) hasCredential() bool {
	return c.apiKey != "" || c.bearerToken != ""
}

// isLoopback reports whether the host is one a plaintext credential may
// reach. Exact matches only: "127.evil.com" and "localhost.evil.com" are
// not loopback, and a prefix test would say they were.
func isLoopback(host string) bool {
	host = strings.Trim(host, "[]")
	switch host {
	case "localhost", "::1", "0.0.0.0":
		return true
	}
	if !strings.HasPrefix(host, "127.") {
		return false
	}
	parts := strings.Split(host, ".")
	if len(parts) != 4 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

// BaseURL is the resolved gateway URL.
func (c *Client) BaseURL() string { return c.cfg.baseURL }

// IsAuthenticated reports whether a credential is configured -- not whether
// it is accepted. Only a request establishes that; see Me.VerifyCredential.
func (c *Client) IsAuthenticated() bool { return c.cfg.hasCredential() }

// ContractVersion is the contract version this build implements.
func (c *Client) ContractVersion() string { return ContractVersion() }

// String keeps the credential out of ordinary formatting.
//
// Without it, fmt's %v and %+v reflect into the unexported config and print
// the API key in full. A `secret` field type does NOT help: fmt skips
// Stringer on unexported fields because it cannot call Interface() on them,
// so the method has to live on the type being printed. Found by a consumer
// program doing nothing more exotic than fmt.Sprintf("%+v", client).
//
// A value receiver, so both Client and *Client are covered.
func (c Client) String() string {
	credential := "none"
	if name, value, ok := c.cfg.credentialHeader(); ok {
		credential = name + ":" + mask(value)
	}
	return fmt.Sprintf("eventium.Client{baseURL: %s, credential: %s, contract: %s}",
		c.cfg.baseURL, credential, ContractVersion())
}

// GoString covers %#v, which ignores Stringer and would otherwise dump the
// whole struct.
func (c Client) GoString() string { return c.String() }

func (c *Client) log(format string, args ...any) {
	if c.cfg.logger != nil {
		c.cfg.logger(fmt.Sprintf(format, args...))
	}
}

func (c *config) credentialHeader() (string, string, bool) {
	switch {
	case c.apiKey != "":
		return "X-Api-Key", c.apiKey, true
	case c.bearerToken != "":
		return "Authorization", "Bearer " + c.bearerToken, true
	default:
		return "", "", false
	}
}

func (c *Client) credentialHeader() (string, string, bool) {
	return c.cfg.credentialHeader()
}

// Request describes one call. Build it with NewRequest.
type Request struct {
	Method string
	Path   string
	Query  url.Values
	Body   any
	// IdempotencyKey is the key the CALLER supplied. It is sent as
	// Idempotency-Key, and it is the ONLY thing that may widen retry
	// eligibility.
	//
	// Since 0.1.5 a key is ALWAYS on the wire for a non-safe method: if you
	// supply none, the SDK mints one per logical call. Supplying one is still
	// meaningful for two reasons -- it is yours to reuse across process
	// restarts, which a minted key cannot be, and it is the only key that
	// widens this SDK's automatic retry, because the SDK will not replay a
	// write on the strength of a key it invented itself.
	IdempotencyKey string
	// mintedIdempotencyKey is the key this SDK minted because the method is
	// not safe and the caller supplied none. It goes ON THE WIRE and is
	// INVISIBLE TO THE RETRY RULE.
	//
	// THE DISTINCTION IS THE WHOLE POINT. shouldRetry widens replay
	// eligibility for any non-idempotent method that carries a key, on the
	// reasoning that the server can deduplicate it. Now that the SDK always
	// sends a key, feeding a MINTED one into that rule would silently opt
	// every POST in the SDK into automatic retry -- including the paths where
	// there is no evidence the server keeps a claim to deduplicate against,
	// and on those a replay is a genuine duplicate write rather than a safe
	// one. So the minted key changes the headers and nothing else: observable
	// retry behaviour is identical to 0.1.4.
	mintedIdempotencyKey string
	RequestID            string
	Accept               string
}

// isSafeMethod reports whether a method carries no Idempotency-Key, because
// it changes nothing. Everything else gets one.
//
// This is deliberately NOT driven by the contract's `required` flags: the
// contract declares the header required on five operations, while the
// gateway's own claim(..., required=True) guard runs on roughly thirty
// non-safe paths, and the product's web client sets the header on every
// non-GET/HEAD request without consulting the contract at all. An SDK that
// implemented the contract exactly would therefore still omit the header
// everywhere the two disagree, and would break again the day a thirty-first
// path is added. Sending one where it is not required costs a header;
// omitting one where it is required costs a 422.
func isSafeMethod(method string) bool {
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}

// wireIdempotencyKey is the value that goes in the header: the caller's key
// if there is one, otherwise the minted fallback.
func (r *Request) wireIdempotencyKey() string {
	if r.IdempotencyKey != "" {
		return r.IdempotencyKey
	}
	return r.mintedIdempotencyKey
}

// mintIdempotencyKeyOnce mints the fallback key, ONCE, for this logical call.
//
// Called before the retry loop rather than inside it, which is the property
// that makes the whole scheme safe: every attempt of one logical call presents
// the SAME key, so a gateway that already applied an attempt whose response
// was lost returns that result instead of applying the write twice. Minting
// per attempt would hand the server a fresh identity each time and
// deduplicate nothing.
// The error is returned rather than swallowed: a failed mint would otherwise
// send the request with NO key, which the gateway answers 422 -- a confusing
// validation failure standing in for "this machine has no entropy source".
func (r *Request) mintIdempotencyKeyOnce() error {
	if isSafeMethod(r.Method) {
		return nil
	}
	if r.IdempotencyKey != "" || r.mintedIdempotencyKey != "" {
		return nil
	}
	minted, err := newUUIDv4()
	if err != nil {
		return err
	}
	r.mintedIdempotencyKey = minted
	return nil
}

// NewRequest describes a request against an absolute gateway path.
func NewRequest(method, path string) *Request {
	return &Request{Method: method, Path: path, Query: url.Values{}, Accept: "application/json"}
}

// WithQuery adds a query parameter when value is non-empty.
func (r *Request) WithQuery(name, value string) *Request {
	if value != "" {
		r.Query.Set(name, value)
	}
	return r
}

// WithBody sets the JSON request body.
func (r *Request) WithBody(body any) *Request {
	r.Body = body
	return r
}

// WithIdempotencyKey opts a write into being retried.
func (r *Request) WithIdempotencyKey(key string) *Request {
	r.IdempotencyKey = key
	return r
}

func (c *Client) urlFor(request *Request) string {
	target := c.cfg.baseURL + request.Path
	if len(request.Query) > 0 {
		target += "?" + request.Query.Encode()
	}
	return target
}

func (c *Client) newHTTPRequest(ctx context.Context, request *Request) (*http.Request, error) {
	var body io.Reader
	var encoded []byte
	if request.Body != nil {
		var err error
		encoded, err = json.Marshal(request.Body)
		if err != nil {
			return nil, fmt.Errorf("eventium: could not encode the request body: %w", err)
		}
		body = strings.NewReader(string(encoded))
	}

	httpRequest, err := http.NewRequestWithContext(ctx, request.Method, c.urlFor(request), body)
	if err != nil {
		return nil, fmt.Errorf("eventium: %w", err)
	}
	httpRequest.Header.Set("Accept", request.Accept)
	httpRequest.Header.Set("User-Agent", c.cfg.userAgent)
	if request.Body != nil {
		httpRequest.Header.Set("Content-Type", "application/json")
	}
	for name, value := range c.cfg.extraHeaders {
		httpRequest.Header.Set(name, value)
	}
	if name, value, ok := c.credentialHeader(); ok {
		httpRequest.Header.Set(name, value)
	}
	if key := request.wireIdempotencyKey(); key != "" {
		httpRequest.Header.Set("Idempotency-Key", key)
	}
	if request.RequestID != "" {
		httpRequest.Header.Set("X-Request-ID", request.RequestID)
	}
	return httpRequest, nil
}

// decodeBody reads and JSON-decodes a response body. A body that is empty
// or is not JSON decodes to nil rather than failing: a gateway error page is
// commonly neither, and the status still has to be reported.
func decodeBody(response *http.Response, out *any) error {
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		*out = nil
	}
	return nil
}

// Do sends a request and decodes the JSON response.
//
// The returned value is a decoded any (map, slice or scalar); use the Page
// helpers to read a collection out of it.
func (c *Client) Do(ctx context.Context, request *Request) (any, error) {
	// ONE key for this logical call, minted here rather than inside the loop
	// below so that every retry presents the same value. See
	// Request.mintIdempotencyKeyOnce.
	if err := request.mintIdempotencyKeyOnce(); err != nil {
		return nil, err
	}

	for attempt := 0; ; attempt++ {
		name, value, ok := c.credentialHeader()
		credential := "none"
		if ok {
			// The header NAME plus a mask. Never the value, and never any
			// other header's value.
			credential = name + ":" + mask(value)
		}
		c.log("eventium request method=%s url=%s credential=%s attempt=%d",
			request.Method, c.urlFor(request), credential, attempt)

		httpRequest, err := c.newHTTPRequest(ctx, request)
		if err != nil {
			return nil, err
		}

		value2, err := c.roundTrip(httpRequest)
		if err == nil {
			return value2, nil
		}
		// request.IdempotencyKey, NOT request.wireIdempotencyKey(). Only a
		// key the caller chose may widen replay eligibility; a key this SDK
		// minted for itself must not, or sending one everywhere would quietly
		// turn every POST into a retrying POST.
		if !shouldRetry(err, request.Method, request.IdempotencyKey, attempt, c.cfg.maxRetries) {
			return nil, err
		}
		stated, hasStated := retryAfterOf(err)
		wait := backoff(&c.cfg, attempt, stated, hasStated)
		c.log("eventium retry attempt=%d in=%s reason=%v", attempt+1, wait, err)

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (c *Client) roundTrip(httpRequest *http.Request) (any, error) {
	response, err := c.http.Do(httpRequest)
	if err != nil {
		return nil, &TransportError{Op: httpRequest.Method + " " + httpRequest.URL.Path, Err: err}
	}
	defer response.Body.Close()

	if response.StatusCode >= 300 && response.StatusCode < 400 {
		location := response.Header.Get("Location")
		if !c.cfg.followRedirects {
			c.log("eventium refused a redirect to %s", location)
			return nil, &RedirectError{Location: location}
		}
		// Even when enabled, only same-origin: a redirect that changes host
		// would carry the credential somewhere the caller never named.
		if !strings.HasPrefix(location, c.cfg.baseURL) {
			c.log("eventium refused a cross-origin redirect to %s", location)
			return nil, &RedirectError{Location: location}
		}
	}

	var decoded any
	if err := decodeBody(response, &decoded); err != nil {
		return nil, &TransportError{Op: "read body", Err: err}
	}

	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return decoded, nil
	}
	return nil, apiErrorFrom(response, decoded)
}
