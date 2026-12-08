package fleetdm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// VersionInfo represents FleetDM server version information.
type VersionInfo struct {
	Version   string `json:"version"`
	Branch    string `json:"branch"`
	Revision  string `json:"revision"`
	GoVersion string `json:"go_version"`
	BuildDate string `json:"build_date"`
	BuildUser string `json:"build_user"`
}

// GetVersion retrieves the version information from the FleetDM server.
func (c *Client) GetVersion(ctx context.Context) (*VersionInfo, error) {
	var version VersionInfo
	err := c.Get(ctx, "/version", nil, &version)
	if err != nil {
		return nil, fmt.Errorf("failed to get version: %w", err)
	}
	return &version, nil
}

// ServerVersion returns the Fleet version the client targets. The server's
// reported version wins, so a wrong override can't switch the API shape; the
// override is used only when the server can't be asked or reports no usable
// version. A usable version is cached for the client's lifetime, and so is a
// refusal (401, 403 or 404) or an unusable version; other failures are
// retried once versionRetryAfter has passed.
func (c *Client) ServerVersion(ctx context.Context) (string, error) {
	c.versionMu.Lock()
	defer c.versionMu.Unlock()
	var lookupErr error
	if c.cachedVersion == "" && c.versionErr == nil {
		if c.retryErr != nil && time.Since(c.retryErrAt) < c.versionRetryAfter {
			lookupErr = c.retryErr
		} else {
			v, err := c.GetVersion(ctx)
			c.retryErr = nil
			switch {
			case err == nil:
				if major, _, ok := ParseMajorMinor(v.Version); ok && major >= 1 {
					c.cachedVersion = v.Version
				} else {
					c.versionErr = fmt.Errorf("the Fleet server reported version %q", v.Version)
				}
			case isRefusal(err):
				c.versionErr = err
			default:
				c.retryErr, c.retryErrAt, lookupErr = err, time.Now(), err
			}
		}
	}
	switch {
	case c.cachedVersion != "":
		return c.cachedVersion, nil
	case c.serverVersionOverride != "":
		return c.serverVersionOverride, nil
	case c.versionErr != nil:
		return "", c.versionErr
	}
	return "", lookupErr
}

// isRefusal reports whether err is a 401, 403 or 404 from Fleet.
func isRefusal(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized ||
		apiErr.StatusCode == http.StatusForbidden || apiErr.StatusCode == http.StatusNotFound)
}

// ParseMajorMinor reads the major and minor numbers from "4.93.0",
// "v4.93.0-rc1" and the like.
func ParseMajorMinor(version string) (major, minor int64, ok bool) {
	parts := strings.SplitN(strings.TrimPrefix(strings.TrimSpace(version), "v"), ".", 3)
	if len(parts) < 2 {
		return 0, 0, false
	}
	major, err1 := strconv.ParseInt(parts[0], 10, 64)
	minor, err2 := strconv.ParseInt(parts[1], 10, 64)
	return major, minor, err1 == nil && err2 == nil
}

// isFleet5 reports whether the server runs Fleet 5 or later. When the version
// can't be read or parsed, it assumes Fleet 4: that keeps Fleet 4 servers
// working as before, and on Fleet 5 the Fleet 4 requests fail with a 410 or
// 422 that names the change, which upgradeHint points at server_version.
func (c *Client) isFleet5(ctx context.Context) bool {
	v, err := c.ServerVersion(ctx)
	if err == nil {
		if major, _, ok := ParseMajorMinor(v); ok && major >= 1 {
			c.versionUnknown.Store(false)
			return major >= 5
		}
	}
	c.versionUnknown.Store(true)
	return false
}

// fleet5FromServer reports whether the server itself reported Fleet 5 or
// later, as opposed to the server_version override saying so.
func (c *Client) fleet5FromServer() bool {
	c.versionMu.Lock()
	defer c.versionMu.Unlock()
	major, _, ok := ParseMajorMinor(c.cachedVersion)
	return ok && major >= 5
}

// fleetIDKey returns the name Fleet expects for a fleet ID parameter: Fleet 5
// rejects "team_id", and Fleet 4 requests keep the name they always used.
func (c *Client) fleetIDKey(ctx context.Context) string {
	if c.isFleet5(ctx) {
		return "fleet_id"
	}
	return "team_id"
}

// fleet5UpgradeMarker is part of the link in Fleet 5's errors for a removed
// Fleet 4 key or path.
const fleet5UpgradeMarker = "fleet-5-upgrade"

// upgradeHint explains a Fleet 5 rejection of a Fleet 4 request that was sent
// because the server version couldn't be read.
func (c *Client) upgradeHint(e *APIError, body []byte) {
	if e.StatusCode != http.StatusGone && e.StatusCode != http.StatusUnprocessableEntity {
		return
	}
	if c.versionUnknown.Load() && bytes.Contains(body, []byte(fleet5UpgradeMarker)) {
		e.Hint = "The provider couldn't read the Fleet server version and sent a Fleet 4 request. " +
			"If this server runs Fleet 5, check that this API user may call the \"Get Fleet version\" " +
			"endpoint, or set the provider's server_version."
	}
}
