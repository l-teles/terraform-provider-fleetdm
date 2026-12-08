package fleetdm

import (
	"context"
	"fmt"
	"strconv"
	"strings"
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

// ServerVersion returns the Fleet version the client targets: the configured
// override when set, otherwise the server's reported version. A successful
// lookup is cached for the client's lifetime; a failed one is retried.
func (c *Client) ServerVersion(ctx context.Context) (string, error) {
	if c.serverVersionOverride != "" {
		return c.serverVersionOverride, nil
	}
	c.versionMu.Lock()
	defer c.versionMu.Unlock()
	if c.cachedVersion != "" {
		return c.cachedVersion, nil
	}
	v, err := c.GetVersion(ctx)
	if err != nil {
		return "", err
	}
	c.cachedVersion = v.Version
	return c.cachedVersion, nil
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

// isFleet5 reports whether the server runs Fleet 5 or later. Fleet 5 rejects
// many Fleet 4 request keys and paths, and Fleet 4 doesn't know their
// replacements, so an unknown version is an error rather than a guess.
func (c *Client) isFleet5(ctx context.Context) (bool, error) {
	v, err := c.ServerVersion(ctx)
	if err != nil {
		return false, fmt.Errorf("could not determine the Fleet server version, which decides the API "+
			"shape to use (an API-only user needs the \"Get Fleet version\" endpoint allowed; or set the "+
			"provider's server_version): %w", err)
	}
	major, _, ok := ParseMajorMinor(v)
	if !ok || major < 1 {
		return false, fmt.Errorf("the Fleet server reported version %q, which doesn't say whether it is "+
			"Fleet 4 or Fleet 5; set the provider's server_version", v)
	}
	return major >= 5, nil
}

// fleetIDKey returns the name Fleet expects for a fleet ID parameter: Fleet 5
// rejects "team_id", and Fleet 4 requests keep the name they always used.
func (c *Client) fleetIDKey(ctx context.Context) (string, error) {
	five, err := c.isFleet5(ctx)
	if err != nil {
		return "", err
	}
	if five {
		return "fleet_id", nil
	}
	return "team_id", nil
}
