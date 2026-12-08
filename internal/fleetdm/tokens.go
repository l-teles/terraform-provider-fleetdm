package fleetdm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// ABMToken represents an Apple Business Manager token in FleetDM.
type ABMToken struct {
	ID               int    `json:"id"`
	AppleID          string `json:"apple_id"`
	OrganizationName string `json:"org_name"`
	MDMServerURL     string `json:"mdm_server_url,omitempty"`
	RenewDate        string `json:"renew_date,omitempty"`
	TermsExpired     bool   `json:"terms_expired,omitempty"`
	// TokenInvalid reports that Apple rejected the token itself (revoked,
	// invalid signature, or a server-side error), as opposed to TermsExpired
	// which means the Apple Business terms need re-accepting. Fleet 4.91+.
	TokenInvalid bool `json:"token_invalid,omitempty"`
	// The default fleet per platform. Fleet reports each as an object,
	// "macos_fleet" (Fleet 5) or "macos_team" (Fleet 4, which sends both).
	MacOSTeamID    *int   `json:"-"`
	IOSTeamID      *int   `json:"-"`
	IPadOSTeamID   *int   `json:"-"`
	MacOSTeamName  string `json:"-"`
	IOSTeamName    string `json:"-"`
	IPadOSTeamName string `json:"-"`
}

// abmTokenFleet is a token's default fleet for one platform.
type abmTokenFleet struct {
	Name    string `json:"name"`
	FleetID *int   `json:"fleet_id"`
	TeamID  *int   `json:"team_id"`
}

// UnmarshalJSON decodes the default fleets from either the Fleet 5 or the
// Fleet 4 key, preferring Fleet 5's.
func (t *ABMToken) UnmarshalJSON(data []byte) error {
	type plain ABMToken
	var wire struct {
		plain
		MacOSFleet  *abmTokenFleet `json:"macos_fleet"`
		IOSFleet    *abmTokenFleet `json:"ios_fleet"`
		IPadOSFleet *abmTokenFleet `json:"ipados_fleet"`
		MacOSTeam   *abmTokenFleet `json:"macos_team"`
		IOSTeam     *abmTokenFleet `json:"ios_team"`
		IPadOSTeam  *abmTokenFleet `json:"ipados_team"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*t = ABMToken(wire.plain)
	t.MacOSTeamID, t.MacOSTeamName = pickABMFleet(wire.MacOSFleet, wire.MacOSTeam)
	t.IOSTeamID, t.IOSTeamName = pickABMFleet(wire.IOSFleet, wire.IOSTeam)
	t.IPadOSTeamID, t.IPadOSTeamName = pickABMFleet(wire.IPadOSFleet, wire.IPadOSTeam)
	return nil
}

func pickABMFleet(fleet, team *abmTokenFleet) (*int, string) {
	f := fleet
	if f == nil {
		f = team
	}
	if f == nil {
		return nil, ""
	}
	if f.FleetID != nil {
		return f.FleetID, f.Name
	}
	return f.TeamID, f.Name
}

// listABMTokensResponse is the API response for listing ABM tokens. Fleet 4.87
// renamed the response key to "ab_tokens"; both keys are decoded and resolved.
type listABMTokensResponse struct {
	ABTokens  []ABMToken `json:"ab_tokens"`
	ABMTokens []ABMToken `json:"abm_tokens"`
}

// resolve returns the token list, preferring the new "ab_tokens" key
// and falling back to "abm_tokens".
func (r *listABMTokensResponse) resolve() []ABMToken {
	if len(r.ABTokens) > 0 {
		return r.ABTokens
	}
	return r.ABMTokens
}

// ListABMTokens retrieves all Apple Business (formerly Apple Business Manager)
// tokens. Fleet 4.87 deprecated GET /abm_tokens in favor of GET /ab_tokens, so
// the new path is tried first with a fallback to the legacy path on 404 to
// keep supporting Fleet >= 4.82.
func (c *Client) ListABMTokens(ctx context.Context) ([]ABMToken, error) {
	var response listABMTokensResponse
	err := c.Get(ctx, "/ab_tokens", nil, &response)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == 404 {
			response = listABMTokensResponse{}
			err = c.Get(ctx, "/abm_tokens", nil, &response)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("failed to list ABM tokens: %w", err)
	}
	return response.resolve(), nil
}

// VPPToken represents a Volume Purchase Program token in FleetDM.
type VPPToken struct {
	ID               int    `json:"id"`
	OrganizationName string `json:"org_name"`
	Location         string `json:"location,omitempty"`
	RenewDate        string `json:"renew_date,omitempty"`
	CountryCode      string `json:"country_code,omitempty"`
	CreatedAt        string `json:"created_at,omitempty"`
	// Teams is nil when the token is assigned to no team and empty when it is
	// assigned to all teams. Fleet 5 reports it as "fleets".
	Teams []VPPTokenTeam `json:"-"`
}

// VPPTokenTeam is a team a VPP token is assigned to. Team 0 is "Unassigned"
// ("No team" before Fleet 5).
type VPPTokenTeam struct {
	ID   int64  `json:"-"`
	Name string `json:"name"`
}

// UnmarshalJSON reads the ID from "fleet_id" (Fleet 5) or "team_id" (Fleet 4).
func (t *VPPTokenTeam) UnmarshalJSON(data []byte) error {
	var wire struct {
		FleetID *int64 `json:"fleet_id"`
		TeamID  *int64 `json:"team_id"`
		Name    string `json:"name"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	t.Name = wire.Name
	switch {
	case wire.FleetID != nil:
		t.ID = *wire.FleetID
	case wire.TeamID != nil:
		t.ID = *wire.TeamID
	}
	return nil
}

// UnmarshalJSON reads the token's fleets from "fleets" (Fleet 5, also sent by
// Fleet 4) or "teams", keeping null (no fleet) apart from [] (all fleets).
func (t *VPPToken) UnmarshalJSON(data []byte) error {
	type plain VPPToken
	var wire struct {
		plain
		Fleets json.RawMessage `json:"fleets"`
		Teams  json.RawMessage `json:"teams"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*t = VPPToken(wire.plain)
	raw := wire.Fleets
	if raw == nil {
		raw = wire.Teams
	}
	if raw == nil {
		return nil
	}
	return json.Unmarshal(raw, &t.Teams)
}

// listVPPTokensResponse is the API response for listing VPP tokens.
type listVPPTokensResponse struct {
	VPPTokens []VPPToken `json:"vpp_tokens"`
}

// ListVPPTokens retrieves all VPP tokens.
func (c *Client) ListVPPTokens(ctx context.Context) ([]VPPToken, error) {
	var response listVPPTokensResponse
	err := c.Get(ctx, "/vpp_tokens", nil, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to list VPP tokens: %w", err)
	}
	return response.VPPTokens, nil
}
