package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestPlanInstallerSource_unknownS3BucketDefersDerivedFields covers an S3
// source whose bucket is only known at apply: the binary may change, so the
// values Fleet derives from it must not keep state's known values.
func TestPlanInstallerSource_unknownS3BucketDefersDerivedFields(t *testing.T) {
	ctx := context.Background()
	s3Obj, d := types.ObjectValue(packageS3AttrTypes, map[string]attr.Value{
		"bucket":          types.StringUnknown(),
		"key":             types.StringValue("app-2.0.0.pkg"),
		"region":          types.StringNull(),
		"endpoint_url":    types.StringNull(),
		"expected_sha256": types.StringNull(),
	})
	if d.HasError() {
		t.Fatal(d)
	}

	plan := softwareCustomPackageResourceModel{
		PackagePath:   types.StringNull(),
		PackageS3:     s3Obj,
		PackageSHA256: types.StringValue("old-sha"),
		Name:          types.StringValue("App"),
		Version:       types.StringValue("1.0.0"),
		Platform:      types.StringValue("darwin"),
		Filename:      types.StringValue("app-1.0.0.pkg"),
	}
	diags := planInstallerSource(ctx, &plan, installerPlanFields{
		SHA256: &plan.PackageSHA256, Name: &plan.Name, Version: &plan.Version,
		Platform: &plan.Platform, Filename: &plan.Filename,
		ConfigSHA256: types.StringNull(), ConfigPlatform: types.StringNull(), ConfigFilename: types.StringNull(),
		StateSHA256: types.StringValue("old-sha"), HasState: true,
	})
	if diags.HasError() {
		t.Fatal(diags)
	}

	for name, v := range map[string]types.String{
		"package_sha256": plan.PackageSHA256, "version": plan.Version, "name": plan.Name, "platform": plan.Platform,
	} {
		if !v.IsUnknown() {
			t.Errorf("%s: want unknown, got %s", name, v)
		}
	}
	if plan.Filename.ValueString() != "app-2.0.0.pkg" {
		t.Errorf("filename: want app-2.0.0.pkg, got %s", plan.Filename)
	}
}
