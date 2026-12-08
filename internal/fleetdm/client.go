// Package fleetdm provides a Go client for the FleetDM API.

package fleetdm

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// MaxNameLength is the 255-character limit Fleet's varchar(255) columns impose.
// Fleet reports an overrun cleanly on some paths (fleet names, certificate
// authority names) but surfaces a raw MySQL "Error 1406 Data too long" on
// others (user names, label names and descriptions), so the provider validates
// the length at plan time instead.
//
// It is applied per attribute rather than to every name and description: a
// fleet description, for one, is not capped at 255 server-side, so validating
// it here would reject a value Fleet accepts.
const MaxNameLength = 255

// Client represents a FleetDM API client.
type Client struct {
	// BaseURL is the base URL for the FleetDM API.
	BaseURL string

	// APIKey is the API key used for authentication.
	APIKey string

	// HTTPClient is the HTTP client used for making requests.
	HTTPClient *http.Client

	// UserAgent is the user agent string sent with each request.
	UserAgent string

	// setupExperienceMu holds a *sync.Mutex per (teamID, platform) so the
	// read-modify-write pattern on PUT /setup_experience/software (a
	// replace-the-whole-list endpoint) is serialized across concurrent
	// Terraform resources within a single apply. Cross-process races
	// against the Fleet UI remain a user-facing concern — documented on
	// the install_during_setup attribute.
	setupExperienceMu sync.Map

	// serverVersionOverride stands in for the server's version when it
	// can't be read.
	serverVersionOverride string
	// versionMu guards cachedVersion, the server version once looked up.
	versionMu     sync.Mutex
	cachedVersion string
	// versionErr is a lookup refusal, kept so later calls don't repeat it.
	versionErr error
	// retryErr is the last transient lookup failure, reused until
	// versionRetryAfter has passed so waiting requests don't each repeat it.
	retryErr          error
	retryErrAt        time.Time
	versionRetryAfter time.Duration
	// versionUnknown records that the last version check assumed Fleet 4. It
	// isn't guarded by versionMu: the error path of the lookup itself reads it.
	versionUnknown atomic.Bool
}

// ClientConfig holds configuration options for creating a new Client.
type ClientConfig struct {
	// ServerAddress is the address of the FleetDM server (e.g., "https://fleet.example.com").
	ServerAddress string

	// APIKey is the API key for authentication.
	APIKey string

	// VerifyTLS determines whether to verify TLS certificates. Defaults to true.
	VerifyTLS bool

	// Timeout is the timeout for HTTP requests in seconds. Defaults to 30.
	Timeout int

	// ServerVersion (e.g. "4.95.0") is used when the server's version can't
	// be read, such as for tokens denied the version endpoint.
	ServerVersion string

	// pinVersion fixes the server version without a lookup, for this
	// package's tests.
	pinVersion string
}

// NewClient creates a new FleetDM API client.
func NewClient(config ClientConfig) (*Client, error) {
	if config.ServerAddress == "" {
		return nil, fmt.Errorf("server address is required")
	}

	if config.APIKey == "" {
		return nil, fmt.Errorf("API key is required")
	}

	// Ensure the server address has a scheme
	serverURL := config.ServerAddress
	if !strings.HasPrefix(serverURL, "http://") && !strings.HasPrefix(serverURL, "https://") {
		serverURL = "https://" + serverURL
	}

	// Parse and validate the URL
	parsedURL, err := url.Parse(serverURL)
	if err != nil {
		return nil, fmt.Errorf("invalid server address: %w", err)
	}

	baseURL := fmt.Sprintf("%s://%s/api/v1/fleet", parsedURL.Scheme, parsedURL.Host)

	serverVersion := strings.TrimSpace(config.ServerVersion)
	if serverVersion != "" {
		if major, _, ok := ParseMajorMinor(serverVersion); !ok || major < 1 {
			return nil, fmt.Errorf("invalid server version %q: expected a version like 4.95.0", config.ServerVersion)
		}
	}

	// Set default timeout
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 30
	}

	// Configure TLS. MinVersion is pinned rather than left to the Go default
	// so the negotiated version never depends on the toolchain's current
	// default, and so a server offering only TLS 1.0/1.1 is refused instead of
	// silently downgraded. This is the only tls.Config the client builds — the
	// same transport serves both the verify_tls=true and verify_tls=false
	// paths, so the floor applies either way.
	tlsConfig := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: !config.VerifyTLS, // #nosec G402 -- user-controlled provider config //nolint:gosec
	}

	transport := &http.Transport{
		TLSClientConfig: tlsConfig,
	}

	httpClient := &http.Client{
		Timeout:   time.Duration(timeout) * time.Second,
		Transport: transport,
	}

	return &Client{
		BaseURL:    baseURL,
		APIKey:     config.APIKey,
		HTTPClient: httpClient,
		UserAgent:  "terraform-provider-fleetdm",

		serverVersionOverride: serverVersion,
		cachedVersion:         config.pinVersion,
		versionRetryAfter:     30 * time.Second,
	}, nil
}

// APIError represents an error response from the FleetDM API.
type APIError struct {
	StatusCode int
	Message    string
	Errors     []ErrorDetail `json:"errors,omitempty"`
	// Hint, when set, is appended to the error to suggest a fix.
	Hint string `json:"-"`
}

// ErrorDetail represents a detailed error from the FleetDM API.
type ErrorDetail struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

func (e *APIError) Error() string {
	msg := e.message()
	if e.Hint != "" {
		msg += "\n\n" + e.Hint
	}
	return msg
}

func (e *APIError) message() string {
	if len(e.Errors) > 0 {
		var errMsgs []string
		for _, err := range e.Errors {
			errMsgs = append(errMsgs, fmt.Sprintf("%s: %s", err.Name, err.Reason))
		}
		return fmt.Sprintf("FleetDM API error (status %d): %s - %s", e.StatusCode, e.Message, strings.Join(errMsgs, "; "))
	}
	return fmt.Sprintf("FleetDM API error (status %d): %s", e.StatusCode, e.Message)
}

// apiError is newAPIError plus the client's hint for a Fleet 5 rejection.
func (c *Client) apiError(statusCode int, respBody []byte) *APIError {
	e := newAPIError(statusCode, respBody)
	c.upgradeHint(e, respBody)
	return e
}

// newAPIError builds an *APIError from a >=400 response, preferring Fleet's
// JSON {message, errors} envelope and falling back to the raw body when the
// response isn't JSON.
func newAPIError(statusCode int, respBody []byte) *APIError {
	apiErr := &APIError{
		StatusCode: statusCode,
		Message:    string(respBody),
	}

	var errResp struct {
		Message string        `json:"message"`
		Errors  []ErrorDetail `json:"errors"`
	}
	if json.Unmarshal(respBody, &errResp) == nil {
		if errResp.Message != "" {
			apiErr.Message = errResp.Message
		}
		apiErr.Errors = errResp.Errors
	}

	return apiErr
}

// maxResponseBytes caps how much of a JSON API response body the client will
// buffer. Without a cap, io.ReadAll grows without limit, so a compromised or
// misbehaving Fleet — or anything else answering on the configured server
// address — can drive the provider to exhaust memory during a plan or apply.
//
// The cap only has to clear the largest legitimate response Fleet produces.
// The biggest JSON envelopes in practice are full host, software and activity
// listings, which run to a few MB even on large deployments. The raw-content
// helpers that bypass doRequest (GetScriptContent, GetConfigProfileContent)
// apply the same cap through readResponseBody, and Fleet limits script and
// profile content server-side far below it. 100MiB leaves several orders of
// magnitude of headroom, which is why exceeding it is treated as a broken
// server rather than a limit worth tuning.
const maxResponseBytes = 100 << 20

// readResponseBody buffers a response body up to maxResponseBytes, returning
// an error rather than a truncated body when the server sends more.
func readResponseBody(body io.Reader) ([]byte, error) {
	return readResponseBodyLimit(body, maxResponseBytes)
}

// readResponseBodyLimit is readResponseBody with the cap injected, so the
// boundary can be tested without moving 100MiB through a test server. It reads
// one byte past the limit so "exactly at the limit" stays a success and only a
// genuine overrun fails.
func readResponseBodyLimit(body io.Reader, limit int) ([]byte, error) {
	buf, err := io.ReadAll(io.LimitReader(body, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	if len(buf) > limit {
		return nil, fmt.Errorf("response body exceeds the %d byte limit; refusing to buffer it", limit)
	}
	return buf, nil
}

// doRequest performs an HTTP request to the FleetDM API.
func (c *Client) doRequest(ctx context.Context, method, endpoint string, body interface{}, result interface{}) error {
	endpoint, err := c.fleetEndpoint(ctx, endpoint)
	if err != nil {
		return err
	}
	reqURL := c.BaseURL + endpoint

	var bodyReader io.Reader
	if body != nil {
		body, err = c.fleetJSONBody(ctx, body)
		if err != nil {
			return err
		}
		jsonBody, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("failed to marshal request body: %w", err)
		}
		bodyReader = bytes.NewBuffer(jsonBody)
	}

	req, err := http.NewRequestWithContext(ctx, method, reqURL, bodyReader)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to execute request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := readResponseBody(resp.Body)
	if err != nil {
		// Keep the status and endpoint: an oversize body aborts before
		// newAPIError runs, and a bare limit message gives the practitioner
		// nothing to locate the failing call with.
		return fmt.Errorf("HTTP %d from %s %s: %w", resp.StatusCode, method, endpoint, err)
	}

	if resp.StatusCode >= 400 {
		return c.apiError(resp.StatusCode, respBody)
	}

	if result != nil && len(respBody) > 0 {
		if err := json.Unmarshal(respBody, result); err != nil {
			return fmt.Errorf("failed to unmarshal response: %w", err)
		}
	}

	return nil
}

// Get performs a GET request to the specified endpoint.
func (c *Client) Get(ctx context.Context, endpoint string, params map[string]string, result interface{}) error {
	if len(params) > 0 {
		queryParams := url.Values{}
		for k, v := range params {
			if v != "" {
				queryParams.Add(k, v)
			}
		}
		if encoded := queryParams.Encode(); encoded != "" {
			endpoint = endpoint + "?" + encoded
		}
	}
	return c.doRequest(ctx, http.MethodGet, endpoint, nil, result)
}

// Post performs a POST request to the specified endpoint.
func (c *Client) Post(ctx context.Context, endpoint string, body interface{}, result interface{}) error {
	return c.doRequest(ctx, http.MethodPost, endpoint, body, result)
}

// Patch performs a PATCH request to the specified endpoint.
func (c *Client) Patch(ctx context.Context, endpoint string, body interface{}, result interface{}) error {
	return c.doRequest(ctx, http.MethodPatch, endpoint, body, result)
}

// Put performs a PUT request to the specified endpoint.
func (c *Client) Put(ctx context.Context, endpoint string, body interface{}, result interface{}) error {
	return c.doRequest(ctx, http.MethodPut, endpoint, body, result)
}

// Delete performs a DELETE request to the specified endpoint.
func (c *Client) Delete(ctx context.Context, endpoint string, body interface{}, result interface{}) error {
	return c.doRequest(ctx, http.MethodDelete, endpoint, body, result)
}

// PaginationMeta represents pagination metadata in API responses.
type PaginationMeta struct {
	HasPreviousResults bool `json:"has_previous_results"`
	HasNextResults     bool `json:"has_next_results"`
	TotalResults       int  `json:"total_results,omitempty"`
}
