package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/l-teles/terraform-provider-fleetdm/internal/fleetdm"
)

// installerPlanFields points at the plan attributes Fleet derives from the
// installer binary, plus the config and state values needed to plan them.
type installerPlanFields struct {
	SHA256, Name, Version, Platform, Filename *types.String

	ConfigSHA256, ConfigPlatform, ConfigFilename types.String
	StateSHA256                                  types.String
	HasState                                     bool
}

// planInstallerSource resolves package_sha256 at plan time and, when the
// binary will change (or its source is only known at apply), marks the
// attributes Fleet re-derives from it as unknown so apply matches the plan.
func planInstallerSource(ctx context.Context, model packageSource, f installerPlanFields) diag.Diagnostics {
	var diags diag.Diagnostics

	if f.ConfigFilename.IsNull() {
		planDerivedFilename(ctx, model, f.Filename)
	}

	sha, resolved, d := resolvePlanSHA(ctx, model)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	pinned := !f.ConfigSHA256.IsNull() && !f.ConfigSHA256.IsUnknown()
	if pinned && resolved && sha != f.ConfigSHA256.ValueString() {
		diags.AddAttributeError(path.Root("package_sha256"), "package_sha256 does not match the package source",
			fmt.Sprintf("The configured package_sha256 is %s but the package source hashes to %s. Update or remove package_sha256.",
				f.ConfigSHA256.ValueString(), sha))
		return diags
	}

	plannedSHA := f.ConfigSHA256
	switch {
	case pinned:
	case resolved:
		plannedSHA = types.StringValue(sha)
		*f.SHA256 = plannedSHA
	case f.HasState && sourceUnknown(ctx, model):
		// The source is only known at apply, so the binary may change.
		plannedSHA = types.StringUnknown()
		*f.SHA256 = plannedSHA
	default:
		// Nothing to compare (no source, missing local file, failed plan-time
		// download): keep state's values rather than plan a perpetual diff.
		return diags
	}

	if !f.HasState || plannedSHA.Equal(f.StateSHA256) {
		return diags
	}

	*f.Version = types.StringUnknown()
	*f.Name = types.StringUnknown()
	if f.ConfigPlatform.IsNull() {
		*f.Platform = types.StringUnknown()
	}
	return diags
}

// resolvePlanSHA returns the source's SHA256 and whether it could be resolved
// at plan time. A missing local file only warns: it may exist by apply time.
func resolvePlanSHA(ctx context.Context, model packageSource) (string, bool, diag.Diagnostics) {
	var diags diag.Diagnostics

	sha, _, requiresDownload, d := resolveRemoteSHA(ctx, model, true)
	pkgPath := model.PackagePathField()
	hasLocalPath := !pkgPath.IsNull() && !pkgPath.IsUnknown() && pkgPath.ValueString() != ""
	if d.HasError() && hasLocalPath {
		for _, e := range d.Errors() {
			diags.AddWarning(e.Summary(), e.Detail())
		}
		return "", false, diags
	}
	diags.Append(d...)
	if diags.HasError() {
		return "", false, diags
	}

	if requiresDownload {
		// Plan-time S3 errors can be transient; apply surfaces real ones.
		_, downloaded, err := readPackageContentForUpload(ctx, model)
		if err != nil {
			return "", false, diags
		}
		sha = downloaded
	}
	return sha, sha != "", diags
}

// planDerivedFilename sets an unconfigured filename from the current source,
// so a changed path or S3 key doesn't keep the old name from state.
func planDerivedFilename(ctx context.Context, model packageSource, filename *types.String) {
	prior := *filename
	*filename = types.StringNull()
	if name := deriveFilename(ctx, model); name != "" {
		*filename = types.StringValue(name)
		return
	}
	if sourceUnknown(ctx, model) {
		*filename = types.StringUnknown()
		return
	}
	*filename = prior
}

// sourceUnknown reports whether the package path or S3 key is set but not yet
// known at plan time.
func sourceUnknown(ctx context.Context, model packageSource) bool {
	if model.PackagePathField().IsUnknown() {
		return true
	}
	pkgS3 := model.PackageS3Field()
	if pkgS3.IsUnknown() {
		return true
	}
	if pkgS3.IsNull() {
		return false
	}
	var s3Cfg packageS3Model
	if d := pkgS3.As(ctx, &s3Cfg, basetypes.ObjectAsOptions{}); d.HasError() {
		return false
	}
	return s3Cfg.Key.IsUnknown()
}

// applyReplacedTitle sets the attributes Fleet derives from a freshly
// replaced binary. Values the plan left unknown are always resolved.
func applyReplacedTitle(name, version, platform *types.String, title *fleetdm.SoftwareTitle) {
	*name = types.StringValue(title.Name)
	if v := installerVersion(title); v != "" || version.IsUnknown() {
		*version = types.StringValue(v)
	}
	p := ""
	if title.SoftwarePackage != nil {
		p = title.SoftwarePackage.Platform
	}
	if p != "" || platform.IsUnknown() {
		*platform = types.StringValue(p)
	}
}

// carryInstallerFieldsFromState fills attributes the plan left unknown when
// apply didn't replace the binary after all (e.g. the SHA matched).
func carryInstallerFieldsFromState(ctx context.Context, model packageSource, sha, name, version, platform, filename *types.String,
	stateSHA, stateName, stateVersion, statePlatform, stateFilename types.String) {
	for _, c := range []struct {
		plan  *types.String
		state types.String
	}{{sha, stateSHA}, {name, stateName}, {version, stateVersion}, {platform, statePlatform}} {
		if c.plan.IsUnknown() {
			*c.plan = c.state
		}
	}
	if filename.IsUnknown() {
		if derived := deriveFilename(ctx, model); derived != "" {
			*filename = types.StringValue(derived)
		} else {
			*filename = stateFilename
		}
	}
}
