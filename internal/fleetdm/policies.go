package fleetdm

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

// PolicyAutomationSoftware echoes the install_software automation attached to a policy.
//
// SoftwarePackageID (Fleet 4.92+) is the package of the title the policy
// installs; nil for VPP-backed titles.
type PolicyAutomationSoftware struct {
	Name              string `json:"name,omitempty"`
	SoftwareTitleID   int    `json:"software_title_id"`
	SoftwarePackageID *int64 `json:"software_package_id,omitempty"`
}

// UnmarshalJSON also accepts the legacy `software_installer_id` key: Fleet
// declares the field under that name with a `renameto:"software_package_id"`
// tag, so a response may carry either key. The new name wins.
func (s *PolicyAutomationSoftware) UnmarshalJSON(b []byte) error {
	type plain PolicyAutomationSoftware
	var aux struct {
		plain
		LegacySoftwareInstallerID *int64 `json:"software_installer_id,omitempty"`
	}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	*s = PolicyAutomationSoftware(aux.plain)
	if s.SoftwarePackageID == nil {
		s.SoftwarePackageID = aux.LegacySoftwareInstallerID
	}
	return nil
}

// PolicyAutomationProfile echoes the resend_configuration_profile automation
// attached to a policy (Fleet 4.92+).
type PolicyAutomationProfile struct {
	ProfileUUID string `json:"profile_uuid"`
	Name        string `json:"name"`
}

// PolicyAutomationPatchSoftware echoes the patch_software target of a patch policy.
type PolicyAutomationPatchSoftware struct {
	Name            string `json:"name,omitempty"`
	DisplayName     string `json:"display_name,omitempty"`
	SoftwareTitleID int    `json:"software_title_id"`
}

// PolicyAutomationScript echoes the run_script automation attached to a policy.
type PolicyAutomationScript struct {
	Name string `json:"name,omitempty"`
	ID   int    `json:"id"`
}

// PolicyLabel is the per-label echo Fleet returns inside labels_include_any,
// labels_exclude_any, labels_include_all and labels_exclude_all on policy
// responses. Note the request side uses `[]string` of label names — the API
// is asymmetric here, so this struct is response-only.
//
// Fleet populates ID on create/get responses but returns 0 for it on PATCH
// responses, so only Name is dependable across every endpoint.
type PolicyLabel struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Policy represents a FleetDM policy.
type Policy struct {
	ID                           int                            `json:"id,omitempty"`
	Name                         string                         `json:"name"`
	Description                  string                         `json:"description,omitempty"`
	Query                        string                         `json:"query"`
	Critical                     bool                           `json:"critical"`
	Resolution                   string                         `json:"resolution,omitempty"`
	Platform                     string                         `json:"platform,omitempty"`
	TeamID                       *int                           `json:"team_id,omitempty"`
	AuthorID                     int                            `json:"author_id,omitempty"`
	AuthorName                   string                         `json:"author_name,omitempty"`
	AuthorEmail                  string                         `json:"author_email,omitempty"`
	PassingHostCount             int                            `json:"passing_host_count,omitempty"`
	FailingHostCount             int                            `json:"failing_host_count,omitempty"`
	Type                         string                         `json:"type,omitempty"`
	LabelsIncludeAny             []PolicyLabel                  `json:"labels_include_any,omitempty"`
	LabelsExcludeAny             []PolicyLabel                  `json:"labels_exclude_any,omitempty"`
	LabelsIncludeAll             []PolicyLabel                  `json:"labels_include_all,omitempty"`
	LabelsExcludeAll             []PolicyLabel                  `json:"labels_exclude_all,omitempty"`
	CalendarEventsEnabled        bool                           `json:"calendar_events_enabled"`
	ConditionalAccessEnabled     bool                           `json:"conditional_access_enabled"`
	AutomationType               *string                        `json:"automation_type,omitempty"` // Fleet 5+
	Hidden                       bool                           `json:"hidden"`
	ContinuousAutomationsEnabled bool                           `json:"continuous_automations_enabled"`
	PatchWhenClosed              bool                           `json:"patch_when_closed"`
	NotifyBeforePatching         bool                           `json:"notify_before_patching"`
	PatchDeadline                bool                           `json:"patch_deadline"`
	FleetMaintained              bool                           `json:"fleet_maintained"`
	HostCountUpdatedAt           *string                        `json:"host_count_updated_at"`
	CreatedAt                    string                         `json:"created_at,omitempty"`
	UpdatedAt                    string                         `json:"updated_at,omitempty"`
	InstallSoftware              *PolicyAutomationSoftware      `json:"install_software,omitempty"`
	RunScript                    *PolicyAutomationScript        `json:"run_script,omitempty"`
	PatchSoftware                *PolicyAutomationPatchSoftware `json:"patch_software,omitempty"`
	ResendConfigurationProfile   *PolicyAutomationProfile       `json:"resend_configuration_profile,omitempty"`
}

// ListPoliciesResponse represents the response from the list policies endpoint.
//
// There is deliberately no Meta field: unlike most Fleet list endpoints,
// /global/policies and /fleets/{id}/policies return no meta envelope, so
// has_next_results is not available to page on. Decoding one anyway would
// invite another has_next_results-driven page walk, which silently truncates
// here — see ListPolicies for the endpoint's actual pagination contract.
type ListPoliciesResponse struct {
	Policies []Policy `json:"policies"`
}

// GetPolicyResponse represents the response from the get policy endpoint.
type GetPolicyResponse struct {
	Policy Policy `json:"policy"`
}

// CreatePolicyRequest represents the request to create a policy.
//
// Query uses omitempty so it can be left unset for patch policies
// (Fleet rejects `query` together with `type=patch`).
//
// ContinuousAutomationsEnabled also uses omitempty. Fleet only honors the
// field on fleet-scoped policies: a global create silently discards it (the
// response echoes false), and a global PATCH carrying `true` is rejected with
// `"All fleets" policy cannot have continuous_automations_enabled set`. Keeping
// a false value off the wire leaves the global create body untouched.
//
// SoftwarePackageID and ProfileUUID (Fleet 4.92+, team policies only) are
// omitted when nil: Fleet then installs the title's first-added package and
// resends no profile.
//
// Hidden (Fleet Premium 4.94+) is omitted while false, so Fleet Free and older
// servers never see the key.
type CreatePolicyRequest struct {
	Name                         string   `json:"name"`
	Description                  string   `json:"description,omitempty"`
	Query                        string   `json:"query,omitempty"`
	Critical                     bool     `json:"critical"`
	Resolution                   string   `json:"resolution,omitempty"`
	Platform                     string   `json:"platform,omitempty"`
	Type                         string   `json:"type,omitempty"`
	PatchSoftwareTitleID         *int     `json:"patch_software_title_id,omitempty"`
	SoftwareTitleID              *int     `json:"software_title_id,omitempty"`
	ScriptID                     *int     `json:"script_id,omitempty"`
	SoftwarePackageID            *int64   `json:"software_package_id,omitempty"`
	ProfileUUID                  *string  `json:"profile_uuid,omitempty"`
	ContinuousAutomationsEnabled bool     `json:"continuous_automations_enabled,omitempty"`
	PatchWhenClosed              bool     `json:"patch_when_closed,omitempty"`
	NotifyBeforePatching         bool     `json:"notify_before_patching,omitempty"`
	PatchDeadline                bool     `json:"patch_deadline,omitempty"`
	Hidden                       bool     `json:"hidden,omitempty"`
	LabelsIncludeAny             []string `json:"labels_include_any,omitempty"`
	LabelsExcludeAny             []string `json:"labels_exclude_any,omitempty"`
	LabelsIncludeAll             []string `json:"labels_include_all,omitempty"`
	LabelsExcludeAll             []string `json:"labels_exclude_all,omitempty"`

	// Fleet 4 sets these with a follow-up update; Fleet 5 creates them as the
	// policy's automation_type.
	CalendarEventsEnabled    bool `json:"-"`
	ConditionalAccessEnabled bool `json:"-"`
}

// CreatePolicyResponse represents the response from the create policy endpoint.
type CreatePolicyResponse struct {
	Policy Policy `json:"policy"`
}

// UpdatePolicyRequest represents the request to update a policy.
//
// Fleet Free rejects a request that carries any Premium-only field at all,
// even as false, null or [], so every Premium field here is left out unless
// the update sets it or clears a value it had before. The builder in the
// provider decides which, using the prior state:
//
//   - software_title_id, script_id: Nullable, left out when unmanaged,
//     null to clear, the ID to set.
//   - Labels: a nil slice is left out and an empty slice is sent as []. Fleet
//     treats the four selectors as one group: when any of them is sent, every
//     selector left out is cleared too, and only a request with none of them
//     leaves the labels unchanged. Send all four planned values together.
//   - critical, hidden, calendar_events_enabled, conditional_access_enabled and
//     the automation switches (continuous_automations_enabled, patch_when_closed,
//     notify_before_patching, patch_deadline): sent only when true or when
//     turning off one that was on.
//   - conditional_access_bypass_enabled is not Premium-gated: a nil pointer
//     is sent as null, which resets it to Fleet's default.
//   - software_package_id: Fleet re-resolves the package whenever
//     software_title_id is sent, so send it on every request while a
//     package is pinned; 0 selects the title's first-added package.
//   - profile_uuid: left out means "no change", "" clears it.
//
// Fleet rejects a request whose labels_include_any AND labels_include_all are
// both non-empty (likewise for the two exclude fields) with "policy can
// include at most one of ...". Empty arrays don't count as set.
type UpdatePolicyRequest struct {
	Name                           string          `json:"name,omitempty"`
	Description                    string          `json:"description,omitempty"`
	Query                          string          `json:"query,omitempty"`
	Critical                       *bool           `json:"critical,omitempty"`
	Resolution                     string          `json:"resolution,omitempty"`
	Platform                       string          `json:"platform,omitempty"`
	SoftwareTitleID                Nullable[int64] `json:"software_title_id,omitzero"`
	ScriptID                       Nullable[int64] `json:"script_id,omitzero"`
	SoftwarePackageID              *int64          `json:"software_package_id,omitempty"`
	ProfileUUID                    *string         `json:"profile_uuid,omitempty"`
	CalendarEventsEnabled          *bool           `json:"calendar_events_enabled,omitempty"`
	ConditionalAccessEnabled       *bool           `json:"conditional_access_enabled,omitempty"`
	ConditionalAccessBypassEnabled *bool           `json:"conditional_access_bypass_enabled"`
	ContinuousAutomationsEnabled   *bool           `json:"continuous_automations_enabled,omitempty"`
	PatchWhenClosed                *bool           `json:"patch_when_closed,omitempty"`
	NotifyBeforePatching           *bool           `json:"notify_before_patching,omitempty"`
	PatchDeadline                  *bool           `json:"patch_deadline,omitempty"`
	Hidden                         *bool           `json:"hidden,omitempty"`
	LabelsIncludeAny               []string        `json:"labels_include_any,omitzero"`
	LabelsExcludeAny               []string        `json:"labels_exclude_any,omitzero"`
	LabelsIncludeAll               []string        `json:"labels_include_all,omitzero"`
	LabelsExcludeAll               []string        `json:"labels_exclude_all,omitzero"`
}

// UpdatePolicyResponse represents the response from the update policy endpoint.
type UpdatePolicyResponse struct {
	Policy Policy `json:"policy"`
}

// ListPoliciesOptions filters the policy list endpoints.
type ListPoliciesOptions struct {
	// TeamID selects the scope: nil (or a pointer to zero) lists global
	// policies, a positive value lists the named fleet's policies.
	TeamID *int
	// Platform restricts the results to policies targeting a single
	// platform. Fleet validates the value against darwin, windows, linux
	// and chrome, rejecting anything else with a 422. Empty means no
	// filter.
	Platform string
}

// queryParams renders the options as URL query parameters, returning nil
// when no filter is set so the request looks exactly as it did before the
// platform filter existed.
func (o ListPoliciesOptions) queryParams() map[string]string {
	if o.Platform == "" {
		return nil
	}
	return map[string]string{"platform": o.Platform}
}

// ListGlobalPolicies retrieves all global policies.
func (c *Client) ListGlobalPolicies(ctx context.Context) ([]Policy, error) {
	return c.ListPolicies(ctx, ListPoliciesOptions{})
}

// ListTeamPolicies retrieves all policies for a specific team.
func (c *Client) ListTeamPolicies(ctx context.Context, teamID int) ([]Policy, error) {
	return c.ListPolicies(ctx, ListPoliciesOptions{TeamID: &teamID})
}

// GetGlobalPolicy retrieves a global policy by ID.
func (c *Client) GetGlobalPolicy(ctx context.Context, id int) (*Policy, error) {
	return c.GetPolicy(ctx, id, nil)
}

// GetTeamPolicy retrieves a team policy by ID.
func (c *Client) GetTeamPolicy(ctx context.Context, teamID, policyID int) (*Policy, error) {
	return c.GetPolicy(ctx, policyID, &teamID)
}

// CreateGlobalPolicy creates a new global policy.
func (c *Client) CreateGlobalPolicy(ctx context.Context, req CreatePolicyRequest) (*Policy, error) {
	return c.CreatePolicy(ctx, nil, req)
}

// CreateTeamPolicy creates a new policy for a specific team.
func (c *Client) CreateTeamPolicy(ctx context.Context, teamID int, req CreatePolicyRequest) (*Policy, error) {
	return c.CreatePolicy(ctx, &teamID, req)
}

// UpdateGlobalPolicy updates an existing global policy.
func (c *Client) UpdateGlobalPolicy(ctx context.Context, id int, req UpdatePolicyRequest) (*Policy, error) {
	return c.UpdatePolicy(ctx, id, nil, req)
}

// UpdateTeamPolicy updates an existing team policy.
func (c *Client) UpdateTeamPolicy(ctx context.Context, teamID, policyID int, req UpdatePolicyRequest) (*Policy, error) {
	return c.UpdatePolicy(ctx, policyID, &teamID, req)
}

// DeleteGlobalPolicy deletes a global policy by ID.
func (c *Client) DeleteGlobalPolicy(ctx context.Context, id int) error {
	return c.DeletePolicy(ctx, id, nil)
}

// DeleteTeamPolicy deletes a team policy by ID.
func (c *Client) DeleteTeamPolicy(ctx context.Context, teamID, policyID int) error {
	return c.DeletePolicy(ctx, policyID, &teamID)
}

// DeleteGlobalPolicies deletes multiple global policies by ID.
func (c *Client) DeleteGlobalPolicies(ctx context.Context, ids []int) (int, error) {
	return c.deletePolicies(ctx, nil, ids)
}

// DeleteTeamPolicies deletes multiple team policies by ID.
func (c *Client) DeleteTeamPolicies(ctx context.Context, teamID int, ids []int) (int, error) {
	return c.deletePolicies(ctx, &teamID, ids)
}

// isTeamScoped returns true if teamID is non-nil and positive.
func isTeamScoped(teamID *int) bool {
	return teamID != nil && *teamID > 0
}

// hasFleet5Scope reports whether a Fleet 5 policy request names a scope:
// fleet_id 0 is "Unassigned", and leaving it out means "All fleets".
func hasFleet5Scope(teamID *int) bool {
	return teamID != nil && *teamID >= 0
}

// policyScopeName names a policy scope in error messages.
func policyScopeName(teamID *int) string {
	if isTeamScoped(teamID) {
		return fmt.Sprintf("fleet %d", *teamID)
	}
	return "global"
}

// policiesPath returns the policy collection path for a scope. Fleet 5
// replaced the per-scope paths with /policies, where the scope is fleet_id.
func (c *Client) policiesPath(ctx context.Context, teamID *int) (string, bool, error) {
	five := c.isFleet5(ctx)
	switch {
	case five:
		return "/policies", true, nil
	case isTeamScoped(teamID):
		return fmt.Sprintf("/fleets/%d/policies", *teamID), false, nil
	default:
		return "/global/policies", false, nil
	}
}

// GetPolicy retrieves a policy by ID, determining if it's global or team-scoped.
func (c *Client) GetPolicy(ctx context.Context, id int, teamID *int) (*Policy, error) {
	base, _, err := c.policiesPath(ctx, teamID)
	if err != nil {
		return nil, fmt.Errorf("failed to get %s policy %d: %w", policyScopeName(teamID), id, err)
	}
	var resp GetPolicyResponse
	if err := c.Get(ctx, fmt.Sprintf("%s/%d", base, id), nil, &resp); err != nil {
		return nil, fmt.Errorf("failed to get %s policy %d: %w", policyScopeName(teamID), id, err)
	}
	return &resp.Policy, nil
}

// CreatePolicy creates a policy, either global or team-scoped.
func (c *Client) CreatePolicy(ctx context.Context, teamID *int, req CreatePolicyRequest) (*Policy, error) {
	base, five, err := c.policiesPath(ctx, teamID)
	if err != nil {
		return nil, fmt.Errorf("failed to create %s policy: %w", policyScopeName(teamID), err)
	}
	var body any = req
	if five {
		if body, err = req.fleet5Body(teamID); err != nil {
			return nil, fmt.Errorf("failed to create %s policy: %w", policyScopeName(teamID), err)
		}
	}
	var resp CreatePolicyResponse
	if err := c.Post(ctx, base, body, &resp); err != nil {
		return nil, fmt.Errorf("failed to create %s policy: %w", policyScopeName(teamID), err)
	}
	return &resp.Policy, nil
}

// UpdatePolicy updates a policy, either global or team-scoped.
func (c *Client) UpdatePolicy(ctx context.Context, id int, teamID *int, req UpdatePolicyRequest) (*Policy, error) {
	base, five, err := c.policiesPath(ctx, teamID)
	if err != nil {
		return nil, fmt.Errorf("failed to update %s policy %d: %w", policyScopeName(teamID), id, err)
	}
	var body any = req
	if five {
		if body, err = req.fleet5Body(); err != nil {
			return nil, fmt.Errorf("failed to update %s policy %d: %w", policyScopeName(teamID), id, err)
		}
	}
	var resp UpdatePolicyResponse
	if err := c.Patch(ctx, fmt.Sprintf("%s/%d", base, id), body, &resp); err != nil {
		return nil, fmt.Errorf("failed to update %s policy %d: %w", policyScopeName(teamID), id, err)
	}
	return &resp.Policy, nil
}

// DeletePolicy deletes a policy, either global or team-scoped. Fleet deletes
// policies through POST .../delete with the IDs in the body.
func (c *Client) DeletePolicy(ctx context.Context, id int, teamID *int) error {
	if _, err := c.deletePolicies(ctx, teamID, []int{id}); err != nil {
		return fmt.Errorf("failed to delete %s policy %d: %w", policyScopeName(teamID), id, err)
	}
	return nil
}

func (c *Client) deletePolicies(ctx context.Context, teamID *int, ids []int) (int, error) {
	base, _, err := c.policiesPath(ctx, teamID)
	if err != nil {
		return 0, fmt.Errorf("failed to delete %s policies: %w", policyScopeName(teamID), err)
	}
	var resp struct {
		Deleted []int `json:"deleted"`
	}
	body := struct {
		IDs []int `json:"ids"`
	}{IDs: ids}
	if err := c.Post(ctx, base+"/delete", body, &resp); err != nil {
		return 0, fmt.Errorf("failed to delete %s policies: %w", policyScopeName(teamID), err)
	}
	return len(resp.Deleted), nil
}

// ListPolicies retrieves policies (global or for a specific team), optionally
// filtered by platform. On Fleet 5, /policies without fleet_id lists the
// global ("All fleets") policies, matching Fleet 4's /global/policies.
//
// This deliberately sends no pagination parameters, which is what returns the
// complete set. Probed against a live Fleet 4.90 Premium server:
//
//   - GET /global/policies with no parameters returns every policy in the
//     scope (48 of 48 on the probe rig). Fleet only applies a page size when
//     per_page is supplied, so "no parameters" means "no limit".
//   - Supplying per_page truncates to exactly that many
//     (per_page=40 -> 40 of 48), and supplying page without per_page opts into
//     Fleet's 20-item default (page=1 -> 20 items, starting at the 21st).
//   - Neither /global/policies nor /fleets/{id}/policies returns a meta
//     envelope at all, so has_next_results is unavailable here and cannot
//     drive a page walk. A page past the end returns the empty object {}.
//
// Together those mean a page walk would be strictly worse than one plain
// request: it would have to opt into a page size to page at all, and then has
// no reliable signal telling it when to stop.
func (c *Client) ListPolicies(ctx context.Context, opts ListPoliciesOptions) ([]Policy, error) {
	scope := policyScopeName(opts.TeamID) + " policies"
	base, five, err := c.policiesPath(ctx, opts.TeamID)
	if err != nil {
		return nil, fmt.Errorf("failed to list %s: %w", scope, err)
	}
	params := opts.queryParams()
	if five && hasFleet5Scope(opts.TeamID) {
		if params == nil {
			params = map[string]string{}
		}
		params["fleet_id"] = strconv.Itoa(*opts.TeamID)
	}

	var resp ListPoliciesResponse
	if err := c.Get(ctx, base, params, &resp); err != nil {
		return nil, fmt.Errorf("failed to list %s: %w", scope, err)
	}
	return resp.Policies, nil
}

// ListPoliciesByInstallSoftwareTitleID returns policies in the given scope
// whose install_software automation references the given software title ID.
// Fleet does not expose a server-side filter, so the implementation paginates
// through all policies in the scope and filters client-side.
//
// Scope follows teamID: nil (or zero-pointer) selects global policies;
// non-zero pointer selects the named team. Install_software policies can only
// reference titles in the same scope, so callers should pass the same teamID
// as the title being looked up.
//
// Completeness matters here: a missed match means the caller does not know a
// policy still references the title, and it then hits Fleet's "Policy
// automation uses this software" 409 on delete.
//
// It gets that completeness from ListPolicies, which sends no pagination
// parameters and therefore returns the whole scope — see the endpoint contract
// documented on ListPolicies. An earlier version of this function walked pages
// with an explicit per_page and stopped on meta.has_next_results, which
// silently capped results: these endpoints return no meta envelope at all, so
// the walk always ended after the first page and saw only per_page policies.
func (c *Client) ListPoliciesByInstallSoftwareTitleID(ctx context.Context, titleID int, teamID *int) ([]Policy, error) {
	policies, err := c.ListPolicies(ctx, ListPoliciesOptions{TeamID: teamID})
	if err != nil {
		return nil, err
	}

	var matches []Policy
	for _, p := range policies {
		if p.InstallSoftware != nil && p.InstallSoftware.SoftwareTitleID == titleID {
			matches = append(matches, p)
		}
	}
	return matches, nil
}

// SetPolicyInstallSoftwareTitleID switches a policy's install_software
// automation to point at the given softwareTitleID. Pass softwareTitleID=nil
// to detach — Fleet treats null as "clear / reset to default" (see the
// "Update fleet-level policy" endpoint docs).
//
// Uses a single-field PATCH body so we don't have to round-trip every other
// field on the policy via GET-then-PATCH. Fleet's policy PATCH endpoint
// treats absent fields as "no change", so only software_title_id is
// affected. This is also the only safe shape against type=patch policies:
// Fleet rejects PATCH requests that include `query` or `platform` on a
// patch-type policy with errPolicyQueryUpdated / errPolicyPlatformUpdated
// (see server/fleet/policies.go in fleetdm/fleet), and a GET-then-PATCH
// round-trip echoes both fields back.
func (c *Client) SetPolicyInstallSoftwareTitleID(ctx context.Context, policyID int, teamID *int, softwareTitleID *int) error {
	base, five, err := c.policiesPath(ctx, teamID)
	if err != nil {
		return fmt.Errorf("failed to update policy %d install_software: %w", policyID, err)
	}
	var body any = struct {
		SoftwareTitleID *int `json:"software_title_id"`
	}{SoftwareTitleID: softwareTitleID}
	if five {
		// Fleet 5 switches automations through automation_type; null removes it.
		v5 := map[string]any{"automation_type": nil}
		if softwareTitleID != nil {
			v5 = map[string]any{"automation_type": PolicyAutomationTypeSoftware, "software_title_id": *softwareTitleID}
		}
		body = v5
	}
	if err := c.Patch(ctx, fmt.Sprintf("%s/%d", base, policyID), body, nil); err != nil {
		return fmt.Errorf("failed to update policy %d install_software: %w", policyID, err)
	}
	return nil
}

// ListPoliciesByPatchSoftwareTitleID returns policies in the given scope
// whose patch_software automation references the given software title ID.
// Mirrors ListPoliciesByInstallSoftwareTitleID — Fleet does not expose a
// server-side filter, so the implementation paginates through all policies
// in the scope and filters client-side.
//
// Fleet's list endpoint does NOT always echo the `patch_software` field on
// `type=patch` policies, even when the policy was created with a
// patch_software_title_id (same observation that drives the
// install_software fallback in mapPatchSoftware on the policy resource).
// Fleet does always echo `install_software` for `type=patch` policies — it
// auto-creates an install_software automation pointing at the patch target,
// and the two title_ids are equal. We use that as a fallback so callers
// looking up "everything blocking delete on this title via patch
// automation" don't miss those policies and run into a 409 on
// DeleteSoftwarePackage with the "This software has a patch policy" error.
//
// Note: for type=patch policies the SAME policy will typically appear in
// both ListPoliciesByPatchSoftwareTitleID and ListPoliciesByInstallSoftwareTitleID.
// Callers that combine the two lists should deduplicate by policy id.
//
// Like ListPoliciesByInstallSoftwareTitleID, this lists the whole scope through
// ListPolicies rather than walking pages — see the endpoint contract documented
// there.
func (c *Client) ListPoliciesByPatchSoftwareTitleID(ctx context.Context, titleID int, teamID *int) ([]Policy, error) {
	policies, err := c.ListPolicies(ctx, ListPoliciesOptions{TeamID: teamID})
	if err != nil {
		return nil, err
	}

	var matches []Policy
	for _, p := range policies {
		switch {
		case p.PatchSoftware != nil && p.PatchSoftware.SoftwareTitleID == titleID:
			matches = append(matches, p)
		case p.Type == "patch" && p.InstallSoftware != nil && p.InstallSoftware.SoftwareTitleID == titleID:
			// Fallback for the case where Fleet's list response omits
			// the `patch_software` block on a type=patch policy. The
			// install_software echo is reliable in that scenario.
			matches = append(matches, p)
		}
	}
	return matches, nil
}

// SetPolicyPatchSoftwareTitleID switches a policy's patch_software
// automation to point at the given softwareTitleID. Pass softwareTitleID=nil
// to detach — Fleet treats null as "clear / reset to default".
//
// Uses a single-field PATCH body so we don't have to round-trip every other
// field on the policy via GET-then-PATCH. Fleet's policy PATCH endpoint
// treats absent fields as "no change", so only patch_software_title_id is
// affected.
//
// Fleet 5 rejects patch_software_title_id, and a patch policy's app can't
// change there, so on Fleet 5 it returns an error without sending anything.
func (c *Client) SetPolicyPatchSoftwareTitleID(ctx context.Context, policyID int, teamID *int, softwareTitleID *int) error {
	base, five, err := c.policiesPath(ctx, teamID)
	if err != nil {
		return fmt.Errorf("failed to update policy %d patch_software: %w", policyID, err)
	}
	if five {
		return fmt.Errorf("fleet 5 can't change the app of patch policy %d; delete the policy first", policyID)
	}
	body := struct {
		PatchSoftwareTitleID *int `json:"patch_software_title_id"`
	}{
		PatchSoftwareTitleID: softwareTitleID,
	}
	if err := c.Patch(ctx, fmt.Sprintf("%s/%d", base, policyID), body, nil); err != nil {
		return fmt.Errorf("failed to update policy %d patch_software: %w", policyID, err)
	}
	return nil
}
