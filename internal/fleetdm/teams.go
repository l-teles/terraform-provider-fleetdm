package fleetdm

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

// Team represents a FleetDM fleet (team).
type Team struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	UserCount   int    `json:"user_count,omitempty"`
	HostCount   int    `json:"host_count,omitempty"`

	// AgentOptions contains the fleet's agent options as Fleet stores them.
	// Kept raw so top-level keys such as script_execution_timeout survive a
	// round trip.
	AgentOptions *json.RawMessage `json:"agent_options,omitempty"`

	// Secrets contains enrollment secrets for this fleet
	Secrets []EnrollSecret `json:"secrets,omitempty"`

	// WebhookSettings contains webhook configuration
	WebhookSettings *TeamWebhookSettings `json:"webhook_settings,omitempty"`

	// MDM contains MDM-specific settings
	MDM *TeamMDMSettings `json:"mdm,omitempty"`

	// Integrations contains third-party integration settings
	Integrations *TeamIntegrations `json:"integrations,omitempty"`

	// Features contains the fleet's feature settings
	Features *TeamFeatures `json:"features,omitempty"`

	// HostExpirySettings contains host expiry configuration
	HostExpirySettings *HostExpirySettings `json:"host_expiry_settings,omitempty"`
}

// EnrollSecret represents an enrollment secret.
type EnrollSecret struct {
	Secret    string `json:"secret"`
	CreatedAt string `json:"created_at,omitempty"`
	TeamID    *int64 `json:"fleet_id,omitempty"`
}

// TeamWebhookSettings represents team-level webhook settings.
//
// Fleet's PATCH /fleets/{id} handler replaces this block wholesale
// (`team.Config.WebhookSettings = *payload.WebhookSettings`), so a sub-block
// left nil here is *cleared* server-side rather than left alone. The sub-blocks
// reuse the global webhook types, whose fields are deliberately value types:
// once a sub-block is sent at all, every one of its fields is authoritative.
type TeamWebhookSettings struct {
	HostStatusWebhook      *HostStatusWebhookSettings      `json:"host_status_webhook,omitempty"`
	FailingPoliciesWebhook *FailingPoliciesWebhookSettings `json:"failing_policies_webhook,omitempty"`
	// HostActivitiesWebhook fires whenever an activity linked to one of the
	// fleet's hosts is created (Fleet 4.91+). Fleet reports it as an explicit
	// null when unconfigured.
	HostActivitiesWebhook *HostActivitiesWebhookSettings `json:"host_activities_webhook,omitempty"`
}

// TeamMDMSettings represents MDM settings for a fleet.
//
// Every writable scalar is a pointer so that nil means "omitted" rather than
// "set to the zero value". This matters because Fleet reads these keys through
// optjson: a key that is present is applied, so serialising an untouched field
// as `false` or `""` silently overwrites whatever an operator configured in the
// UI. Pointers make "leave alone" (nil) distinguishable from "clear"
// (a pointer to the zero value), which is also the only way to clear
// name_template or the OS update settings.
type TeamMDMSettings struct {
	// EnableDiskEncryption is deprecated by Fleet 4.92 in favour of the
	// per-platform keys. Fleet reports it as the AND of the four per-platform
	// settings, and applies it to all four when it is sent.
	EnableDiskEncryption       *bool `json:"enable_disk_encryption,omitempty"`
	EnableRecoveryLockPassword *bool `json:"enable_recovery_lock_password,omitempty"`
	// WindowsRequireBitlockerPIN is Fleet's deprecated alias for
	// WindowsSettings.RequireBitlockerPIN.
	WindowsRequireBitlockerPIN *bool   `json:"windows_require_bitlocker_pin,omitempty"`
	NameTemplate               *string `json:"name_template,omitempty"`

	MacOSUpdates   *AppleOSUpdates `json:"macos_updates,omitempty"`
	IOSUpdates     *AppleOSUpdates `json:"ios_updates,omitempty"`
	IPadOSUpdates  *AppleOSUpdates `json:"ipados_updates,omitempty"`
	WindowsUpdates *WindowsUpdates `json:"windows_updates,omitempty"`

	// Fleet's team PATCH payload does not accept configuration profiles
	// through these blocks (the fleetdm_configuration_profile resource manages
	// them), so CustomSettings is only ever decoded, never sent.
	MacOSSettings   *MacOSMDMSettings   `json:"macos_settings,omitempty"`
	WindowsSettings *WindowsMDMSettings `json:"windows_settings,omitempty"`
	LinuxSettings   *LinuxMDMSettings   `json:"linux_settings,omitempty"`

	// AppleSettings is the renamed spelling of macos_settings that Fleet serves
	// alongside it in responses. It is response-only and never populated on a
	// request; read macOS settings through MacOS().
	AppleSettings *MacOSMDMSettings `json:"apple_settings,omitempty"`
}

// MacOS returns the macOS settings from a response, preferring the
// macos_settings spelling and falling back to apple_settings.
func (m *TeamMDMSettings) MacOS() *MacOSMDMSettings {
	if m == nil {
		return nil
	}
	if m.MacOSSettings != nil {
		return m.MacOSSettings
	}
	return m.AppleSettings
}

// AppleOSUpdates represents the OS update settings for an Apple platform. The
// shape is identical for macOS, iOS and iPadOS.
//
// Note that Fleet validates MinimumVersion against Apple's Software Lookup
// Service (https://gdmf.apple.com/v2/pmv) with an exact ProductVersion match,
// and only when the value changes in the request.
type AppleOSUpdates struct {
	MinimumVersion *string `json:"minimum_version,omitempty"`
	Deadline       *string `json:"deadline,omitempty"`
	UpdateNewHosts *bool   `json:"update_new_hosts,omitempty"`
	// DeadlineDays is the number of days after a version's release date before
	// the update is enforced. Fleet only accepts it alongside
	// MinimumVersion "latest", and rejects 0, so it stays a pointer: an unset
	// value must be omitted from the payload rather than serialised as 0.
	DeadlineDays *int64 `json:"deadline_days,omitempty"`
}

// WindowsUpdates represents Windows update settings. Both fields are always
// sent: Fleet clears enforcement only when both are null, and 0 is a valid
// deadline that forces updates immediately.
type WindowsUpdates struct {
	DeadlineDays    *int64 `json:"deadline_days"`
	GracePeriodDays *int64 `json:"grace_period_days"`
}

// TeamIntegrations represents team-level third-party integration settings.
//
// Fleet merges this block per sub-key, so omitting jira/zendesk leaves any
// globally-linked ticketing integrations untouched. They are not modelled here
// because Fleet rejects them unless an exactly matching integration already
// exists in the global config.
type TeamIntegrations struct {
	GoogleCalendar           *TeamGoogleCalendarIntegration `json:"google_calendar,omitempty"`
	ConditionalAccessEnabled *bool                          `json:"conditional_access_enabled,omitempty"`
}

// TeamGoogleCalendarIntegration represents the team's Google Calendar
// integration settings. Enabling it requires a Google Calendar integration in
// the global config.
type TeamGoogleCalendarIntegration struct {
	EnableCalendarEvents bool   `json:"enable_calendar_events"`
	WebhookURL           string `json:"webhook_url"`
}

// TeamFeatures represents a fleet's feature settings.
//
// Fleet merges this object per sub-key, so a nil field retains its stored
// value. HistoricalData and, since Fleet 4.91, EnableSoftwareInventory are
// writable via PATCH /fleets/{id}. EnableHostUsers is returned by the API but
// can only be set per-fleet through the GitOps /spec/fleets path, so it carries
// omitempty and is never populated on a request.
type TeamFeatures struct {
	EnableHostUsers         *bool                   `json:"enable_host_users,omitempty"`
	EnableSoftwareInventory *bool                   `json:"enable_software_inventory,omitempty"`
	HistoricalData          *HistoricalDataSettings `json:"historical_data,omitempty"`
}

// HistoricalDataSettings represents which historical datasets are collected.
// Each sub-key is merged independently, so a nil field retains its stored value.
type HistoricalDataSettings struct {
	Uptime          *bool `json:"uptime,omitempty"`
	Vulnerabilities *bool `json:"vulnerabilities,omitempty"`
}

// MacOSMDMSettings represents macOS MDM settings. CustomSettings stays
// omitted so a PATCH never touches configuration profiles.
type MacOSMDMSettings struct {
	CustomSettings []CustomSetting `json:"custom_settings,omitempty"`
	// EnableDiskEncryption enforces FileVault on the fleet's macOS hosts
	// (Fleet 4.92+).
	EnableDiskEncryption *bool `json:"enable_disk_encryption,omitempty"`
	// EnableEscrowDiskEncryptionKey makes Fleet escrow the FileVault recovery
	// key, independently of whether Fleet enforces FileVault (Fleet 4.92+).
	EnableEscrowDiskEncryptionKey *bool `json:"enable_escrow_disk_encryption_key,omitempty"`
}

// WindowsMDMSettings represents Windows MDM settings. CustomSettings stays
// omitted so a PATCH never touches configuration profiles.
type WindowsMDMSettings struct {
	CustomSettings []CustomSetting `json:"custom_settings,omitempty"`
	// EnableManagedLocalAccount turns on the managed local admin account that
	// fleetd creates on Windows hosts during enrollment (Fleet 4.91+, requires
	// fleetd 1.60.0+).
	EnableManagedLocalAccount *bool `json:"enable_managed_local_account,omitempty"`
	// EnableDiskEncryption enforces BitLocker on the fleet's Windows hosts
	// (Fleet 4.92+).
	EnableDiskEncryption *bool `json:"enable_disk_encryption,omitempty"`
	// RequireBitlockerPIN is the canonical home of the deprecated top-level
	// windows_require_bitlocker_pin key (Fleet 4.92+). Fleet refuses true
	// unless Windows disk encryption is enabled.
	RequireBitlockerPIN *bool `json:"require_bitlocker_pin,omitempty"`
}

// LinuxMDMSettings represents Linux MDM settings (Fleet 4.92+).
type LinuxMDMSettings struct {
	// EnableEscrowDiskEncryptionKey makes Fleet escrow the LUKS passphrase of
	// the fleet's Linux hosts.
	EnableEscrowDiskEncryptionKey *bool `json:"enable_escrow_disk_encryption_key,omitempty"`
}

// CustomSetting represents a custom configuration profile setting.
type CustomSetting struct {
	Path             string   `json:"path,omitempty"`
	Labels           []string `json:"labels,omitempty"`
	LabelsIncludeAll []string `json:"labels_include_all,omitempty"`
	LabelsIncludeAny []string `json:"labels_include_any,omitempty"`
	LabelsExcludeAny []string `json:"labels_exclude_any,omitempty"`
}

// HostExpirySettings represents host expiry configuration.
type HostExpirySettings struct {
	HostExpiryEnabled bool `json:"host_expiry_enabled"`
	HostExpiryWindow  int  `json:"host_expiry_window"`
}

// ListTeamsResponse represents the response from listing fleets.
type ListTeamsResponse struct {
	Teams []Team `json:"fleets"`
}

// GetTeamResponse represents the response from getting a fleet.
type GetTeamResponse struct {
	Team Team `json:"fleet"`
}

// CreateTeamRequest represents the request to create a fleet. Fleet ignores
// agent options here and copies the global ones; see ModifyTeamAgentOptions.
type CreateTeamRequest struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Secrets     []EnrollSecret `json:"secrets,omitempty"`
}

// UpdateTeamRequest represents the request to update a fleet. Agent options
// have their own endpoint; see ModifyTeamAgentOptions.
type UpdateTeamRequest struct {
	Name               string               `json:"name"`
	Description        string               `json:"description"`
	WebhookSettings    *TeamWebhookSettings `json:"webhook_settings,omitempty"`
	MDM                *TeamMDMSettings     `json:"mdm,omitempty"`
	Integrations       *TeamIntegrations    `json:"integrations,omitempty"`
	Features           *TeamFeatures        `json:"features,omitempty"`
	HostExpirySettings *HostExpirySettings  `json:"host_expiry_settings,omitempty"`
}

// ListTeams retrieves all fleets.
func (c *Client) ListTeams(ctx context.Context, page, perPage int) ([]Team, error) {
	params := make(map[string]string)
	if page > 0 {
		params["page"] = strconv.Itoa(page)
	}
	if perPage > 0 {
		params["per_page"] = strconv.Itoa(perPage)
	}

	var response ListTeamsResponse
	err := c.getCompat(ctx, "/fleets", params, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to list fleets: %w", err)
	}

	return response.Teams, nil
}

// GetTeam retrieves a fleet by ID.
func (c *Client) GetTeam(ctx context.Context, teamID int64) (*Team, error) {
	var response GetTeamResponse
	err := c.getCompat(ctx, fmt.Sprintf("/fleets/%d", teamID), nil, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to get fleet %d: %w", teamID, err)
	}

	return &response.Team, nil
}

// CreateTeam creates a new fleet.
func (c *Client) CreateTeam(ctx context.Context, req CreateTeamRequest) (*Team, error) {
	var response GetTeamResponse
	err := c.postReadCompat(ctx, "/fleets", req, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to create fleet: %w", err)
	}

	return &response.Team, nil
}

// UpdateTeam updates an existing fleet.
func (c *Client) UpdateTeam(ctx context.Context, teamID int64, req UpdateTeamRequest) (*Team, error) {
	var response GetTeamResponse
	err := c.patchCompat(ctx, fmt.Sprintf("/fleets/%d", teamID), req, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to update fleet %d: %w", teamID, err)
	}

	return &response.Team, nil
}

// DeleteTeam deletes a fleet by ID.
func (c *Client) DeleteTeam(ctx context.Context, teamID int64) error {
	err := c.Delete(ctx, fmt.Sprintf("/fleets/%d", teamID), nil, nil)
	if err != nil {
		return fmt.Errorf("failed to delete fleet %d: %w", teamID, err)
	}

	return nil
}

// ModifyTeamAgentOptions replaces a fleet's agent options with options, via
// the dedicated endpoint (PATCH /fleets/{id} ignores agent_options).
func (c *Client) ModifyTeamAgentOptions(ctx context.Context, teamID int64, options json.RawMessage) (*Team, error) {
	var response GetTeamResponse
	err := c.postReadCompat(ctx, fmt.Sprintf("/fleets/%d/agent_options", teamID), options, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to modify fleet %d agent options: %w", teamID, err)
	}

	return &response.Team, nil
}

// GetTeamEnrollSecrets retrieves the enrollment secrets for a fleet.
func (c *Client) GetTeamEnrollSecrets(ctx context.Context, teamID int64) ([]EnrollSecret, error) {
	var response struct {
		Secrets []EnrollSecret `json:"secrets"`
	}
	err := c.Get(ctx, fmt.Sprintf("/fleets/%d/secrets", teamID), nil, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to get fleet %d secrets: %w", teamID, err)
	}

	return response.Secrets, nil
}

// ModifyTeamEnrollSecrets modifies the enrollment secrets for a fleet.
func (c *Client) ModifyTeamEnrollSecrets(ctx context.Context, teamID int64, secrets []EnrollSecret) ([]EnrollSecret, error) {
	req := struct {
		Secrets []EnrollSecret `json:"secrets"`
	}{
		Secrets: secrets,
	}

	var response struct {
		Secrets []EnrollSecret `json:"secrets"`
	}
	err := c.Patch(ctx, fmt.Sprintf("/fleets/%d/secrets", teamID), req, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to modify fleet %d secrets: %w", teamID, err)
	}

	return response.Secrets, nil
}
