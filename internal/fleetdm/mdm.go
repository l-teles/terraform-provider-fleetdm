package fleetdm

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// MDMConfigProfile represents an MDM configuration profile.
type MDMConfigProfile struct {
	ProfileUUID      string                      `json:"profile_uuid"`
	TeamID           *int                        `json:"team_id,omitempty"`
	Name             string                      `json:"name"`
	Description      *string                     `json:"description,omitempty"`  // Fleet 4.94+; nil on older Fleet
	Hidden           *bool                       `json:"hidden,omitempty"`       // Fleet 4.94+; nil on older Fleet
	SelfService      *bool                       `json:"self_service,omitempty"` // Fleet 4.94+; nil on older Fleet
	Platform         string                      `json:"platform"`
	Identifier       string                      `json:"identifier,omitempty"`
	Checksum         string                      `json:"checksum,omitempty"`
	CreatedAt        string                      `json:"created_at"`
	UploadedAt       string                      `json:"uploaded_at"`
	LabelsIncludeAll []ConfigurationProfileLabel `json:"labels_include_all,omitempty"`
	LabelsIncludeAny []ConfigurationProfileLabel `json:"labels_include_any,omitempty"`
	LabelsExcludeAny []ConfigurationProfileLabel `json:"labels_exclude_any,omitempty"`
}

// ConfigurationProfileLabel represents a label associated with a configuration profile.
type ConfigurationProfileLabel struct {
	LabelName string `json:"name"`
	LabelID   *int   `json:"id,omitempty"`
	Broken    bool   `json:"broken,omitempty"`
}

// MDMProfilesSummary represents the summary of MDM profiles.
type MDMProfilesSummary struct {
	Verified  int `json:"verified"`
	Verifying int `json:"verifying"`
	Failed    int `json:"failed"`
	Pending   int `json:"pending"`
}

// MDMEnrollmentSummary represents the MDM enrollment summary.
type MDMEnrollmentSummary struct {
	EnrolledManualHostsCount    int `json:"enrolled_manual_hosts_count"`
	EnrolledAutomatedHostsCount int `json:"enrolled_automated_hosts_count"`
	EnrolledPersonalHostsCount  int `json:"enrolled_personal_hosts_count"`
	UnenrolledHostsCount        int `json:"unenrolled_hosts_count"`
	PendingHostsCount           int `json:"pending_hosts_count,omitempty"`
	HostsCount                  int `json:"hosts_count"`
}

// MDMSolution represents an MDM solution.
type MDMSolution struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	ServerURL  string `json:"server_url"`
	HostsCount int    `json:"hosts_count"`
}

// MDMSummary represents the full MDM summary response.
type MDMSummary struct {
	CountsUpdatedAt  string               `json:"counts_updated_at"`
	EnrollmentStatus MDMEnrollmentSummary `json:"mobile_device_management_enrollment_status"`
	MDMSolutions     []MDMSolution        `json:"mobile_device_management_solution"`
}

// ListMDMConfigProfilesOptions contains options for listing MDM config profiles.
type ListMDMConfigProfilesOptions struct {
	TeamID  *int
	Page    int
	PerPage int
}

// listMDMConfigProfilesResponse represents the response from the list profiles endpoint.
type listMDMConfigProfilesResponse struct {
	Profiles []MDMConfigProfile `json:"profiles"`
	Meta     *PaginationMeta    `json:"meta,omitempty"`
}

// ListMDMConfigProfiles retrieves MDM configuration profiles.
func (c *Client) ListMDMConfigProfiles(ctx context.Context, opts *ListMDMConfigProfilesOptions) ([]MDMConfigProfile, error) {
	params := make(map[string]string)

	if opts != nil {
		if opts.TeamID != nil {
			params["team_id"] = fmt.Sprintf("%d", *opts.TeamID)
		}
		if opts.Page > 0 {
			params["page"] = fmt.Sprintf("%d", opts.Page)
		}
		if opts.PerPage > 0 {
			params["per_page"] = fmt.Sprintf("%d", opts.PerPage)
		}
	}

	var response listMDMConfigProfilesResponse
	if err := c.Get(ctx, "/configuration_profiles", params, &response); err != nil {
		return nil, fmt.Errorf("failed to list MDM config profiles: %w", err)
	}

	return response.Profiles, nil
}

// GetMDMConfigProfile retrieves a specific MDM configuration profile by UUID.
func (c *Client) GetMDMConfigProfile(ctx context.Context, profileUUID string) (*MDMConfigProfile, error) {
	var response MDMConfigProfile
	if err := c.Get(ctx, fmt.Sprintf("/configuration_profiles/%s", profileUUID), nil, &response); err != nil {
		return nil, fmt.Errorf("failed to get MDM config profile %s: %w", profileUUID, err)
	}

	return &response, nil
}

// GetMDMSummary retrieves the MDM enrollment summary.
func (c *Client) GetMDMSummary(ctx context.Context, platform string, teamID *int) (*MDMSummary, error) {
	params := make(map[string]string)
	if platform != "" {
		params["platform"] = platform
	}
	if teamID != nil {
		params["team_id"] = fmt.Sprintf("%d", *teamID)
	}

	var response MDMSummary
	if err := c.Get(ctx, "/hosts/summary/mdm", params, &response); err != nil {
		return nil, fmt.Errorf("failed to get MDM summary: %w", err)
	}

	return &response, nil
}

// ProfileExtensionFromContent inspects profile bytes and returns the appropriate
// file extension. Fleet uses the extension to detect the platform:
//   - ".mobileconfig" for Apple (macOS/iOS) configuration profiles
//   - ".xml" for Windows configuration profiles
//   - ".json" for Apple declaration (DDM) profiles
func ProfileExtensionFromContent(content []byte) string {
	// Strip UTF-8 BOM first (some editors add it), then trim whitespace
	trimmed := bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})
	trimmed = bytes.TrimSpace(trimmed)
	switch {
	case bytes.HasPrefix(trimmed, []byte("<")):
		// Any XML-like content; distinguish Apple plist from Windows
		if bytes.Contains(trimmed, []byte("<plist")) || bytes.Contains(trimmed, []byte("PayloadType")) {
			return ".mobileconfig"
		}
		return ".xml"
	case bytes.HasPrefix(trimmed, []byte("{")):
		return ".json"
	default:
		return ".mobileconfig"
	}
}

// ProfileIdentifierFromContent extracts the identity Fleet uses to match a
// profile across in-place updates: the top-level PayloadIdentifier of a
// .mobileconfig plist, or the top-level "Identifier" of a DDM JSON
// declaration. Windows XML profiles carry no embedded identifier, so ok is
// false for them and for any content the identifier cannot be parsed from.
func ProfileIdentifierFromContent(content []byte) (identifier string, ok bool) {
	trimmed := bytes.TrimLeft(content, " \t\r\n\xef\xbb\xbf")
	switch {
	case bytes.HasPrefix(trimmed, []byte("{")):
		var decl struct {
			Identifier string `json:"Identifier"`
		}
		if err := json.Unmarshal(trimmed, &decl); err != nil || decl.Identifier == "" {
			return "", false
		}
		return decl.Identifier, true
	case bytes.Contains(trimmed, []byte("<plist")):
		id, err := plistTopLevelString(trimmed, "PayloadIdentifier")
		if err != nil || id == "" {
			return "", false
		}
		return id, true
	default:
		return "", false
	}
}

// plistTopLevelString returns the string value for a key in the top-level
// dict of a plist document, ignoring nested dicts (e.g. PayloadContent
// items, which carry their own PayloadIdentifier).
func plistTopLevelString(content []byte, key string) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(content))
	dictDepth := 0
	keyMatched := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "plist":
				// container, descend
			case "dict":
				dictDepth++
				keyMatched = false
			case "key":
				var k string
				if err := dec.DecodeElement(&k, &t); err != nil {
					return "", err
				}
				keyMatched = dictDepth == 1 && k == key
			case "string":
				if keyMatched {
					var v string
					if err := dec.DecodeElement(&v, &t); err != nil {
						return "", err
					}
					return v, nil
				}
				if err := dec.Skip(); err != nil {
					return "", err
				}
			default:
				// Skip whole subtrees (arrays with nested payload dicts,
				// data blobs, booleans, ...) so nested keys never match.
				if err := dec.Skip(); err != nil {
					return "", err
				}
				keyMatched = false
			}
		case xml.EndElement:
			if t.Name.Local == "dict" {
				dictDepth--
			}
		}
	}
}

// CreateConfigProfileRequest contains the parameters for creating a configuration profile.
type CreateConfigProfileRequest struct {
	TeamID           *int     // Optional team ID
	Filename         string   // Upload filename; Fleet derives the Windows/DDM profile name from this when Name is empty
	Profile          []byte   // Profile content (mobileconfig XML, Windows XML, or Apple declaration JSON)
	Name             string   // Fleet 4.94+; empty lets Fleet derive the name
	Description      string   // Fleet 4.94+
	Hidden           bool     // Fleet 4.94+, Premium
	SelfService      bool     // Fleet 4.94+, Premium, .mobileconfig only
	Labels           []string // Deprecated: use LabelsIncludeAll instead
	LabelsIncludeAll []string // Labels that must all match
	LabelsIncludeAny []string // Labels where any can match
	LabelsExcludeAny []string // Labels to exclude
}

// CreateConfigProfile creates a new MDM configuration profile.
// This uses multipart/form-data as required by the FleetDM API. Label values
// must be sent as repeated form fields: Fleet treats a comma-joined value as
// a single (unknown) label name and rejects the request.
func (c *Client) CreateConfigProfile(ctx context.Context, req *CreateConfigProfileRequest) (*MDMConfigProfile, error) {
	fields := make(map[string][]string)
	if req.TeamID != nil {
		fields["team_id"] = []string{strconv.Itoa(*req.TeamID)}
	}
	if len(req.Labels) > 0 {
		// Labels is the deprecated name of LabelsIncludeAll, and Fleet 5 removed it.
		if len(req.LabelsIncludeAll) > 0 {
			return nil, fmt.Errorf("set either Labels or LabelsIncludeAll on a configuration profile, not both")
		}
		if c.isFleet5(ctx) {
			fields["labels_include_all"] = req.Labels
		} else {
			fields["labels"] = req.Labels
		}
	}
	if len(req.LabelsIncludeAll) > 0 {
		fields["labels_include_all"] = req.LabelsIncludeAll
	}
	if len(req.LabelsIncludeAny) > 0 {
		fields["labels_include_any"] = req.LabelsIncludeAny
	}
	if len(req.LabelsExcludeAny) > 0 {
		fields["labels_exclude_any"] = req.LabelsExcludeAny
	}
	if req.Name != "" {
		fields["name"] = []string{req.Name}
	}
	if req.Description != "" {
		fields["description"] = []string{req.Description}
	}
	// Only sent when true so Fleet Free and pre-4.94 servers see no new fields.
	if req.Hidden {
		fields["hidden"] = []string{"true"}
	}
	if req.SelfService {
		fields["self_service"] = []string{"true"}
	}

	filename := req.Filename
	if filename == "" {
		b := make([]byte, 4)
		if _, err := rand.Read(b); err != nil {
			return nil, fmt.Errorf("failed to generate random filename: %w", err)
		}
		filename = "tf_" + hex.EncodeToString(b) + ProfileExtensionFromContent(req.Profile)
	}

	respBody, err := c.doMultipartRequestMulti(ctx, http.MethodPost, "/configuration_profiles", "profile", filename, req.Profile, fields)
	if err != nil {
		return nil, fmt.Errorf("failed to create config profile: %w", err)
	}

	var response struct {
		ProfileUUID string `json:"profile_uuid"`
	}
	if err := json.Unmarshal(respBody, &response); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}

	return c.GetMDMConfigProfile(ctx, response.ProfileUUID)
}

// UpdateConfigProfileRequest contains the parameters for updating a
// configuration profile in place (Fleet 4.90+, Premium).
//
// Label targeting is FULL-REPLACE on every PATCH: Fleet clears any label
// fields absent from the request (a content-only PATCH wipes targeting), so
// callers must always pass the complete desired label set. The Fleet 4.94
// fields are tri-state instead: nil leaves the stored value alone.
type UpdateConfigProfileRequest struct {
	Profile          []byte // Optional new profile content; nil = labels-only update
	Filename         string // Upload filename when Profile is set
	LabelsIncludeAll []string
	LabelsIncludeAny []string
	LabelsExcludeAny []string
	Name             string  // Fleet 4.94+; empty keeps the stored name
	Description      *string // Fleet 4.94+; "" clears it
	Hidden           *bool   // Fleet 4.94+
	SelfService      *bool   // Fleet 4.94+
}

// UpdateConfigProfile updates an existing MDM configuration profile in place
// via PATCH /configuration_profiles/{uuid}. Requires Fleet 4.90+ (Premium);
// older Fleet versions return 404 for this route. For Apple (.mobileconfig)
// and DDM (.json) profiles Fleet requires replacement content to keep the
// same PayloadIdentifier/Identifier; Windows XML content can change freely.
func (c *Client) UpdateConfigProfile(ctx context.Context, profileUUID string, req *UpdateConfigProfileRequest) error {
	fields := make(map[string][]string)
	if len(req.LabelsIncludeAll) > 0 {
		fields["labels_include_all"] = req.LabelsIncludeAll
	}
	if len(req.LabelsIncludeAny) > 0 {
		fields["labels_include_any"] = req.LabelsIncludeAny
	}
	if len(req.LabelsExcludeAny) > 0 {
		fields["labels_exclude_any"] = req.LabelsExcludeAny
	}
	if req.Name != "" {
		fields["name"] = []string{req.Name}
	}
	if req.Description != nil {
		fields["description"] = []string{*req.Description}
	}
	if req.Hidden != nil {
		fields["hidden"] = []string{strconv.FormatBool(*req.Hidden)}
	}
	if req.SelfService != nil {
		fields["self_service"] = []string{strconv.FormatBool(*req.SelfService)}
	}

	endpoint := fmt.Sprintf("/configuration_profiles/%s", profileUUID)

	var err error
	if req.Profile != nil {
		filename := req.Filename
		if filename == "" {
			filename = "tf_update" + ProfileExtensionFromContent(req.Profile)
		}
		_, err = c.doMultipartRequestMulti(ctx, http.MethodPatch, endpoint, "profile", filename, req.Profile, fields)
	} else {
		_, err = c.doMultipartFormRequestMulti(ctx, http.MethodPatch, endpoint, fields)
	}
	if err != nil {
		return fmt.Errorf("failed to update config profile %s: %w", profileUUID, err)
	}
	return nil
}

// GetConfigProfileContent retrieves the raw content of a configuration profile by UUID using the alt=media query parameter.
func (c *Client) GetConfigProfileContent(ctx context.Context, profileUUID string) (string, error) {
	endpoint := fmt.Sprintf("/configuration_profiles/%s?alt=media", profileUUID)
	reqURL := c.BaseURL + endpoint

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to execute request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := readResponseBody(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to get config profile content %s: %w", profileUUID, err)
	}

	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("failed to get config profile content %s: HTTP %d: %s", profileUUID, resp.StatusCode, string(body))
	}

	return string(body), nil
}

// DeleteConfigProfile deletes an MDM configuration profile by UUID.
func (c *Client) DeleteConfigProfile(ctx context.Context, profileUUID string) error {
	return c.Delete(ctx, fmt.Sprintf("/configuration_profiles/%s", profileUUID), nil, nil)
}

// BootstrapPackage represents a bootstrap package in FleetDM.
type BootstrapPackage struct {
	TeamID    int    `json:"team_id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at,omitempty"`
	Sha256    string `json:"sha256,omitempty"`
	Token     string `json:"token,omitempty"`
}

// UploadBootstrapPackageRequest contains parameters for uploading a bootstrap package.
type UploadBootstrapPackageRequest struct {
	TeamID  int    // Required team ID
	Package []byte // The bootstrap package file (pkg)
	Name    string // The package filename
}

// UploadBootstrapPackage uploads a bootstrap package to FleetDM.
// This is a Premium feature and uses multipart/form-data.
func (c *Client) UploadBootstrapPackage(ctx context.Context, req *UploadBootstrapPackageRequest) error {
	fields := map[string]string{
		"team_id": strconv.Itoa(req.TeamID),
	}

	_, err := c.doMultipartRequest(ctx, http.MethodPost, "/bootstrap", "package", req.Name, req.Package, fields)
	if err != nil {
		return fmt.Errorf("failed to upload bootstrap package: %w", err)
	}

	return nil
}

// GetBootstrapPackageMetadata retrieves bootstrap package metadata for a team.
func (c *Client) GetBootstrapPackageMetadata(ctx context.Context, teamID int) (*BootstrapPackage, error) {
	var response BootstrapPackage
	err := c.Get(ctx, fmt.Sprintf("/bootstrap/%d/metadata", teamID), nil, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to get bootstrap package metadata for team %d: %w", teamID, err)
	}
	return &response, nil
}

// DeleteBootstrapPackage deletes the bootstrap package for a team.
func (c *Client) DeleteBootstrapPackage(ctx context.Context, teamID int) error {
	return c.Delete(ctx, fmt.Sprintf("/bootstrap/%d", teamID), nil, nil)
}

// SetupExperience represents the setup experience settings Fleet reports for a
// team, or for the "no team" scope, under mdm.macos_setup. The newer settings
// are pointers so a missing value (older Fleet, or a setting Fleet has never
// had written) stays distinguishable from false.
type SetupExperience struct {
	EnableEndUserAuth         bool  `json:"enable_end_user_authentication"`
	EnableReleaseManually     bool  `json:"enable_release_device_manually"`
	LockEndUserInfo           *bool `json:"lock_end_user_info,omitempty"`
	RequireAllSoftwareMacOS   *bool `json:"require_all_software_macos,omitempty"`
	RequireAllSoftwareWindows *bool `json:"require_all_software_windows,omitempty"`
	ManualAgentInstall        *bool `json:"manual_agent_install,omitempty"`
	// EnableManagedLocalAccount and EndUserLocalAccountType are the managed
	// local admin account settings (Fleet 4.91+, Premium). Fleet only accepts
	// them once Apple MDM is configured; without it the PATCH answers 422.
	EnableManagedLocalAccount *bool   `json:"enable_managed_local_account,omitempty"`
	EndUserLocalAccountType   *string `json:"end_user_local_account_type,omitempty"`
	// The bootstrap package settings (Fleet 4.95+, Premium) keep their names
	// under both spellings.
	BootstrapPackageDuringManualEnrollment *bool `json:"macos_enable_bootstrap_package_during_manual_enrollment,omitempty"`
	BootstrapPackageDuringMigration        *bool `json:"macos_enable_bootstrap_package_during_migration,omitempty"`
}

// renamedSetupExperience is the same object under the names Fleet 4.90
// introduced alongside the team-to-fleet rename, where it is reported as
// mdm.setup_experience. Fleet 4.90 serves both spellings; this one is the
// fallback so a Fleet that drops the legacy names still reads correctly.
type renamedSetupExperience struct {
	EnableEndUserAuth         bool  `json:"enable_end_user_authentication"`
	EnableReleaseManually     bool  `json:"apple_enable_release_device_manually"`
	LockEndUserInfo           *bool `json:"lock_end_user_info,omitempty"`
	RequireAllSoftwareMacOS   *bool `json:"require_all_software_macos,omitempty"`
	RequireAllSoftwareWindows *bool `json:"require_all_software_windows,omitempty"`
	ManualAgentInstall        *bool `json:"macos_manual_agent_install,omitempty"`
	// Fleet renames only the enable flag here (see the renameto tag on
	// MacOSSetup.EnableManagedLocalAccount); end_user_local_account_type keeps
	// its name under both spellings.
	EnableManagedLocalAccount *bool   `json:"enable_create_local_admin_account,omitempty"`
	EndUserLocalAccountType   *string `json:"end_user_local_account_type,omitempty"`

	BootstrapPackageDuringManualEnrollment *bool `json:"macos_enable_bootstrap_package_during_manual_enrollment,omitempty"`
	BootstrapPackageDuringMigration        *bool `json:"macos_enable_bootstrap_package_during_migration,omitempty"`
}

func (s renamedSetupExperience) toSetupExperience() *SetupExperience {
	return &SetupExperience{
		EnableEndUserAuth:         s.EnableEndUserAuth,
		EnableReleaseManually:     s.EnableReleaseManually,
		LockEndUserInfo:           s.LockEndUserInfo,
		RequireAllSoftwareMacOS:   s.RequireAllSoftwareMacOS,
		RequireAllSoftwareWindows: s.RequireAllSoftwareWindows,
		ManualAgentInstall:        s.ManualAgentInstall,
		EnableManagedLocalAccount: s.EnableManagedLocalAccount,
		EndUserLocalAccountType:   s.EndUserLocalAccountType,

		BootstrapPackageDuringManualEnrollment: s.BootstrapPackageDuringManualEnrollment,
		BootstrapPackageDuringMigration:        s.BootstrapPackageDuringMigration,
	}
}

// setupExperienceMDMHolder decodes the mdm object of a team or app config
// response, accepting either spelling of the setup experience settings.
type setupExperienceMDMHolder struct {
	MDM struct {
		MacOSSetup      *SetupExperience        `json:"macos_setup"`
		SetupExperience *renamedSetupExperience `json:"setup_experience"`
	} `json:"mdm"`
}

func (h *setupExperienceMDMHolder) settings() *SetupExperience {
	if h == nil {
		return nil
	}
	if h.MDM.MacOSSetup != nil {
		return h.MDM.MacOSSetup
	}
	if h.MDM.SetupExperience != nil {
		return h.MDM.SetupExperience.toSetupExperience()
	}
	return nil
}

// getTeamSetupExperienceResponse decodes a team response. Fleet 4.90 wraps the
// team in both "team" and "fleet", and only the legacy "team" wrapper carries
// the legacy mdm.macos_setup names, so both wrappers are tried.
type getTeamSetupExperienceResponse struct {
	Team  *setupExperienceMDMHolder `json:"team"`
	Fleet *setupExperienceMDMHolder `json:"fleet"`
}

func (r getTeamSetupExperienceResponse) settings() *SetupExperience {
	if settings := r.Team.settings(); settings != nil {
		return settings
	}
	return r.Fleet.settings()
}

// UpdateSetupExperienceRequest represents the request to update setup experience.
// Every setting is a pointer: nil is omitted from the request body so Fleet
// keeps its current value. Fleet gates several of these fields on presence
// alone (not value), so sending a field the caller does not manage can turn a
// working request into an error on a Fleet without MDM turned on.
type UpdateSetupExperienceRequest struct {
	TeamID                    int   `json:"team_id"`
	EnableEndUserAuth         *bool `json:"enable_end_user_authentication,omitempty"`
	EnableReleaseManually     *bool `json:"enable_release_device_manually,omitempty"`
	LockEndUserInfo           *bool `json:"lock_end_user_info,omitempty"`
	RequireAllSoftwareMacOS   *bool `json:"require_all_software_macos,omitempty"`
	RequireAllSoftwareWindows *bool `json:"require_all_software_windows,omitempty"`
	ManualAgentInstall        *bool `json:"manual_agent_install,omitempty"`
	// EnableManagedLocalAccount and EndUserLocalAccountType are sent under
	// their legacy names, which Fleet still accepts: its key rewriter takes
	// either spelling and rejects a request carrying both.
	//
	// Fleet couples the two -- an account type of "standard" or "none" is
	// refused while the account is disabled -- and validates the type against
	// a fixed set, so the provider checks both at plan time.
	EnableManagedLocalAccount *bool   `json:"enable_managed_local_account,omitempty"`
	EndUserLocalAccountType   *string `json:"end_user_local_account_type,omitempty"`
	// Fleet refuses true for either bootstrap package setting until the fleet
	// has a bootstrap package. Fleet before 4.95 ignores both keys.
	BootstrapPackageDuringManualEnrollment *bool `json:"macos_enable_bootstrap_package_during_manual_enrollment,omitempty"`
	BootstrapPackageDuringMigration        *bool `json:"macos_enable_bootstrap_package_during_migration,omitempty"`
}

// GetSetupExperience retrieves setup experience settings for a team.
//
// Fleet has no GET /setup_experience route — the endpoint only answers PATCH,
// and a GET returns 405 — so the settings are read where Fleet actually
// reports them: on the team, or on the app config for team 0, Fleet's "no
// team" scope.
func (c *Client) GetSetupExperience(ctx context.Context, teamID int) (*SetupExperience, error) {
	if teamID == 0 {
		var response setupExperienceMDMHolder
		if err := c.getCompat(ctx, "/config", nil, &response); err != nil {
			return nil, fmt.Errorf("failed to get setup experience for no team: %w", err)
		}
		settings := response.settings()
		if settings == nil {
			return nil, errors.New("failed to get setup experience for no team: app config carries no setup experience settings")
		}
		return settings, nil
	}

	var response getTeamSetupExperienceResponse
	if err := c.getCompat(ctx, fmt.Sprintf("/fleets/%d", teamID), nil, &response); err != nil {
		return nil, fmt.Errorf("failed to get setup experience for team %d: %w", teamID, err)
	}
	settings := response.settings()
	if settings == nil {
		return nil, fmt.Errorf("failed to get setup experience for team %d: team carries no setup experience settings", teamID)
	}
	return settings, nil
}

// UpdateSetupExperience updates setup experience settings for a team.
func (c *Client) UpdateSetupExperience(ctx context.Context, req *UpdateSetupExperienceRequest) error {
	return c.patchCompat(ctx, "/setup_experience", req, nil)
}
