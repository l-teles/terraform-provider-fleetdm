package provider

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/l-teles/terraform-provider-fleetdm/internal/fleetdm"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                   = &PolicyResource{}
	_ resource.ResourceWithImportState    = &PolicyResource{}
	_ resource.ResourceWithValidateConfig = &PolicyResource{}
)

// NewPolicyResource creates a new policy resource.
func NewPolicyResource() resource.Resource {
	return &PolicyResource{}
}

// PolicyResource defines the resource implementation.
type PolicyResource struct {
	client *fleetdm.Client
}

// Attribute type maps for the computed nested echo objects returned by the
// Fleet API. Defined once so they can be reused by the data source.
var (
	policyInstallSoftwareAttrTypes = map[string]attr.Type{
		"name":                types.StringType,
		"software_title_id":   types.Int64Type,
		"software_package_id": types.Int64Type,
	}
	policyRunScriptAttrTypes = map[string]attr.Type{
		"name": types.StringType,
		"id":   types.Int64Type,
	}
	policyResendProfileAttrTypes = map[string]attr.Type{
		"profile_uuid": types.StringType,
		"name":         types.StringType,
	}
	policyPatchSoftwareAttrTypes = map[string]attr.Type{
		"name":              types.StringType,
		"display_name":      types.StringType,
		"software_title_id": types.Int64Type,
	}
)

// PolicyResourceModel describes the resource data model.
type PolicyResourceModel struct {
	ID                             types.Int64  `tfsdk:"id"`
	Name                           types.String `tfsdk:"name"`
	Description                    types.String `tfsdk:"description"`
	Query                          types.String `tfsdk:"query"`
	Critical                       types.Bool   `tfsdk:"critical"`
	Hidden                         types.Bool   `tfsdk:"hidden"`
	Resolution                     types.String `tfsdk:"resolution"`
	Platform                       types.List   `tfsdk:"platform"`
	TeamID                         types.Int64  `tfsdk:"team_id"`
	Type                           types.String `tfsdk:"type"`
	PatchSoftwareTitleID           types.Int64  `tfsdk:"patch_software_title_id"`
	SoftwareTitleID                types.Int64  `tfsdk:"software_title_id"`
	SoftwarePackageID              types.Int64  `tfsdk:"software_package_id"`
	ScriptID                       types.Int64  `tfsdk:"script_id"`
	ProfileUUID                    types.String `tfsdk:"profile_uuid"`
	LabelsIncludeAny               types.Set    `tfsdk:"labels_include_any"`
	LabelsExcludeAny               types.Set    `tfsdk:"labels_exclude_any"`
	LabelsIncludeAll               types.Set    `tfsdk:"labels_include_all"`
	LabelsExcludeAll               types.Set    `tfsdk:"labels_exclude_all"`
	CalendarEventsEnabled          types.Bool   `tfsdk:"calendar_events_enabled"`
	ConditionalAccessEnabled       types.Bool   `tfsdk:"conditional_access_enabled"`
	ConditionalAccessBypassEnabled types.Bool   `tfsdk:"conditional_access_bypass_enabled"`
	ContinuousAutomationsEnabled   types.Bool   `tfsdk:"continuous_automations_enabled"`
	PatchWhenClosed                types.Bool   `tfsdk:"patch_when_closed"`
	NotifyBeforePatching           types.Bool   `tfsdk:"notify_before_patching"`
	PatchDeadline                  types.Bool   `tfsdk:"patch_deadline"`
	AuthorID                       types.Int64  `tfsdk:"author_id"`
	AuthorName                     types.String `tfsdk:"author_name"`
	AuthorEmail                    types.String `tfsdk:"author_email"`
	PassingHostCount               types.Int64  `tfsdk:"passing_host_count"`
	FailingHostCount               types.Int64  `tfsdk:"failing_host_count"`
	FleetMaintained                types.Bool   `tfsdk:"fleet_maintained"`
	CreatedAt                      types.String `tfsdk:"created_at"`
	UpdatedAt                      types.String `tfsdk:"updated_at"`
	HostCountUpdatedAt             types.String `tfsdk:"host_count_updated_at"`
	InstallSoftware                types.Object `tfsdk:"install_software"`
	RunScript                      types.Object `tfsdk:"run_script"`
	PatchSoftware                  types.Object `tfsdk:"patch_software"`
	ResendConfigurationProfile     types.Object `tfsdk:"resend_configuration_profile"`
}

func (r *PolicyResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy"
}

func (r *PolicyResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a FleetDM policy. Policies are yes/no questions that define compliance checks for hosts.\n\n" +
			"**Note for users upgrading from older provider versions:** if you have a policy whose `script_id`, `software_title_id`, labels, or calendar/conditional-access settings were configured directly in the Fleet UI before this provider supported them, the next `terraform plan` after upgrading will show a diff that proposes to clear those values. Add the relevant fields to your HCL before applying if you want to preserve them.",

		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The unique identifier of the policy.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name of the policy. Must be unique.",
			},
			"description": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					// No static "" default, and state is reused when the
					// attribute is unset: Fleet generates a description for
					// type = "patch" policies, and a planned "" made the applied
					// value differ from the planned one, so Terraform failed
					// every patch-policy apply with "Provider produced
					// inconsistent result after apply". Mirrors `query`, which
					// Fleet also generates for patch policies.
					stringplanmodifier.UseStateForUnknown(),
				},
				MarkdownDescription: "A description of the policy. Fleet generates one for `type = \"patch\"` policies, so leaving it unset on a patch policy adopts Fleet's text. Once set, removing the attribute keeps the stored value rather than clearing it.",
			},
			"query": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				MarkdownDescription: "The SQL query that defines the policy. The policy passes if the query returns results. Required when `type = \"dynamic\"` (the default). Must be omitted when `type = \"patch\"` — Fleet generates the query automatically for patch policies.",
			},
			"critical": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether the policy is critical. Critical policies are highlighted in the UI. _Available in Fleet Premium._",
			},
			"hidden": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether to hide the policy from end users in Fleet Desktop. Cannot be `true` together with `conditional_access_enabled`, since end users must be able to see why their sign-in is blocked. Works on global and team policies. _Available in Fleet Premium 4.94+._",
			},
			"resolution": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					// Same reasoning as description: Fleet generates a
					// resolution for patch policies.
					stringplanmodifier.UseStateForUnknown(),
				},
				MarkdownDescription: "Instructions for resolving a failing policy check. Fleet generates them for `type = \"patch\"` policies, so leaving this unset on a patch policy adopts Fleet's text rather than an empty string.\n\n**Fleet API limitation:** once set to a non-empty value, `resolution` cannot be cleared via the API. Setting it to `\"\"` after the fact will appear as drift on every plan and never converge — destroy and recreate the policy if you need to remove the resolution.",
			},
			"platform": schema.ListAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "List of platforms this policy applies to (`darwin`, `linux`, `windows`, `chrome`). Empty list means all platforms. Must be omitted when `type = \"patch\"` — Fleet (4.84+) derives the effective platform from the patch target and rejects an explicit `platform`.\n\n**Fleet API limitation:** once set to a non-empty list, `platform` cannot be cleared via the API. The provider will plan a destroy+recreate when a previously-set list is changed back to an empty list — subset shrinks and value swaps (e.g. `[\"darwin\",\"linux\"]` → `[\"darwin\"]`, `[\"darwin\"]` → `[\"linux\"]`) stay in-place.",
				PlanModifiers: []planmodifier.List{
					requireReplaceOnPlatformShrink(),
				},
			},
			"team_id": schema.Int64Attribute{
				Optional: true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
				MarkdownDescription: "The ID of the team this policy belongs to. `0` is Unassigned (\"No team\"), which also accepts `script_id`, `software_title_id`, `software_package_id` and `profile_uuid`. If not specified, the policy is global. Changing this field forces the policy to be destroyed and recreated — Fleet stores team and global policies under separate endpoints, so a policy cannot be moved in-place. The team-only fields below (`type` = `\"patch\"`, `patch_software_title_id`, `software_title_id`, `software_package_id`, `script_id`, `profile_uuid`, `calendar_events_enabled`, `conditional_access_enabled`, `conditional_access_bypass_enabled`) require this to be set.",
			},
			"type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("dynamic"),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				MarkdownDescription: "The type of the policy. One of `dynamic` (classic policy with an editable query) or `patch` (tied to `patch_software_title_id` and automatically updated to include the newest Fleet-maintained app version). Immutable after create — changing this triggers a replacement. _Available in Fleet Premium, team policies only._",
			},
			"patch_software_title_id": schema.Int64Attribute{
				Optional: true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
				MarkdownDescription: "ID of the Fleet-maintained software title to create a patch policy for. Required when `type = \"patch\"`. Immutable after create — changing this triggers a replacement. _Available in Fleet Premium, team policies only._",
			},
			"software_title_id": schema.Int64Attribute{
				Optional: true,
				MarkdownDescription: "ID of the software title to install when this policy fails. Wires Fleet's `install_software` policy automation to a software title — this is the **canonical place to attach an install-software policy to a software title from Terraform**, because Fleet's API models the relationship on the policy side (the `fleetdm_software_custom_package` / `fleetdm_software_app_store_app` / `fleetdm_software_fleet_maintained_app` resources expose the resulting attachments through their read-only `automatic_install_policies` attribute, but do not accept them as input). " +
					"Typically referenced as `fleetdm_software_custom_package.<name>.title_id`. " +
					"Set to `null` to clear the install-software automation. " +
					"Note: when a software resource is created with `automatic_install_policy = true`, Fleet mints its own policy under the hood — that policy is not managed by Terraform and should not be re-declared here. " +
					"_Available in Fleet Premium, team policies only._",
			},
			"software_package_id": schema.Int64Attribute{
				Optional: true,
				MarkdownDescription: "ID of the package of `software_title_id` to install when the policy fails, for titles with more than one package. Requires `software_title_id`. " +
					"When unset, Fleet installs the title's first-added package. Every apply sends the policy's full automation settings, so a package chosen outside Terraform is reset to that default unless it is set here. " +
					"_Available in Fleet Premium 4.92+, team policies only._",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
					int64validator.AlsoRequires(path.MatchRoot("software_title_id")),
				},
			},
			"script_id": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "ID of the script to run if the policy fails. Set to `null` to clear the run-script automation. _Available in Fleet Premium, team policies only._",
			},
			"profile_uuid": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "UUID of the configuration profile to resend to hosts that fail the policy, typically `fleetdm_configuration_profile.<name>.profile_uuid`. " +
					"Fleet accepts Apple configuration profiles and Windows profiles, but not Apple declarations (DDM). The policy's `platform` must include `darwin` or `windows`, or be empty (all platforms). " +
					"Set to `null` to clear the automation. A profile attached outside Terraform is read into state and cleared on the next apply unless it is set here. _Available in Fleet Premium 4.92+, team policies only._",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"labels_include_any": schema.SetAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Target only hosts that have any of the specified labels. Mutually exclusive with `labels_include_all`. Order-insensitive. _Available in Fleet Premium._",
			},
			"labels_exclude_any": schema.SetAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Target only hosts that do not have any of the specified labels. Mutually exclusive with `labels_exclude_all`. Order-insensitive. _Available in Fleet Premium._",
			},
			"labels_include_all": schema.SetAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Target only hosts that have all of the specified labels. Mutually exclusive with `labels_include_any`. Order-insensitive. _Available in Fleet Premium 4.90+._",
			},
			"labels_exclude_all": schema.SetAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Exclude hosts that have all of the specified labels. Mutually exclusive with `labels_exclude_any`. Order-insensitive. _Available in Fleet Premium 4.90+._",
			},
			"calendar_events_enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether to trigger calendar events when the policy is failing. Requires `team_id` — only supported on team policies. _Available in Fleet Premium._",
			},
			"conditional_access_enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether to block single sign-on for end users whose hosts fail this policy. Requires `team_id` — only supported on team policies. _Available in Fleet Premium._",
			},
			"conditional_access_bypass_enabled": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Allow end users to bypass conditional access for this policy for a single Okta login. Ignored when `conditional_access_enabled` is `false`, when Okta conditional access is not configured, or when bypass is disabled in org settings. When unset, Fleet's default of `true` applies. Requires `team_id` — only supported on team policies. _Available in Fleet Premium._",
			},
			"continuous_automations_enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether the policy's automations re-run on every failing check instead of only on the transition into failing. Requires `team_id` — Fleet rejects the field on global policies. _Available in Fleet Premium 4.90+._",
			},
			"patch_when_closed": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "Only patch the app on a host while it is not running. Requires `type = \"patch\"`, " +
					"`continuous_automations_enabled = true`, and `team_id` — Fleet silently drops the field on a global policy. " +
					"Mutually exclusive with `notify_before_patching` and `patch_deadline`. _Available in Fleet Premium 4.91+._\n\n" +
					"~> **Interaction with the installer resource:** Fleet implements this by writing a managed `pre_install_query` onto the " +
					"patch target's installer. Leave `pre_install_query` unset on the installer resource so Terraform does not take that query over.",
			},
			"notify_before_patching": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "While the app is open, skip the patch and have Fleet Desktop warn the end user 1 hour and again 5 minutes " +
					"before it closes and updates the app. Requires `type = \"patch\"`, `continuous_automations_enabled = true`, `team_id`, " +
					"a macOS Fleet-maintained app as the patch target, and Fleet Desktop 1.5.0 on the host. Mutually exclusive with " +
					"`patch_when_closed` and `patch_deadline`. _Available in Fleet Premium 4.93+._\n\n" +
					"~> **Interaction with the installer resource:** like `patch_when_closed`, this makes Fleet write a managed " +
					"`pre_install_query` onto the installer. Leave `pre_install_query` unset on the installer resource.",
			},
			"patch_deadline": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "While the app is open, skip the patch and have Fleet Desktop warn the end user before the fleet's " +
					"next patch deadline, when Fleet closes and updates the app. Requires `type = \"patch\"`, " +
					"`continuous_automations_enabled = true`, `team_id`, and a macOS Fleet-maintained app as the patch target. " +
					"Mutually exclusive with `patch_when_closed` and `notify_before_patching`. _Available in Fleet Premium 4.95+._\n\n" +
					"~> **Interaction with the installer resource:** like `patch_when_closed`, this makes Fleet write a managed " +
					"`pre_install_query` onto the installer. Leave `pre_install_query` unset on the installer resource.",
			},
			"author_id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The ID of the user who created the policy.",
			},
			"author_name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The name of the user who created the policy.",
			},
			"author_email": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The email of the user who created the policy.",
			},
			"passing_host_count": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The number of hosts passing this policy.",
			},
			"failing_host_count": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The number of hosts failing this policy.",
			},
			"fleet_maintained": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the policy is maintained by Fleet (Fleet-maintained policies cannot be edited).",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the policy was created.",
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the policy was last updated.",
			},
			"host_count_updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the passing/failing host counts were last refreshed.",
			},
			"install_software": schema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Echo of the install-software automation attached to this policy. Populated by the Fleet API; mirror of `software_title_id` with the human-readable software name.",
				Attributes: map[string]schema.Attribute{
					"name":              schema.StringAttribute{Computed: true},
					"software_title_id": schema.Int64Attribute{Computed: true},
					"software_package_id": schema.Int64Attribute{
						Computed:            true,
						MarkdownDescription: "ID of the package Fleet installs, including the default one when `software_package_id` is unset. Null for App Store (VPP) apps and on Fleet versions before 4.92.",
					},
				},
			},
			"run_script": schema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Echo of the run-script automation attached to this policy. Populated by the Fleet API; mirror of `script_id` with the human-readable script name.",
				Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{Computed: true},
					"id":   schema.Int64Attribute{Computed: true},
				},
			},
			"resend_configuration_profile": schema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Echo of the resend-configuration-profile automation attached to this policy. Populated by the Fleet API (4.92+); mirror of `profile_uuid` with the human-readable profile name.",
				Attributes: map[string]schema.Attribute{
					"profile_uuid": schema.StringAttribute{Computed: true},
					"name":         schema.StringAttribute{Computed: true},
				},
			},
			"patch_software": schema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Echo of the patch-software target for `type = \"patch\"` policies. Populated by the Fleet API.",
				Attributes: map[string]schema.Attribute{
					"name":              schema.StringAttribute{Computed: true},
					"display_name":      schema.StringAttribute{Computed: true},
					"software_title_id": schema.Int64Attribute{Computed: true},
				},
			},
		},
	}
}

func (r *PolicyResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics, "Resource")
}

// policyLabelSelectorConfig pairs one of the four label-scoping attributes
// with its configured value, so ValidateConfig can iterate them.
type policyLabelSelectorConfig struct {
	attrPath string
	value    types.Set
}

// knownStringSetValues returns the decided string elements of a set. A null or
// unknown set yields nothing, as do individual unknown elements: cross-
// attribute checks can only be enforced against values that are already known
// at plan time, and anything else defers to the API's own validation.
func knownStringSetValues(set types.Set) []string {
	if set.IsNull() || set.IsUnknown() {
		return nil
	}
	out := make([]string, 0, len(set.Elements()))
	for _, elem := range set.Elements() {
		str, ok := elem.(types.String)
		if !ok || str.IsNull() || str.IsUnknown() {
			continue
		}
		out = append(out, str.ValueString())
	}
	return out
}

// ValidateConfig enforces:
//   - `type` must be one of "dynamic" or "patch".
//   - At most one "include" label selector and at most one "exclude" label
//     selector; an include and an exclude selector may be combined, but no
//     single label may appear on both sides.
//   - When `type = "patch"`: `patch_software_title_id` and `team_id` are required.
//   - `patch_software_title_id` is only meaningful when `type = "patch"`.
//   - Team-only fields (`script_id`, `software_title_id`, `software_package_id`,
//     `profile_uuid`, the calendar/CA toggles, `continuous_automations_enabled`)
//     require `team_id` to be set.
//   - `profile_uuid` requires a platform list that includes darwin or windows,
//     or no platform at all.
//   - `hidden` and `conditional_access_enabled` cannot both be true.
//
// Catching these at plan time (instead of letting the API reject them at
// apply time) saves users a wasted apply cycle and produces clearer errors.
func (r *PolicyResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var data PolicyResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !data.Type.IsNull() && !data.Type.IsUnknown() {
		switch data.Type.ValueString() {
		case "dynamic", "patch":
		default:
			resp.Diagnostics.AddAttributeError(
				path.Root("type"),
				"Invalid type",
				fmt.Sprintf("type must be one of \"dynamic\" or \"patch\", got: %q. Omit the attribute to use the default (\"dynamic\").", data.Type.ValueString()),
			)
		}
	}

	// Fleet 4.90 accepts one "include" selector alongside one "exclude"
	// selector, but rejects two selectors of the same direction with
	// "policy can include at most one of labels_include_any or
	// labels_include_all". Mirror that rule so users get the error at plan
	// time.
	includeSelectors := []policyLabelSelectorConfig{
		{"labels_include_any", data.LabelsIncludeAny},
		{"labels_include_all", data.LabelsIncludeAll},
	}
	excludeSelectors := []policyLabelSelectorConfig{
		{"labels_exclude_any", data.LabelsExcludeAny},
		{"labels_exclude_all", data.LabelsExcludeAll},
	}
	labelSet := func(s types.Set) bool {
		return !s.IsNull() && !s.IsUnknown() && len(s.Elements()) > 0
	}
	for _, pair := range [][]policyLabelSelectorConfig{includeSelectors, excludeSelectors} {
		if labelSet(pair[0].value) && labelSet(pair[1].value) {
			resp.Diagnostics.AddAttributeError(
				path.Root(pair[1].attrPath),
				"Conflicting label selectors",
				fmt.Sprintf("Only one of %s or %s can be set on a policy.", pair[0].attrPath, pair[1].attrPath),
			)
		}
	}

	// Reject explicit empty sets — Fleet's API maps "no labels" to a null
	// response, which we surface as SetNull. An explicit empty set in HCL
	// would never converge with that null state. Tell users to omit the
	// attribute (or set it to null) instead.
	for _, selector := range slices.Concat(includeSelectors, excludeSelectors) {
		if !selector.value.IsNull() && !selector.value.IsUnknown() && len(selector.value.Elements()) == 0 {
			resp.Diagnostics.AddAttributeError(
				path.Root(selector.attrPath),
				"Empty set not allowed",
				fmt.Sprintf("To clear %s, omit the attribute or set it to null. An explicit empty set causes perpetual drift.", selector.attrPath),
			)
		}
	}

	// Fleet also rejects a single label named on both sides of the
	// include/exclude split with `label %q cannot appear in both an include
	// and an exclude list`. That constraint only became reachable in 4.90,
	// where an include and an exclude selector can be combined at all.
	includedLabels := make(map[string]struct{})
	for _, selector := range includeSelectors {
		for _, name := range knownStringSetValues(selector.value) {
			includedLabels[name] = struct{}{}
		}
	}
	for _, selector := range excludeSelectors {
		for _, name := range knownStringSetValues(selector.value) {
			if _, both := includedLabels[name]; both {
				resp.Diagnostics.AddAttributeError(
					path.Root(selector.attrPath),
					"Label in both an include and an exclude selector",
					fmt.Sprintf("Label %q is named by an include selector as well as by %s. Fleet rejects a policy that both includes and excludes the same label.", name, selector.attrPath),
				)
			}
		}
	}

	// team_id often references a not-yet-created fleetdm_fleet resource,
	// so it can be Unknown at plan time. We can only enforce team-only
	// constraints when team_id is fully known: Null means "definitely a
	// global policy", a known positive int means "definitely a team
	// policy". Unknown values defer to the API's runtime check.
	teamKnown := !data.TeamID.IsUnknown()
	teamSet := teamKnown && !data.TeamID.IsNull() && data.TeamID.ValueInt64() > 0
	// `patch_software_title_id` is required when type = "patch", but the
	// "required" check must only fire when the value is KNOWN-null. Treating
	// Unknown as "not set" rejects valid configurations where the field
	// references another resource's attribute (e.g.,
	// `values(fleetdm_software_fleet_maintained_app.X)[0].id`), because
	// ValidateConfig runs before cross-resource references resolve. Mirrors
	// the existing `query`/`type` "decided vs unknown" pattern below.
	patchTitleDecided := !data.PatchSoftwareTitleID.IsUnknown()
	patchTitleSet := patchTitleDecided && !data.PatchSoftwareTitleID.IsNull()
	// Same rationale for type: only enforce patch-vs-dynamic constraints
	// when type is known. An Unknown type (e.g., referenced from another
	// computed value) might still resolve to "patch" at apply time.
	// Treating Null as "known dynamic" — when the user omits type, the
	// schema default of "dynamic" kicks in at apply time, so we can
	// enforce dynamic-policy constraints already at plan time.
	typeKnown := !data.Type.IsUnknown()
	isPatchType := typeKnown && data.Type.ValueString() == "patch"

	// Three predicates capture the states we care about for query:
	//   - queryDecided: not Unknown (Null counts as "decided to be missing")
	//   - queryConfigured: user wrote query in HCL with any value, including ""
	//   - querySet: user wrote query in HCL with a non-empty value
	// Patch policies must omit query entirely (or set it to null); any
	// configured value, including "", is invalid. Dynamic policies must
	// have query set to a non-empty value.
	queryDecided := !data.Query.IsUnknown()
	queryConfigured := queryDecided && !data.Query.IsNull()
	querySet := queryConfigured && data.Query.ValueString() != ""

	// Same null/unknown semantics as query: "configured" means the user
	// wrote the attribute in HCL (with any value, including an empty list).
	// An empty list still causes perpetual drift on patch policies because
	// Fleet returns its derived platform in the response.
	platformConfigured := !data.Platform.IsUnknown() && !data.Platform.IsNull()

	if isPatchType {
		// Only flag the required-missing error when the value is fully known
		// to be null. Unknown values defer to the API's runtime check.
		if patchTitleDecided && !patchTitleSet {
			resp.Diagnostics.AddAttributeError(
				path.Root("patch_software_title_id"),
				"Missing required value",
				"patch_software_title_id is required when type = \"patch\".",
			)
		}
		if teamKnown && !teamSet {
			resp.Diagnostics.AddAttributeError(
				path.Root("team_id"),
				"Missing required value",
				"team_id is required when type = \"patch\" — patch policies are team-only.",
			)
		}
		if queryConfigured {
			resp.Diagnostics.AddAttributeError(
				path.Root("query"),
				"Unsupported field",
				"query is not supported when type = \"patch\" — Fleet generates the query automatically for patch policies. Omit the attribute (or set it to null); explicit empty strings cause perpetual drift because Fleet returns its generated query.",
			)
		}
		if platformConfigured {
			resp.Diagnostics.AddAttributeError(
				path.Root("platform"),
				"Unsupported field",
				"platform is not supported when type = \"patch\" — Fleet (4.84+) rejects `platform` on patch policies and derives the effective platform from the patch target. Omit the attribute (or set it to null).",
			)
		}
	} else {
		if typeKnown && patchTitleSet {
			resp.Diagnostics.AddAttributeError(
				path.Root("patch_software_title_id"),
				"Unsupported field",
				"patch_software_title_id is only meaningful when type = \"patch\".",
			)
		}
		// For dynamic (default) policies, query is required. Only flag
		// when query is fully known to be empty/null — Unknown values
		// defer to the API.
		if typeKnown && queryDecided && !querySet {
			resp.Diagnostics.AddAttributeError(
				path.Root("query"),
				"Missing required value",
				"query is required for type = \"dynamic\" policies (the default).",
			)
		}
	}

	// The patch options only mean anything on a patch policy, and Fleet
	// additionally refuses them unless the policy's automations re-run on every
	// failing check. Verified against Fleet 4.91 (patch_when_closed) and in the
	// 4.93 / 4.95 source (notify_before_patching, patch_deadline):
	//   - on a non-patch policy: 400 `"<flag>" is only supported for patch policies`
	//   - with continuous automations off: 400 `If "<flag>" is true,
	//     "continuous_automations_enabled" can't be set to false.`
	//   - more than one on: 400 `Only one of "patch_when_closed",
	//     "notify_before_patching", or "patch_deadline" can be set to true.`
	// notify_before_patching and patch_deadline also need a macOS patch target,
	// which only the API can check. Only enforce when a flag is known to be
	// true; Unknown defers to the API.
	for _, f := range []struct {
		attr string
		on   bool
	}{
		{"patch_when_closed", boolKnownTrue(data.PatchWhenClosed)},
		{"notify_before_patching", boolKnownTrue(data.NotifyBeforePatching)},
		{"patch_deadline", boolKnownTrue(data.PatchDeadline)},
	} {
		if !f.on {
			continue
		}
		if typeKnown && !isPatchType {
			resp.Diagnostics.AddAttributeError(
				path.Root(f.attr),
				"Unsupported field",
				f.attr+" is only supported when type = \"patch\".",
			)
		}
		if !data.ContinuousAutomationsEnabled.IsUnknown() && !data.ContinuousAutomationsEnabled.ValueBool() {
			resp.Diagnostics.AddAttributeError(
				path.Root("continuous_automations_enabled"),
				"Missing required value",
				"continuous_automations_enabled must be true when "+f.attr+" is true.",
			)
		}
	}
	// Fleet rejects this pair with `"hidden" and "conditional_access_enabled"
	// cannot both be set` (fleet.PolicyVerifyHidden, 4.94).
	if boolKnownTrue(data.Hidden) && boolKnownTrue(data.ConditionalAccessEnabled) {
		resp.Diagnostics.AddAttributeError(
			path.Root("hidden"),
			"Conflicting policy options",
			"hidden and conditional_access_enabled cannot both be true: end users must be able to see a policy that blocks their sign-in.",
		)
	}

	checkPatchOptionsExclusive(data, &resp.Diagnostics)

	// Fleet only resends profiles to macOS and Windows hosts, so it rejects a
	// profile_uuid on a policy whose platform list names neither (an empty
	// list means all platforms and is accepted). Unknown elements defer to
	// the API.
	profileSet := !data.ProfileUUID.IsNull() && !data.ProfileUUID.IsUnknown() && data.ProfileUUID.ValueString() != ""
	if profileSet && !isPatchType && platformConfigured && !policyPlatformsCanResendProfile(data.Platform) {
		resp.Diagnostics.AddAttributeError(
			path.Root("profile_uuid"),
			"Unsupported platform",
			"profile_uuid is only supported on policies whose platform includes \"darwin\" or \"windows\", or that target all platforms (platform empty or unset).",
		)
	}

	// Team-only fields. Each pair: (model attribute, schema path, "set" predicate).
	type teamOnly struct {
		attrPath string
		isSet    bool
		// unassignedOK means Fleet also accepts the field on Unassigned
		// (team_id = 0) policies.
		unassignedOK bool
	}
	// "Set" means "explicitly written in HCL" (config is non-null and
	// non-unknown). For booleans, an explicit `false` still counts as
	// set — the user wrote the line, even if the value happens to match
	// the default — so we don't gate on .ValueBool() here.
	checks := []teamOnly{
		{"script_id", !data.ScriptID.IsNull() && !data.ScriptID.IsUnknown(), true},
		{"software_title_id", !data.SoftwareTitleID.IsNull() && !data.SoftwareTitleID.IsUnknown(), true},
		{"software_package_id", !data.SoftwarePackageID.IsNull() && !data.SoftwarePackageID.IsUnknown(), true},
		{"profile_uuid", !data.ProfileUUID.IsNull() && !data.ProfileUUID.IsUnknown(), true},
		{"calendar_events_enabled", !data.CalendarEventsEnabled.IsNull() && !data.CalendarEventsEnabled.IsUnknown(), false},
		{"conditional_access_enabled", !data.ConditionalAccessEnabled.IsNull() && !data.ConditionalAccessEnabled.IsUnknown(), false},
		{"conditional_access_bypass_enabled", !data.ConditionalAccessBypassEnabled.IsNull() && !data.ConditionalAccessBypassEnabled.IsUnknown(), false},
		{"continuous_automations_enabled", !data.ContinuousAutomationsEnabled.IsNull() && !data.ContinuousAutomationsEnabled.IsUnknown(), false},
		{"patch_when_closed", !data.PatchWhenClosed.IsNull() && !data.PatchWhenClosed.IsUnknown(), false},
		{"notify_before_patching", !data.NotifyBeforePatching.IsNull() && !data.NotifyBeforePatching.IsUnknown(), false},
		{"patch_deadline", !data.PatchDeadline.IsNull() && !data.PatchDeadline.IsUnknown(), false},
	}
	unassigned := teamKnown && !data.TeamID.IsNull() && data.TeamID.ValueInt64() == 0
	if teamKnown && !teamSet {
		for _, c := range checks {
			if c.isSet && (!unassigned || !c.unassignedOK) {
				resp.Diagnostics.AddAttributeError(
					path.Root(c.attrPath),
					"team_id required",
					fmt.Sprintf("%s is only supported on team policies — set team_id to use it.", c.attrPath),
				)
			}
		}
	}
}

func (r *PolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data PolicyResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply-side counterpart of the ValidateConfig deferral: ValidateConfig
	// allows `patch_software_title_id` to be Unknown for type=patch policies
	// so cross-resource references can plan. By Create time the reference
	// has resolved — if it resolved to Null, we surface the friendlier
	// "required" error here instead of letting Fleet's API reject the
	// request with a less actionable 4xx.
	if data.Type.ValueString() == "patch" && data.PatchSoftwareTitleID.IsNull() {
		resp.Diagnostics.AddAttributeError(
			path.Root("patch_software_title_id"),
			"Missing required value",
			"patch_software_title_id is required when type = \"patch\". The configured value resolved to null at apply time.",
		)
		return
	}
	checkPatchOptionsAtApply(data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq := fleetdm.CreatePolicyRequest{
		Name:                         data.Name.ValueString(),
		Description:                  data.Description.ValueString(),
		Query:                        policyQueryForRequest(data),
		Critical:                     data.Critical.ValueBool(),
		Resolution:                   data.Resolution.ValueString(),
		Platform:                     policyPlatformForRequest(ctx, data),
		Type:                         data.Type.ValueString(),
		PatchSoftwareTitleID:         optionalIntPtr(data.PatchSoftwareTitleID),
		SoftwareTitleID:              optionalIntPtr(data.SoftwareTitleID),
		SoftwarePackageID:            data.SoftwarePackageID.ValueInt64Pointer(),
		ScriptID:                     optionalIntPtr(data.ScriptID),
		ProfileUUID:                  data.ProfileUUID.ValueStringPointer(),
		ContinuousAutomationsEnabled: data.ContinuousAutomationsEnabled.ValueBool(),
		PatchWhenClosed:              data.PatchWhenClosed.ValueBool(),
		NotifyBeforePatching:         data.NotifyBeforePatching.ValueBool(),
		PatchDeadline:                data.PatchDeadline.ValueBool(),
		Hidden:                       data.Hidden.ValueBool(),
		LabelsIncludeAny:             stringSetToSlice(ctx, data.LabelsIncludeAny, &resp.Diagnostics),
		LabelsExcludeAny:             stringSetToSlice(ctx, data.LabelsExcludeAny, &resp.Diagnostics),
		LabelsIncludeAll:             stringSetToSlice(ctx, data.LabelsIncludeAll, &resp.Diagnostics),
		LabelsExcludeAll:             stringSetToSlice(ctx, data.LabelsExcludeAll, &resp.Diagnostics),
		CalendarEventsEnabled:        boolKnownTrue(data.CalendarEventsEnabled),
		ConditionalAccessEnabled:     boolKnownTrue(data.ConditionalAccessEnabled),
	}
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := r.client.CreatePolicy(ctx, optionalIntPtr(data.TeamID), createReq)
	if err != nil {
		resp.Diagnostics.AddError("Error Creating FleetDM Policy", fmt.Sprintf("Unable to create policy: %s", err))
		return
	}

	// calendar_events_enabled, conditional_access_enabled, and
	// conditional_access_bypass_enabled are not accepted by the Create
	// endpoint — they can only be set via PATCH. If the user planned any
	// non-default value for these on a team policy, follow up with an
	// immediate Update so the resource ends up in the planned state in a
	// single apply.
	if isTeamPolicy(data.TeamID) && policyNeedsAutomationFollowup(data) {
		createdID := policy.ID
		updateReq := buildPolicyUpdateRequest(ctx, data, policyPriorAutomations{}, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		updated, updateErr := r.client.UpdatePolicy(ctx, createdID, optionalIntPtr(data.TeamID), updateReq)
		if updateErr != nil {
			resp.Diagnostics.AddError("Error Applying Policy Automation Settings",
				fmt.Sprintf("Policy was created (id=%d) but applying calendar/conditional-access settings via PATCH failed: %s", createdID, updateErr))
			return
		}
		policy = updated
	}

	planned := policyPriorAutomations{SoftwarePackageID: data.SoftwarePackageID, ProfileUUID: data.ProfileUUID, NotifyBeforePatching: data.NotifyBeforePatching, PatchDeadline: data.PatchDeadline, Hidden: data.Hidden}
	r.mapPolicyToModel(ctx, policy, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	var echo diag.Diagnostics
	checkPolicyAutomationsEchoed(planned, data, &echo)
	if echo.HasError() {
		// Nothing is in state yet, so the policy Fleet just created would be
		// orphaned and a retry would create a second one. Remove it.
		if err := r.client.DeletePolicy(ctx, policy.ID, optionalIntPtr(data.TeamID)); err != nil {
			echo.AddError("Error Cleaning Up FleetDM Policy",
				fmt.Sprintf("Policy %d was created but its automation was not applied, and deleting it again failed: %s. Delete it in Fleet or import it.", policy.ID, err))
		}
		resp.Diagnostics.Append(echo...)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *PolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data PolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := r.client.GetPolicy(ctx, int(data.ID.ValueInt64()), optionalIntPtr(data.TeamID))
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error Reading FleetDM Policy", fmt.Sprintf("Unable to read policy: %s", err))
		return
	}

	r.mapPolicyToModel(ctx, policy, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *PolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data PolicyResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var prior policyPriorAutomations
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("software_package_id"), &prior.SoftwarePackageID)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("profile_uuid"), &prior.ProfileUUID)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("continuous_automations_enabled"), &prior.ContinuousAutomationsEnabled)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("patch_when_closed"), &prior.PatchWhenClosed)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("notify_before_patching"), &prior.NotifyBeforePatching)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("patch_deadline"), &prior.PatchDeadline)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("critical"), &prior.Critical)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("hidden"), &prior.Hidden)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("calendar_events_enabled"), &prior.CalendarEventsEnabled)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("conditional_access_enabled"), &prior.ConditionalAccessEnabled)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("software_title_id"), &prior.SoftwareTitleID)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("script_id"), &prior.ScriptID)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("labels_include_any"), &prior.LabelsIncludeAny)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("labels_exclude_any"), &prior.LabelsExcludeAny)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("labels_include_all"), &prior.LabelsIncludeAll)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("labels_exclude_all"), &prior.LabelsExcludeAll)...)
	if resp.Diagnostics.HasError() {
		return
	}

	checkPatchOptionsAtApply(data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	updateReq := buildPolicyUpdateRequest(ctx, data, prior, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	policy, err := r.client.UpdatePolicy(ctx, int(data.ID.ValueInt64()), optionalIntPtr(data.TeamID), updateReq)
	if err != nil {
		resp.Diagnostics.AddError("Error Updating FleetDM Policy", fmt.Sprintf("Unable to update policy: %s", err))
		return
	}

	planned := policyPriorAutomations{SoftwarePackageID: data.SoftwarePackageID, ProfileUUID: data.ProfileUUID, NotifyBeforePatching: data.NotifyBeforePatching, PatchDeadline: data.PatchDeadline, Hidden: data.Hidden}
	r.mapPolicyToModel(ctx, policy, &data, &resp.Diagnostics)
	checkPolicyAutomationsEchoed(planned, data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *PolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data PolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeletePolicy(ctx, int(data.ID.ValueInt64()), optionalIntPtr(data.TeamID))
	if err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error Deleting FleetDM Policy", fmt.Sprintf("Unable to delete policy: %s", err))
		return
	}
}

// ImportState supports two formats:
//
//   - "<policy_id>" — global policy (e.g., terraform import fleetdm_policy.foo 42).
//   - "<team_id>:<policy_id>" — team policy (e.g., terraform import fleetdm_policy.foo 7:42).
//
// Without the team_id prefix, Read calls Fleet's global-policy endpoint
// and 404s on team policies. The colon-separated form lets users import
// either kind cleanly.
func (r *PolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, ":")
	switch len(parts) {
	case 1:
		policyID, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			resp.Diagnostics.AddError(
				"Invalid import ID",
				fmt.Sprintf("Could not parse policy ID %q as an integer: %s", parts[0], err),
			)
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), policyID)...)
	case 2:
		teamID, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			resp.Diagnostics.AddError(
				"Invalid import ID",
				fmt.Sprintf("Could not parse team ID %q as an integer: %s", parts[0], err),
			)
			return
		}
		policyID, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			resp.Diagnostics.AddError(
				"Invalid import ID",
				fmt.Sprintf("Could not parse policy ID %q as an integer: %s", parts[1], err),
			)
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), policyID)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
	default:
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("Expected %q for global policies or %q for team policies, got: %q", "<policy_id>", "<team_id>:<policy_id>", req.ID),
		)
	}
}

// mapPolicyToModel copies an API Policy into the Terraform model. Pulls the
// flat-input fields (script_id, software_title_id) out of the nested response
// objects (run_script, install_software) so users can manage them as scalars.
func (r *PolicyResource) mapPolicyToModel(ctx context.Context, policy *fleetdm.Policy, data *PolicyResourceModel, diags *diag.Diagnostics) {
	data.ID = types.Int64Value(int64(policy.ID))
	data.Name = types.StringValue(policy.Name)
	data.Description = types.StringValue(policy.Description)
	data.Query = types.StringValue(policy.Query)
	data.Critical = types.BoolValue(policy.Critical)
	data.Resolution = types.StringValue(policy.Resolution)
	data.Platform = platformStringToList(policy.Platform)
	data.AuthorID = types.Int64Value(int64(policy.AuthorID))
	data.AuthorName = types.StringValue(policy.AuthorName)
	data.AuthorEmail = types.StringValue(policy.AuthorEmail)
	data.PassingHostCount = types.Int64Value(int64(policy.PassingHostCount))
	data.FailingHostCount = types.Int64Value(int64(policy.FailingHostCount))
	data.TeamID = intPtrToInt64(policy.TeamID)

	// Fleet's API returns an empty string for `type` on legacy policies and
	// occasionally on global policies. Normalize to the schema default so
	// state matches the planner's "dynamic" default and we don't see
	// perpetual diffs.
	policyType := policy.Type
	if policyType == "" {
		policyType = "dynamic"
	}
	data.Type = types.StringValue(policyType)
	data.LabelsIncludeAny = policyLabelsToSet(policy.LabelsIncludeAny)
	data.LabelsExcludeAny = policyLabelsToSet(policy.LabelsExcludeAny)
	data.LabelsIncludeAll = policyLabelsToSet(policy.LabelsIncludeAll)
	data.LabelsExcludeAll = policyLabelsToSet(policy.LabelsExcludeAll)
	data.CalendarEventsEnabled = types.BoolValue(policy.CalendarEventsEnabled)
	data.ConditionalAccessEnabled = types.BoolValue(policy.ConditionalAccessEnabled)
	data.Hidden = types.BoolValue(policy.Hidden)
	data.ContinuousAutomationsEnabled = types.BoolValue(policy.ContinuousAutomationsEnabled)
	data.PatchWhenClosed = types.BoolValue(policy.PatchWhenClosed)
	data.NotifyBeforePatching = types.BoolValue(policy.NotifyBeforePatching)
	data.PatchDeadline = types.BoolValue(policy.PatchDeadline)
	// Fleet doesn't echo conditional_access_bypass_enabled in the response;
	// the planner-supplied value (config or default) is left unchanged.

	data.FleetMaintained = types.BoolValue(policy.FleetMaintained)
	data.CreatedAt = types.StringValue(policy.CreatedAt)
	data.UpdatedAt = types.StringValue(policy.UpdatedAt)
	data.HostCountUpdatedAt = stringPtrToString(policy.HostCountUpdatedAt)

	data.SoftwareTitleID, data.InstallSoftware = mapInstallSoftware(policy.InstallSoftware, diags)
	data.SoftwarePackageID = mapSoftwarePackageID(data.SoftwarePackageID, policy.InstallSoftware)
	data.ScriptID, data.RunScript = mapRunScript(policy.RunScript, diags)
	data.ProfileUUID, data.ResendConfigurationProfile = mapResendProfile(policy.ResendConfigurationProfile, diags)
	data.PatchSoftwareTitleID, data.PatchSoftware = mapPatchSoftware(policy, diags)
}

// stringSetToSlice converts a types.Set of strings to a []string and
// appends any element-conversion diagnostics.
//
// The Null vs Unknown distinction matters for the no-omitempty Update
// fields: an explicit empty array (`[]`) tells Fleet to clear the
// labels, while `null` is interpreted as "no change". A Null set means
// the user has removed the attribute from HCL → clear; an Unknown set
// means the value is still being computed and we should not touch
// what's already on the server.
func stringSetToSlice(ctx context.Context, set types.Set, diags *diag.Diagnostics) []string {
	if set.IsUnknown() {
		return nil
	}
	if set.IsNull() {
		return []string{}
	}
	out := make([]string, 0, len(set.Elements()))
	diags.Append(set.ElementsAs(ctx, &out, false)...)
	return out
}

// policyLabelsToSet flattens Fleet's per-label response objects (id+name)
// into a types.Set of label names — what the user-facing schema exposes.
// Sets are used (instead of Lists) because Fleet returns labels in
// nondeterministic order; a List would surface false drift on order
// differences. Returns SetNull on empty input.
func policyLabelsToSet(labels []fleetdm.PolicyLabel) types.Set {
	if len(labels) == 0 {
		return types.SetNull(types.StringType)
	}
	values := make([]attr.Value, 0, len(labels))
	for _, l := range labels {
		values = append(values, types.StringValue(l.Name))
	}
	return types.SetValueMust(types.StringType, values)
}

// isTeamPolicy returns true if the model's team_id is set to a positive value.
func isTeamPolicy(teamID types.Int64) bool {
	return !teamID.IsNull() && !teamID.IsUnknown() && teamID.ValueInt64() > 0
}

// policyNeedsAutomationFollowup is true when the planned model has any
// PATCH-only field set to a non-default value, requiring a follow-up Update
// after Create. Unknown values short-circuit to false — Optional+Computed
// defaults should resolve all of these to Known by the time Create runs,
// but if one is still Unknown we'd rather skip the follow-up and let the
// next apply converge than send `null` to Fleet and risk a misinterpretation.
func policyNeedsAutomationFollowup(data PolicyResourceModel) bool {
	if !data.CalendarEventsEnabled.IsNull() && !data.CalendarEventsEnabled.IsUnknown() && data.CalendarEventsEnabled.ValueBool() {
		return true
	}
	if !data.ConditionalAccessEnabled.IsNull() && !data.ConditionalAccessEnabled.IsUnknown() && data.ConditionalAccessEnabled.ValueBool() {
		return true
	}
	// The API default for bypass is true. Only follow up if user explicitly
	// set it to false.
	if !data.ConditionalAccessBypassEnabled.IsNull() && !data.ConditionalAccessBypassEnabled.IsUnknown() && !data.ConditionalAccessBypassEnabled.ValueBool() {
		return true
	}
	return false
}

// checkPatchOptionsAtApply repeats the ValidateConfig patch-option rules once
// values that were Unknown at plan have resolved. continuous_automations_enabled
// is left off the wire while false, and Fleet then forces it on rather than
// rejecting the request, which would surface as an inconsistent result.
func checkPatchOptionsAtApply(data PolicyResourceModel, diags *diag.Diagnostics) {
	for _, f := range []struct {
		attr string
		val  types.Bool
	}{
		{"patch_when_closed", data.PatchWhenClosed},
		{"notify_before_patching", data.NotifyBeforePatching},
		{"patch_deadline", data.PatchDeadline},
	} {
		if boolKnownTrue(f.val) && !boolKnownTrue(data.ContinuousAutomationsEnabled) {
			diags.AddAttributeError(
				path.Root("continuous_automations_enabled"),
				"Missing required value",
				"continuous_automations_enabled must be true when "+f.attr+" is true.",
			)
		}
	}
	checkPatchOptionsExclusive(data, diags)
}

// checkPatchOptionsExclusive reports more than one known-true patch option,
// which Fleet rejects with ErrPolicyPatchOptionsMutuallyExclusive.
func checkPatchOptionsExclusive(data PolicyResourceModel, diags *diag.Diagnostics) {
	var on []string
	for _, f := range []struct {
		attr string
		val  types.Bool
	}{
		{"patch_when_closed", data.PatchWhenClosed},
		{"notify_before_patching", data.NotifyBeforePatching},
		{"patch_deadline", data.PatchDeadline},
	} {
		if boolKnownTrue(f.val) {
			on = append(on, f.attr)
		}
	}
	if len(on) > 1 {
		diags.AddAttributeError(
			path.Root(on[len(on)-1]),
			"Conflicting patch options",
			"Only one of patch_when_closed, notify_before_patching or patch_deadline can be true (set to true: "+strings.Join(on, ", ")+").",
		)
	}
}

// policyQueryForRequest returns the query value to send in a Create or
// Update request — empty string for patch policies so the omitempty JSON
// tag drops the field entirely. Fleet rejects `query` together with
// `type = "patch"` and generates the query itself for patch policies.
func policyQueryForRequest(data PolicyResourceModel) string {
	if data.Type.ValueString() == "patch" {
		return ""
	}
	return data.Query.ValueString()
}

// policyPlatformForRequest returns the platform value to send in a Create or
// Update request — empty string for patch policies so the omitempty JSON tag
// drops the field entirely. Fleet (4.84+) rejects `platform` together with
// `type = "patch"` (status 400: "If the 'type' is 'patch', the 'platform'
// field is not supported"). Fleet derives the effective platform from the
// patch target, so dropping the field is safe.
func policyPlatformForRequest(ctx context.Context, data PolicyResourceModel) string {
	if data.Type.ValueString() == "patch" {
		return ""
	}
	return platformListToString(ctx, data.Platform)
}

// policyPriorAutomations carries the prior-state values of the fields that
// are only sent to set them or to clear a value they had: Fleet Free rejects
// Premium fields that are present at all. The zero value (all null) means
// "nothing to clear", as on create.
type policyPriorAutomations struct {
	SoftwarePackageID            types.Int64
	ProfileUUID                  types.String
	ContinuousAutomationsEnabled types.Bool
	PatchWhenClosed              types.Bool
	NotifyBeforePatching         types.Bool
	PatchDeadline                types.Bool
	Critical                     types.Bool
	Hidden                       types.Bool
	CalendarEventsEnabled        types.Bool
	ConditionalAccessEnabled     types.Bool
	SoftwareTitleID              types.Int64
	ScriptID                     types.Int64
	LabelsIncludeAny             types.Set
	LabelsExcludeAny             types.Set
	LabelsIncludeAll             types.Set
	LabelsExcludeAll             types.Set
}

// nullableIDForUpdate returns the ID to send: the planned one, null to clear
// one the prior state had, or nothing.
func nullableIDForUpdate(planned, prior types.Int64) fleetdm.Nullable[int64] {
	switch {
	case planned.IsUnknown():
		return fleetdm.Nullable[int64]{}
	case !planned.IsNull():
		return fleetdm.Value(planned.ValueInt64())
	case !prior.IsNull() && !prior.IsUnknown():
		return fleetdm.Null[int64]()
	}
	return fleetdm.Nullable[int64]{}
}

// labelsForUpdate returns the labels to send: the planned ones, [] to clear
// ones the prior state had, or nil, which is left out and changes nothing.
func labelsForUpdate(ctx context.Context, planned, prior types.Set, diags *diag.Diagnostics) []string {
	switch {
	case planned.IsUnknown():
		return nil
	case !planned.IsNull():
		return stringSetToSlice(ctx, planned, diags)
	case !prior.IsNull() && !prior.IsUnknown():
		return []string{}
	}
	return nil
}

// buildPolicyUpdateRequest builds an UpdatePolicyRequest from the planned
// model. Fields that the API treats as "send null to clear" use pointers
// without omitempty (see UpdatePolicyRequest doc comment). The omitempty
// Fleet 4.92 fields are sent while set, and as 0 / "" only when removed from
// a prior state that had them. Element conversion diagnostics from the label
// sets are appended to diags; callers must check diags.HasError() before
// using the result.
func buildPolicyUpdateRequest(ctx context.Context, data PolicyResourceModel, prior policyPriorAutomations, diags *diag.Diagnostics) fleetdm.UpdatePolicyRequest {
	var packageID *int64
	switch {
	case !data.SoftwarePackageID.IsNull() && !data.SoftwarePackageID.IsUnknown():
		packageID = data.SoftwarePackageID.ValueInt64Pointer()
	case data.SoftwarePackageID.IsNull() && !prior.SoftwarePackageID.IsNull() && !prior.SoftwarePackageID.IsUnknown():
		packageID = new(int64(0))
	}
	var profileUUID *string
	switch {
	case !data.ProfileUUID.IsNull() && !data.ProfileUUID.IsUnknown():
		profileUUID = data.ProfileUUID.ValueStringPointer()
	case data.ProfileUUID.IsNull() && !prior.ProfileUUID.IsNull() && !prior.ProfileUUID.IsUnknown():
		profileUUID = new("")
	}

	return fleetdm.UpdatePolicyRequest{
		Name:                           data.Name.ValueString(),
		Description:                    data.Description.ValueString(),
		Query:                          policyQueryForRequest(data),
		Critical:                       premiumFlagForUpdate(data.Critical, prior.Critical),
		Resolution:                     data.Resolution.ValueString(),
		Platform:                       policyPlatformForRequest(ctx, data),
		SoftwareTitleID:                nullableIDForUpdate(data.SoftwareTitleID, prior.SoftwareTitleID),
		SoftwarePackageID:              packageID,
		ScriptID:                       nullableIDForUpdate(data.ScriptID, prior.ScriptID),
		ProfileUUID:                    profileUUID,
		CalendarEventsEnabled:          premiumFlagForUpdate(data.CalendarEventsEnabled, prior.CalendarEventsEnabled),
		ConditionalAccessEnabled:       premiumFlagForUpdate(data.ConditionalAccessEnabled, prior.ConditionalAccessEnabled),
		ConditionalAccessBypassEnabled: optionalBoolPtr(data.ConditionalAccessBypassEnabled),
		ContinuousAutomationsEnabled:   premiumFlagForUpdate(data.ContinuousAutomationsEnabled, prior.ContinuousAutomationsEnabled),
		PatchWhenClosed:                premiumFlagForUpdate(data.PatchWhenClosed, prior.PatchWhenClosed),
		NotifyBeforePatching:           premiumFlagForUpdate(data.NotifyBeforePatching, prior.NotifyBeforePatching),
		PatchDeadline:                  premiumFlagForUpdate(data.PatchDeadline, prior.PatchDeadline),
		Hidden:                         premiumFlagForUpdate(data.Hidden, prior.Hidden),
		LabelsIncludeAny:               labelsForUpdate(ctx, data.LabelsIncludeAny, prior.LabelsIncludeAny, diags),
		LabelsExcludeAny:               labelsForUpdate(ctx, data.LabelsExcludeAny, prior.LabelsExcludeAny, diags),
		LabelsIncludeAll:               labelsForUpdate(ctx, data.LabelsIncludeAll, prior.LabelsIncludeAll, diags),
		LabelsExcludeAll:               labelsForUpdate(ctx, data.LabelsExcludeAll, prior.LabelsExcludeAll, diags),
	}
}

// mapInstallSoftware extracts the flat software_title_id from the nested
// install_software response and builds the matching computed object.
func mapInstallSoftware(s *fleetdm.PolicyAutomationSoftware, diags *diag.Diagnostics) (types.Int64, types.Object) {
	if s == nil {
		return types.Int64Null(), types.ObjectNull(policyInstallSoftwareAttrTypes)
	}
	obj, dd := types.ObjectValue(policyInstallSoftwareAttrTypes, map[string]attr.Value{
		"name":                types.StringValue(s.Name),
		"software_title_id":   types.Int64Value(int64(s.SoftwareTitleID)),
		"software_package_id": types.Int64PointerValue(s.SoftwarePackageID),
	})
	diags.Append(dd...)
	return types.Int64Value(int64(s.SoftwareTitleID)), obj
}

// mapSoftwarePackageID returns the echoed package for a policy that pins one.
// Fleet echoes the default package too, so an unpinned (null) value stays
// null rather than adopting it and drifting from the config.
func mapSoftwarePackageID(current types.Int64, s *fleetdm.PolicyAutomationSoftware) types.Int64 {
	if current.IsNull() {
		return current
	}
	if s == nil {
		return types.Int64Null()
	}
	return types.Int64PointerValue(s.SoftwarePackageID)
}

// checkPolicyAutomationsEchoed turns a silently ignored automation setting
// into a named error. A Fleet before 4.92 drops software_package_id and
// profile_uuid, one before 4.93 drops notify_before_patching, one before 4.95
// drops patch_deadline, and a VPP title has no package to pin. The state would
// otherwise disagree with the plan and Terraform would only report a generic
// inconsistent result.
func checkPolicyAutomationsEchoed(planned policyPriorAutomations, got PolicyResourceModel, diags *diag.Diagnostics) {
	if !planned.SoftwarePackageID.IsNull() && !planned.SoftwarePackageID.IsUnknown() && got.SoftwarePackageID.IsNull() {
		diags.AddAttributeError(path.Root("software_package_id"),
			"Software package pin was not applied",
			"Fleet accepted the policy but did not report a pinned package. This needs Fleet 4.92.0 or later and a software title backed by a package (App Store apps cannot be pinned). Remove software_package_id or upgrade Fleet.")
	}
	if !planned.ProfileUUID.IsNull() && !planned.ProfileUUID.IsUnknown() && got.ProfileUUID.IsNull() {
		diags.AddAttributeError(path.Root("profile_uuid"),
			"Configuration profile resend was not applied",
			"Fleet accepted the policy but did not report a profile to resend. This needs Fleet 4.92.0 or later. Remove profile_uuid or upgrade Fleet.")
	}
	if boolKnownTrue(planned.NotifyBeforePatching) && !boolKnownTrue(got.NotifyBeforePatching) {
		diags.AddAttributeError(path.Root("notify_before_patching"),
			"Notify before patching was not applied",
			"Fleet accepted the policy but did not report notify_before_patching as on. This needs Fleet 4.93.0 or later. Remove notify_before_patching or upgrade Fleet.")
	}
	if boolKnownTrue(planned.PatchDeadline) && !boolKnownTrue(got.PatchDeadline) {
		diags.AddAttributeError(path.Root("patch_deadline"),
			"Patch deadline was not applied",
			"Fleet accepted the policy but did not report patch_deadline as on. This needs Fleet 4.95.0 or later (Premium). Remove patch_deadline or upgrade Fleet.")
	}
	if boolKnownTrue(planned.Hidden) && !boolKnownTrue(got.Hidden) {
		diags.AddAttributeError(path.Root("hidden"),
			"Hidden was not applied",
			"Fleet accepted the policy but did not report it as hidden. This needs Fleet 4.94.0 or later (Premium). Remove hidden or upgrade Fleet.")
	}
}

// mapResendProfile extracts the flat profile_uuid from the nested
// resend_configuration_profile response and builds the matching computed
// object.
func mapResendProfile(p *fleetdm.PolicyAutomationProfile, diags *diag.Diagnostics) (types.String, types.Object) {
	if p == nil {
		return types.StringNull(), types.ObjectNull(policyResendProfileAttrTypes)
	}
	obj, dd := types.ObjectValue(policyResendProfileAttrTypes, map[string]attr.Value{
		"profile_uuid": types.StringValue(p.ProfileUUID),
		"name":         types.StringValue(p.Name),
	})
	diags.Append(dd...)
	return types.StringValue(p.ProfileUUID), obj
}

// policyPlatformsCanResendProfile mirrors Fleet's PolicyVerifyResendProfile:
// true when the list is empty (all platforms), names darwin or windows, or
// holds an unknown element that might.
func policyPlatformsCanResendProfile(platforms types.List) bool {
	if platforms.IsNull() || platforms.IsUnknown() || len(platforms.Elements()) == 0 {
		return true
	}
	for _, elem := range platforms.Elements() {
		str, ok := elem.(types.String)
		if !ok || str.IsUnknown() {
			return true
		}
		switch strings.TrimSpace(str.ValueString()) {
		case "darwin", "windows":
			return true
		}
	}
	return false
}

// mapRunScript extracts the flat script_id from the nested run_script
// response and builds the matching computed object.
func mapRunScript(s *fleetdm.PolicyAutomationScript, diags *diag.Diagnostics) (types.Int64, types.Object) {
	if s == nil {
		return types.Int64Null(), types.ObjectNull(policyRunScriptAttrTypes)
	}
	obj, dd := types.ObjectValue(policyRunScriptAttrTypes, map[string]attr.Value{
		"name": types.StringValue(s.Name),
		"id":   types.Int64Value(int64(s.ID)),
	})
	diags.Append(dd...)
	return types.Int64Value(int64(s.ID)), obj
}

// mapPatchSoftware extracts the flat patch_software_title_id from the nested
// patch_software response and builds the matching computed object.
//
// Fleet's policy GET endpoint does not always echo `patch_software` for
// `type = "patch"` policies even though the policy was created with a
// patch_software_title_id. It does always echo `install_software` — Fleet
// auto-creates an install-software automation pointing at the patch
// target, so the two software_title_ids are equal for patch policies. We
// fall back to that here so import (and any subsequent Read) doesn't end
// up with a null patch_software_title_id, which would otherwise force a
// destroy/recreate via the RequiresReplace plan modifier.
func mapPatchSoftware(policy *fleetdm.Policy, diags *diag.Diagnostics) (types.Int64, types.Object) {
	if s := policy.PatchSoftware; s != nil {
		obj, dd := types.ObjectValue(policyPatchSoftwareAttrTypes, map[string]attr.Value{
			"name":              types.StringValue(s.Name),
			"display_name":      types.StringValue(s.DisplayName),
			"software_title_id": types.Int64Value(int64(s.SoftwareTitleID)),
		})
		diags.Append(dd...)
		return types.Int64Value(int64(s.SoftwareTitleID)), obj
	}
	if policy.Type == "patch" && policy.InstallSoftware != nil {
		return types.Int64Value(int64(policy.InstallSoftware.SoftwareTitleID)), types.ObjectNull(policyPatchSoftwareAttrTypes)
	}
	return types.Int64Null(), types.ObjectNull(policyPatchSoftwareAttrTypes)
}
