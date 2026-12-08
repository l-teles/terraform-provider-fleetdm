package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/l-teles/terraform-provider-fleetdm/internal/fleetdm"
)

func TestAccPolicyResource_basic(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read
			{
				Config: testAccPolicyResourceConfig(policyName, "Initial description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "name", policyName),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "description", "Initial description"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "query", "SELECT 1 WHERE 1=1;"),
					resource.TestCheckResourceAttrSet("fleetdm_policy.test", "id"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "critical", "false"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "passing_host_count", "0"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "failing_host_count", "0"),
				),
			},
			// ImportState
			{
				ResourceName:      "fleetdm_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update description only
			{
				Config: testAccPolicyResourceConfig(policyName, "Updated description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "description", "Updated description"),
				),
			},
			// Update with critical, platform, and resolution
			{
				Config: testAccPolicyResourceConfigFull(policyName, "Updated description", true, "darwin", "Restart the service."),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "critical", "true"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "platform.#", "1"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "platform.0", "darwin"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "resolution", "Restart the service."),
				),
			},
			// Update platform and resolution to different values
			{
				Config: testAccPolicyResourceConfigFull(policyName, "Final description", false, "linux", "Check system logs."),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "description", "Final description"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "critical", "false"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "platform.#", "1"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "platform.0", "linux"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "resolution", "Check system logs."),
				),
			},
		},
	})
}

// TestAccPolicyResource_outOfBandDeletion verifies the provider handles
// out-of-band deletion by recreating the resource on the next apply, rather
// than failing with a 404 during Read. Exercises the isNotFound path in
// resource_helpers.go end-to-end against a real Fleet instance.
func TestAccPolicyResource_outOfBandDeletion(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccPolicyResourceConfig(policyName, "Initial description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "name", policyName),
					resource.TestCheckResourceAttrSet("fleetdm_policy.test", "id"),
				),
			},
			{
				// Delete the policy directly via the Fleet API, then re-apply
				// the same config. Terraform should notice the 404 in Read,
				// drop the resource from state, and recreate it.
				PreConfig: func() { deletePolicyOutOfBand(t, policyName) },
				Config:    testAccPolicyResourceConfig(policyName, "Initial description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "name", policyName),
					resource.TestCheckResourceAttrSet("fleetdm_policy.test", "id"),
				),
			},
		},
	})
}

// deletePolicyOutOfBand simulates an external deletion by looking up the
// policy by name and calling DeletePolicy directly. Fails the test if the
// policy can't be found — that would mean the previous step didn't actually
// create it, which invalidates the test.
func deletePolicyOutOfBand(t *testing.T, name string) {
	t.Helper()
	// Match provider.go's parsing: both "false" and "0" disable verification.
	verifyTLS := true
	if v := os.Getenv("FLEETDM_VERIFY_TLS"); v == "false" || v == "0" {
		verifyTLS = false
	}
	client, err := fleetdm.NewClient(fleetdm.ClientConfig{
		ServerAddress: os.Getenv("FLEETDM_URL"),
		APIKey:        os.Getenv("FLEETDM_API_TOKEN"),
		VerifyTLS:     verifyTLS,
	})
	if err != nil {
		t.Fatalf("failed to build fleet client: %v", err)
	}
	policies, err := client.ListGlobalPolicies(context.Background())
	if err != nil {
		t.Fatalf("failed to list policies: %v", err)
	}
	for _, p := range policies {
		if p.Name == name {
			if err := client.DeletePolicy(context.Background(), p.ID, nil); err != nil {
				t.Fatalf("failed to delete policy %d out-of-band: %v", p.ID, err)
			}
			return
		}
	}
	t.Fatalf("policy %q not found — cannot simulate out-of-band deletion", name)
}

func TestAccPolicyResource_critical(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccPolicyResourceConfigCritical(policyName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "name", policyName),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "critical", "true"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "platform.#", "1"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "platform.0", "darwin"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "resolution", "Check disk encryption settings."),
				),
			},
		},
	})
}

func testAccPolicyResourceConfig(name, description string) string {
	return providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name        = %[1]q
  description = %[2]q
  query       = "SELECT 1 WHERE 1=1;"
}
`, name, description)
}

func testAccPolicyResourceConfigFull(name, description string, critical bool, platform, resolution string) string {
	return providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name        = %[1]q
  description = %[2]q
  query       = "SELECT 1 WHERE 1=1;"
  critical    = %[3]t
  platform    = [%[4]q]
  resolution  = %[5]q
}
`, name, description, critical, platform, resolution)
}

func testAccPolicyResourceConfigCritical(name string) string {
	return providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name        = %[1]q
  description = "Critical policy"
  query       = "SELECT 1 FROM disk_encryption WHERE encrypted = 1;"
  critical    = true
  platform    = ["darwin"]
  resolution  = "Check disk encryption settings."
}
`, name)
}

// TestAccPolicyResource_patchRejectsConfiguredQuery verifies that
// ValidateConfig rejects any user-configured query (including the empty
// string) when type = "patch". An empty-string query would otherwise pass
// validation but cause perpetual drift because Fleet returns its
// auto-generated query in the response.
func TestAccPolicyResource_patchRejectsConfiguredQuery(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                    = %[1]q
  team_id                 = 1
  type                    = "patch"
  patch_software_title_id = 999
  query                   = ""
}
`, policyName),
				ExpectError: regexp.MustCompile("query is not supported when type"),
			},
		},
	})
}

// TestAccPolicyResource_patchRejectsConfiguredPlatform verifies that
// ValidateConfig rejects any user-configured platform when type = "patch" —
// both a non-empty list and an explicit empty list. Fleet (4.84+) returns
// 400 "If the 'type' is 'patch', the 'platform' field is not supported" if
// the request sends platform; an explicit empty list would also cause
// perpetual drift because Fleet returns its derived platform in the
// response. We catch both at plan time instead so users don't burn a
// failed apply or chase a non-converging diff.
func TestAccPolicyResource_patchRejectsConfiguredPlatform(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                    = %[1]q
  team_id                 = 1
  type                    = "patch"
  patch_software_title_id = 999
  platform                = ["darwin"]
}
`, policyName),
				ExpectError: regexp.MustCompile("platform is not supported when type"),
			},
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                    = %[1]q
  team_id                 = 1
  type                    = "patch"
  patch_software_title_id = 999
  platform                = []
}
`, policyName),
				ExpectError: regexp.MustCompile("platform is not supported when type"),
			},
		},
	})
}

// TestAccPolicyResource_patchAllowsUnknownTitleID asserts that ValidateConfig
// defers the "patch_software_title_id is required" check when the value is
// Unknown at plan time. Without this deferral, cross-resource references
// like `values(fleetdm_software_fleet_maintained_app.X)[0].id` can't plan
// because ValidateConfig runs before references resolve.
//
// We use `terraform_data` to produce a value that's Unknown at plan-validate
// time (its `.output` is Computed) without needing a separate provider.
// `PlanOnly: true` runs the plan but skips apply — if ValidateConfig
// erroneously rejects the Unknown value, the plan step fails.
func TestAccPolicyResource_patchAllowsUnknownTitleID(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "terraform_data" "unknown_title" {
  input = 999
}

resource "fleetdm_policy" "test" {
  name                    = %[1]q
  team_id                 = 1
  type                    = "patch"
  patch_software_title_id = terraform_data.unknown_title.output
}
`, policyName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccPolicyResource_labelsMutualExclusion verifies the ValidateConfig
// guard that rejects two label selectors of the same direction. Fleet 4.90
// allows an include selector alongside an exclude selector, so only the
// any-vs-all pairs conflict.
func TestAccPolicyResource_labelsMutualExclusion(t *testing.T) {
	for _, tc := range []struct {
		name      string
		selectors string
	}{
		{"include_any_and_include_all", `  labels_include_any = ["a"]
  labels_include_all = ["b"]`},
		{"exclude_any_and_exclude_all", `  labels_exclude_any = ["a"]
  labels_exclude_all = ["b"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name  = %[1]q
  query = "SELECT 1;"
%[2]s
}
`, policyName, tc.selectors),
						ExpectError: regexp.MustCompile("Conflicting label selectors"),
					},
				},
			})
		})
	}
}

// TestAccPolicyResource_labelsIncludeExcludeCombination is the counterpart:
// one include selector plus one exclude selector must survive plan and apply.
// This is the Fleet 4.90 relaxation — the pre-4.90 provider rejected any
// include/exclude combination outright.
func TestAccPolicyResource_labelsIncludeExcludeCombination(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	labelA := "tf-acc-label-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	labelB := "tf-acc-label-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create with labels_include_all + labels_exclude_any.
			{
				Config: testAccPolicyResourceConfigLabelSelectors(policyName, labelA, labelB, []policyLabelSelector{
					{"labels_include_all", []string{labelA}},
					{"labels_exclude_any", []string{labelB}},
				}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_include_all.#", "1"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_include_all.0", labelA),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_exclude_any.#", "1"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_exclude_any.0", labelB),
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "labels_include_any.#"),
				),
			},
			// ImportState — the new selectors must round-trip.
			{
				ResourceName:      "fleetdm_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Swap both selectors to the other variant. The two labels stay
			// on opposite sides — Fleet rejects a label named by an include
			// and an exclude selector at once.
			{
				Config: testAccPolicyResourceConfigLabelSelectors(policyName, labelA, labelB, []policyLabelSelector{
					{"labels_include_any", []string{labelB}},
					{"labels_exclude_all", []string{labelA}},
				}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_include_any.#", "1"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_include_any.0", labelB),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_exclude_all.#", "1"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_exclude_all.0", labelA),
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "labels_include_all.#"),
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "labels_exclude_any.#"),
				),
			},
			// Clear everything by omitting all four attributes.
			{
				Config: testAccPolicyResourceConfigLabelSelectors(policyName, labelA, labelB, nil),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "labels_include_any.#"),
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "labels_include_all.#"),
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "labels_exclude_any.#"),
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "labels_exclude_all.#"),
				),
			},
		},
	})
}

// TestAccPolicyResource_labelsIncludeExcludeOverlap covers the ValidateConfig
// guard for Fleet's disjointness rule. Applying this config would otherwise
// fail at the API with `label %q cannot appear in both an include and an
// exclude list`.
func TestAccPolicyResource_labelsIncludeExcludeOverlap(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name               = %[1]q
  query              = "SELECT 1;"
  labels_include_all = ["shared-label", "other"]
  labels_exclude_any = ["shared-label"]
}
`, policyName),
				ExpectError: regexp.MustCompile(`Label "shared-label" is named by an include selector`),
			},
		},
	})
}

// TestAccPolicyResource_labelsEmptySetRejected covers the empty-set guard for
// the two new selectors — Fleet reports "no labels" as null, so an explicit
// empty set in HCL would never converge.
func TestAccPolicyResource_labelsEmptySetRejected(t *testing.T) {
	for _, attrName := range []string{"labels_include_all", "labels_exclude_all"} {
		t.Run(attrName, func(t *testing.T) {
			policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name  = %[1]q
  query = "SELECT 1;"
  %[2]s = []
}
`, policyName, attrName),
						ExpectError: regexp.MustCompile("Empty set not allowed"),
					},
				},
			})
		})
	}
}

// TestAccPolicyResource_continuousAutomations verifies the Fleet 4.90
// continuous_automations_enabled flag on a team policy. Fleet honours it on
// the create endpoint (unlike calendar_events_enabled), so no follow-up PATCH
// is expected, and both toggle directions must stick.
//
// The false -> true step is the one that would surface an "inconsistent result
// after apply" error if Fleet's PATCH response stopped echoing the new value:
// the planned true would not match the refreshed state.
func TestAccPolicyResource_continuousAutomations(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	teamName := "tf-acc-team-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccPolicyResourceConfigContinuousAutomations(policyName, teamName, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "continuous_automations_enabled", "true"),
				),
			},
			{
				Config:   testAccPolicyResourceConfigContinuousAutomations(policyName, teamName, true),
				PlanOnly: true,
			},
			{
				Config: testAccPolicyResourceConfigContinuousAutomations(policyName, teamName, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "continuous_automations_enabled", "false"),
				),
			},
			// Flip back on via PATCH, then confirm the value is stable.
			{
				Config: testAccPolicyResourceConfigContinuousAutomations(policyName, teamName, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "continuous_automations_enabled", "true"),
				),
			},
			{
				Config:   testAccPolicyResourceConfigContinuousAutomations(policyName, teamName, true),
				PlanOnly: true,
			},
		},
	})
}

// TestAccPolicyResource_continuousAutomationsGlobalRejected verifies the
// team-only guard. Fleet answers a global policy carrying the flag with
// `"All fleets" policy cannot have continuous_automations_enabled set`; the
// provider surfaces that at plan time instead.
func TestAccPolicyResource_continuousAutomationsGlobalRejected(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                           = %[1]q
  query                          = "SELECT 1;"
  continuous_automations_enabled = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`team_id\s+required`),
			},
		},
	})
}

// TestAccPolicyResource_labels verifies labels_include_any can be set on
// create, mutated on update, and cleared by setting to null.
func TestAccPolicyResource_labels(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	labelA := "tf-acc-label-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	labelB := "tf-acc-label-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccPolicyResourceConfigLabels(policyName, labelA, labelB, []string{labelA}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_include_any.#", "1"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_include_any.0", labelA),
				),
			},
			{
				Config: testAccPolicyResourceConfigLabels(policyName, labelA, labelB, []string{labelA, labelB}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "labels_include_any.#", "2"),
				),
			},
			{
				Config: testAccPolicyResourceConfigLabels(policyName, labelA, labelB, nil),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "labels_include_any.#"),
				),
			},
		},
	})
}

// TestAccPolicyResource_teamAutomationScriptID verifies that script_id can
// be attached to a team policy and cleared by setting it to null in HCL.
// This exercises the no-omitempty serialization on UpdatePolicyRequest —
// without it, "set then null" would silently leave the script attached.
func TestAccPolicyResource_teamAutomationScriptID(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	teamName := "tf-acc-team-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	scriptName := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum) + ".sh"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccPolicyResourceConfigTeamScript(policyName, teamName, scriptName, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("fleetdm_policy.test", "script_id"),
					resource.TestCheckResourceAttrSet("fleetdm_policy.test", "run_script.id"),
					resource.TestCheckResourceAttrPair("fleetdm_policy.test", "script_id", "fleetdm_script.test", "id"),
				),
			},
			{
				Config: testAccPolicyResourceConfigTeamScript(policyName, teamName, scriptName, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "script_id"),
				),
			},
		},
	})
}

// TestAccPolicyResource_calendarAndCA verifies the post-create follow-up
// PATCH path for calendar_events_enabled / conditional_access_enabled.
// These fields are not accepted by Fleet's Create endpoint, so the
// resource's Create method does Create-then-Update on team policies when
// they're set in the plan.
func TestAccPolicyResource_calendarAndCA(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	teamName := "tf-acc-team-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccPolicyResourceConfigCalendarCA(policyName, teamName, true, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "calendar_events_enabled", "true"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "conditional_access_enabled", "false"),
				),
			},
			{
				Config: testAccPolicyResourceConfigCalendarCA(policyName, teamName, false, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "calendar_events_enabled", "false"),
				),
			},
		},
	})
}

// TestAccPolicyResource_typePatch verifies the patch-policy path:
// type = "patch" plus patch_software_title_id, with Fleet generating
// the query server-side. Skipped when no Fleet-maintained software
// title is available — Fleet's --dev mode in CI doesn't seed any.
//
// To run locally against a Fleet instance with a Fleet-maintained app:
//
//	FLEETDM_TEST_PATCH_SOFTWARE_TITLE_ID=<id> TF_ACC=1 \
//	  go test -run TestAccPolicyResource_typePatch ./internal/provider/...
func TestAccPolicyResource_typePatch(t *testing.T) {
	patchSoftwareTitleID := os.Getenv("FLEETDM_TEST_PATCH_SOFTWARE_TITLE_ID")
	if patchSoftwareTitleID == "" {
		t.Skip("skipping patch policy acceptance test; FLEETDM_TEST_PATCH_SOFTWARE_TITLE_ID is not set")
	}

	policyName := "tf-acc-test-patch-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	teamName := "tf-acc-team-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccPolicyResourceConfigPatch(policyName, teamName, patchSoftwareTitleID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "type", "patch"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "patch_software_title_id", patchSoftwareTitleID),
					resource.TestCheckResourceAttrSet("fleetdm_policy.test", "query"),
				),
			},
			{
				Config:   testAccPolicyResourceConfigPatch(policyName, teamName, patchSoftwareTitleID),
				PlanOnly: true,
			},
		},
	})
}

// TestAccPolicyResource_outOfBandAutomationDrift is the upgrade-behavior
// guard. It mirrors the existing _outOfBandDeletion pattern: applies a
// minimal config, then mutates state via a direct API call (simulating a
// Fleet UI change), and verifies that the next plan correctly surfaces the
// drift rather than silently inheriting it. Re-applying the original config
// should restore Terraform's view.
func TestAccPolicyResource_outOfBandAutomationDrift(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	teamName := "tf-acc-team-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	scriptName := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum) + ".sh"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccPolicyResourceConfigTeamNoAutomation(policyName, teamName, scriptName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "script_id"),
				),
			},
			{
				PreConfig:          func() { setPolicyScriptIDOutOfBand(t, policyName, scriptName) },
				Config:             testAccPolicyResourceConfigTeamNoAutomation(policyName, teamName, scriptName),
				ExpectNonEmptyPlan: true,
				PlanOnly:           true,
			},
			{
				Config: testAccPolicyResourceConfigTeamNoAutomation(policyName, teamName, scriptName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "script_id"),
				),
			},
		},
	})
}

func testAccPolicyResourceConfigLabels(policyName, labelA, labelB string, includes []string) string {
	includeBlock := ""
	if includes != nil {
		quoted := make([]string, 0, len(includes))
		for _, l := range includes {
			quoted = append(quoted, fmt.Sprintf("%q", l))
		}
		includeBlock = "  labels_include_any = [" + strings.Join(quoted, ", ") + "]\n"
	}

	return providerConfig() + fmt.Sprintf(`
resource "fleetdm_label" "a" {
  name  = %[2]q
  query = "SELECT 1 FROM os_version WHERE platform = 'darwin';"
}

resource "fleetdm_label" "b" {
  name  = %[3]q
  query = "SELECT 1 FROM os_version WHERE platform = 'linux';"
}

resource "fleetdm_policy" "test" {
  name  = %[1]q
  query = "SELECT 1;"
%[4]s
  depends_on = [fleetdm_label.a, fleetdm_label.b]
}
`, policyName, labelA, labelB, includeBlock)
}

// policyLabelSelector names one of the four label-scoping attributes together
// with the label names to write into it.
type policyLabelSelector struct {
	attrName string
	labels   []string
}

// testAccPolicyResourceConfigLabelSelectors renders a global policy plus the
// two labels it can reference, with the given selectors written in the given
// order. Passing no selectors omits all four attributes, which is how a user
// clears label scoping.
func testAccPolicyResourceConfigLabelSelectors(policyName, labelA, labelB string, selectors []policyLabelSelector) string {
	var selectorBlock strings.Builder
	for _, s := range selectors {
		quoted := make([]string, 0, len(s.labels))
		for _, l := range s.labels {
			quoted = append(quoted, fmt.Sprintf("%q", l))
		}
		fmt.Fprintf(&selectorBlock, "  %s = [%s]\n", s.attrName, strings.Join(quoted, ", "))
	}

	return providerConfig() + fmt.Sprintf(`
resource "fleetdm_label" "a" {
  name  = %[2]q
  query = "SELECT 1 FROM os_version WHERE platform = 'darwin';"
}

resource "fleetdm_label" "b" {
  name  = %[3]q
  query = "SELECT 1 FROM os_version WHERE platform = 'linux';"
}

resource "fleetdm_policy" "test" {
  name  = %[1]q
  query = "SELECT 1;"
%[4]s
  depends_on = [fleetdm_label.a, fleetdm_label.b]
}
`, policyName, labelA, labelB, selectorBlock.String())
}

func testAccPolicyResourceConfigContinuousAutomations(policyName, teamName string, enabled bool) string {
	return providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name        = %[2]q
  description = "team for continuous automations test"
}

resource "fleetdm_policy" "test" {
  name                           = %[1]q
  query                          = "SELECT 1;"
  team_id                        = fleetdm_fleet.test.id
  continuous_automations_enabled = %[3]t
}
`, policyName, teamName, enabled)
}

func testAccPolicyResourceConfigTeamScript(policyName, teamName, scriptName string, withScript bool) string {
	scriptLine := ""
	if withScript {
		scriptLine = "  script_id = fleetdm_script.test.id\n"
	}
	return providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name        = %[2]q
  description = "team for policy automation test"
}

resource "fleetdm_script" "test" {
  name    = %[3]q
  team_id = fleetdm_fleet.test.id
  content = "#!/bin/bash\necho hello"
}

resource "fleetdm_policy" "test" {
  name    = %[1]q
  query   = "SELECT 1;"
  team_id = fleetdm_fleet.test.id
%[4]s}
`, policyName, teamName, scriptName, scriptLine)
}

func testAccPolicyResourceConfigCalendarCA(policyName, teamName string, calendar, ca bool) string {
	return providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name        = %[2]q
  description = "team for calendar/ca test"
}

resource "fleetdm_policy" "test" {
  name                       = %[1]q
  query                      = "SELECT 1;"
  team_id                    = fleetdm_fleet.test.id
  calendar_events_enabled    = %[3]t
  conditional_access_enabled = %[4]t
}
`, policyName, teamName, calendar, ca)
}

func testAccPolicyResourceConfigPatch(policyName, teamName, patchSoftwareTitleID string) string {
	return providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name        = %[2]q
  description = "team for patch policy test"
}

resource "fleetdm_policy" "test" {
  name                    = %[1]q
  team_id                 = fleetdm_fleet.test.id
  type                    = "patch"
  patch_software_title_id = %[3]s
}
`, policyName, teamName, patchSoftwareTitleID)
}

func testAccPolicyResourceConfigTeamNoAutomation(policyName, teamName, scriptName string) string {
	return providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name        = %[2]q
  description = "team for drift test"
}

resource "fleetdm_script" "test" {
  name    = %[3]q
  team_id = fleetdm_fleet.test.id
  content = "#!/bin/bash\necho hello"
}

resource "fleetdm_policy" "test" {
  name    = %[1]q
  query   = "SELECT 1;"
  team_id = fleetdm_fleet.test.id
}
`, policyName, teamName, scriptName)
}

// setPolicyScriptIDOutOfBand simulates a Fleet UI configuration: it looks
// up the team, the policy, and the script by name, then PATCHes the policy
// to attach the script — bypassing Terraform entirely. Used by
// TestAccPolicyResource_outOfBandAutomationDrift.
func setPolicyScriptIDOutOfBand(t *testing.T, policyName, scriptName string) {
	t.Helper()
	verifyTLS := true
	if v := os.Getenv("FLEETDM_VERIFY_TLS"); v == "false" || v == "0" {
		verifyTLS = false
	}
	client, err := fleetdm.NewClient(fleetdm.ClientConfig{
		ServerAddress: os.Getenv("FLEETDM_URL"),
		APIKey:        os.Getenv("FLEETDM_API_TOKEN"),
		VerifyTLS:     verifyTLS,
	})
	if err != nil {
		t.Fatalf("failed to build fleet client: %v", err)
	}

	teams, err := client.ListTeams(context.Background(), 0, 0)
	if err != nil {
		t.Fatalf("failed to list teams: %v", err)
	}
	var teamID int
	for _, team := range teams {
		tID := int(team.ID)
		policies, err := client.ListTeamPolicies(context.Background(), tID)
		if err != nil {
			continue
		}
		for _, p := range policies {
			if p.Name == policyName {
				teamID = tID
				break
			}
		}
		if teamID != 0 {
			break
		}
	}
	if teamID == 0 {
		t.Fatalf("policy %q not found on any team", policyName)
	}

	scripts, err := client.ListScripts(context.Background(), &teamID)
	if err != nil {
		t.Fatalf("failed to list scripts for team %d: %v", teamID, err)
	}
	var scriptID int
	for _, s := range scripts {
		if s.Name == scriptName {
			scriptID = int(s.ID)
			break
		}
	}
	if scriptID == 0 {
		t.Fatalf("script %q not found on team %d", scriptName, teamID)
	}

	policies, err := client.ListTeamPolicies(context.Background(), teamID)
	if err != nil {
		t.Fatalf("failed to list policies for team %d: %v", teamID, err)
	}
	var policyID int
	for _, p := range policies {
		if p.Name == policyName {
			policyID = p.ID
			break
		}
	}
	if policyID == 0 {
		t.Fatalf("policy %q not found on team %d after second lookup", policyName, teamID)
	}

	if _, err := client.UpdatePolicy(context.Background(), policyID, &teamID, fleetdm.UpdatePolicyRequest{
		ScriptID: fleetdm.Value(int64(scriptID)),
	}); err != nil {
		t.Fatalf("failed to attach script %d to policy %d out-of-band: %v", scriptID, policyID, err)
	}
}

// TestMapPatchSoftware_fallsBackToInstallSoftware guards against the import
// regression where a `type = "patch"` policy whose Fleet response omits
// patch_software (but echoes install_software) ended up with a null
// patch_software_title_id in state, triggering a destroy/recreate on the
// next plan because of the RequiresReplace plan modifier.
func TestMapPatchSoftware_fallsBackToInstallSoftware(t *testing.T) {
	tests := []struct {
		name             string
		policy           *fleetdm.Policy
		wantTitleID      int64
		wantTitleIDIsSet bool
		wantObjectIsNull bool
	}{
		{
			name: "patch_software echoed — use it directly",
			policy: &fleetdm.Policy{
				Type: "patch",
				PatchSoftware: &fleetdm.PolicyAutomationPatchSoftware{
					Name:            "Notepad++",
					DisplayName:     "Notepad++",
					SoftwareTitleID: 9694,
				},
				InstallSoftware: &fleetdm.PolicyAutomationSoftware{
					Name:            "Notepad++",
					SoftwareTitleID: 9694,
				},
			},
			wantTitleID:      9694,
			wantTitleIDIsSet: true,
			wantObjectIsNull: false,
		},
		{
			name: "patch_software missing but install_software present — fall back",
			policy: &fleetdm.Policy{
				Type:          "patch",
				PatchSoftware: nil,
				InstallSoftware: &fleetdm.PolicyAutomationSoftware{
					Name:            "Notepad++",
					SoftwareTitleID: 9694,
				},
			},
			wantTitleID:      9694,
			wantTitleIDIsSet: true,
			wantObjectIsNull: true,
		},
		{
			name: "dynamic policy with install_software — no fallback",
			policy: &fleetdm.Policy{
				Type:          "dynamic",
				PatchSoftware: nil,
				InstallSoftware: &fleetdm.PolicyAutomationSoftware{
					Name:            "Notepad++",
					SoftwareTitleID: 9694,
				},
			},
			wantTitleIDIsSet: false,
			wantObjectIsNull: true,
		},
		{
			name: "patch policy with neither — null/null",
			policy: &fleetdm.Policy{
				Type: "patch",
			},
			wantTitleIDIsSet: false,
			wantObjectIsNull: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var diags diag.Diagnostics
			titleID, obj := mapPatchSoftware(tc.policy, &diags)
			if diags.HasError() {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
			if tc.wantTitleIDIsSet {
				if titleID.IsNull() || titleID.IsUnknown() {
					t.Fatalf("expected patch_software_title_id %d, got null/unknown", tc.wantTitleID)
				}
				if got := titleID.ValueInt64(); got != tc.wantTitleID {
					t.Fatalf("expected patch_software_title_id %d, got %d", tc.wantTitleID, got)
				}
			} else if !titleID.IsNull() {
				t.Fatalf("expected patch_software_title_id null, got %v", titleID)
			}
			if tc.wantObjectIsNull && !obj.IsNull() {
				t.Fatalf("expected patch_software object null, got %v", obj)
			}
			if !tc.wantObjectIsNull && obj.IsNull() {
				t.Fatal("expected patch_software object populated, got null")
			}
		})
	}
}

// TestPolicyPlatformForRequest guards the wire-level strip of `platform` for
// type = "patch" policies. Fleet 4.84+ rejects platform on patch policies;
// ValidateConfig catches user-configured platform up front, but this helper
// is the last line of defense so a state-derived value (e.g. from a stale
// computed read) can never leak into the request body.
func TestPolicyPlatformForRequest(t *testing.T) {
	platformList := func(values ...string) types.List {
		elems := make([]attr.Value, 0, len(values))
		for _, v := range values {
			elems = append(elems, types.StringValue(v))
		}
		return types.ListValueMust(types.StringType, elems)
	}

	tests := []struct {
		name     string
		policy   PolicyResourceModel
		expected string
	}{
		{
			name: "dynamic policy with platforms — joined",
			policy: PolicyResourceModel{
				Type:     types.StringValue("dynamic"),
				Platform: platformList("darwin", "linux"),
			},
			expected: "darwin,linux",
		},
		{
			name: "dynamic policy with empty platform list — empty string",
			policy: PolicyResourceModel{
				Type:     types.StringValue("dynamic"),
				Platform: platformList(),
			},
			expected: "",
		},
		{
			name: "dynamic policy with null platform — empty string",
			policy: PolicyResourceModel{
				Type:     types.StringValue("dynamic"),
				Platform: types.ListNull(types.StringType),
			},
			expected: "",
		},
		{
			name: "patch policy with platforms — stripped to empty string",
			policy: PolicyResourceModel{
				Type:     types.StringValue("patch"),
				Platform: platformList("darwin"),
			},
			expected: "",
		},
		{
			name: "patch policy with null platform — empty string",
			policy: PolicyResourceModel{
				Type:     types.StringValue("patch"),
				Platform: types.ListNull(types.StringType),
			},
			expected: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := policyPlatformForRequest(context.Background(), tc.policy)
			if got != tc.expected {
				t.Fatalf("expected %q, got %q", tc.expected, got)
			}
		})
	}
}

// TestAccPolicyResource_patchWhenClosedValidators pins the plan-time rules for
// patch_when_closed, each mirroring a Fleet 4.91 rejection:
//
//   - non-patch policy: 400 `"patch_when_closed" is only supported for patch policies`
//   - continuous automations off: 400 `If "patch_when_closed" is true,
//     "continuous_automations_enabled" can't be set to false.`
//   - global policy: Fleet accepts the request but silently drops the field,
//     which would be perpetual drift, so the provider requires team_id.
func TestAccPolicyResource_patchWhenClosedValidators(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                           = %[1]q
  query                          = "SELECT 1;"
  team_id                        = 1
  continuous_automations_enabled = true
  patch_when_closed              = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`(?s)patch_when_closed\s+is\s+only\s+supported\s+when\s+type`),
			},
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                    = %[1]q
  team_id                 = 1
  type                    = "patch"
  patch_software_title_id = 999
  patch_when_closed       = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`(?s)continuous_automations_enabled\s+must\s+be\s+true`),
			},
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name              = %[1]q
  query             = "SELECT 1;"
  patch_when_closed = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`team_id\s+required`),
			},
		},
	})
}

// TestAccPolicyResource_patchWhenClosed exercises patch_when_closed against a
// live Fleet, including toggling it off and back on: Fleet echoes the stored
// value, so a mismatch would surface as drift.
func TestAccPolicyResource_patchWhenClosed(t *testing.T) {
	policyName := "tf-acc-test-pwc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	teamName := "tf-acc-team-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	// The installer is added out of band rather than with
	// fleetdm_software_fleet_maintained_app on purpose. Turning on
	// patch_when_closed makes Fleet write a managed pre_install_query onto the
	// installer -- see the note on the attribute. Keeping the installer outside
	// Terraform lets this test assert patch_when_closed itself.
	// Set up before the step configs are built: TestStep.Config is a string
	// evaluated now, whereas PreCheck runs later. Both gates have to be
	// repeated here -- resource.Test's own TF_ACC skip also happens later, and
	// this helper writes to the live server, so without the TF_ACC check a
	// plain `go test ./internal/...` with Fleet credentials exported would
	// create a fleet and install software before skipping.
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC must be set for live acceptance tests")
	}
	testAccPreCheck(t)
	fleetID, titleID := addFleetMaintainedAppOutOfBand(t, teamName, "1Password", "darwin")

	cfg := func(patchWhenClosed bool) string {
		return providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                           = %[1]q
  team_id                        = %[2]d
  type                           = "patch"
  patch_software_title_id        = %[3]d
  continuous_automations_enabled = true
  patch_when_closed              = %[4]t
}
`, policyName, fleetID, titleID, patchWhenClosed)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(true),
				Check: resource.TestCheckResourceAttr(
					"fleetdm_policy.test", "patch_when_closed", "true"),
			},
			{
				Config:   cfg(true),
				PlanOnly: true,
			},
			{
				Config: cfg(false),
				Check: resource.TestCheckResourceAttr(
					"fleetdm_policy.test", "patch_when_closed", "false"),
			},
			{
				Config: cfg(true),
				Check: resource.TestCheckResourceAttr(
					"fleetdm_policy.test", "patch_when_closed", "true"),
			},
		},
	})
}

func TestAccPolicyResource_notifyBeforePatchingValidators(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                           = %[1]q
  query                          = "SELECT 1;"
  team_id                        = 1
  continuous_automations_enabled = true
  notify_before_patching         = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`(?s)notify_before_patching\s+is\s+only\s+supported\s+when\s+type`),
			},
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                    = %[1]q
  team_id                 = 1
  type                    = "patch"
  patch_software_title_id = 999
  notify_before_patching  = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`(?s)continuous_automations_enabled\s+must\s+be\s+true\s+when\s+notify_before_patching`),
			},
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                           = %[1]q
  team_id                        = 1
  type                           = "patch"
  patch_software_title_id        = 999
  continuous_automations_enabled = true
  patch_when_closed              = true
  notify_before_patching         = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`(?s)Only\s+one\s+of\s+patch_when_closed,\s+notify_before_patching\s+or\s+patch_deadline`),
			},
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                   = %[1]q
  query                  = "SELECT 1;"
  notify_before_patching = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`team_id\s+required`),
			},
		},
	})
}

// TestAccPolicyResource_notifyBeforePatching exercises notify_before_patching
// against a live Fleet 4.93+, including switching to patch_when_closed and
// back in single applies: the two are mutually exclusive, so each switch has
// to clear one flag and set the other in the same request.
func TestAccPolicyResource_notifyBeforePatching(t *testing.T) {
	policyName := "tf-acc-test-nbp-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	teamName := "tf-acc-team-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	// Out-of-band installer and early gates for the same reasons as
	// TestAccPolicyResource_patchWhenClosed.
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC must be set for live acceptance tests")
	}
	testAccPreCheck(t)
	fleetID, titleID := addFleetMaintainedAppOutOfBand(t, teamName, "1Password", "darwin")

	cfg := func(patchWhenClosed, notify bool) string {
		return providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                           = %[1]q
  team_id                        = %[2]d
  type                           = "patch"
  patch_software_title_id        = %[3]d
  continuous_automations_enabled = true
  patch_when_closed              = %[4]t
  notify_before_patching         = %[5]t
}
`, policyName, fleetID, titleID, patchWhenClosed, notify)
	}
	flags := func(patchWhenClosed, notify string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("fleetdm_policy.test", "patch_when_closed", patchWhenClosed),
			resource.TestCheckResourceAttr("fleetdm_policy.test", "notify_before_patching", notify),
		)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg(false, true), Check: flags("false", "true")},
			{Config: cfg(false, true), PlanOnly: true},
			{Config: cfg(true, false), Check: flags("true", "false")},
			{Config: cfg(false, true), Check: flags("false", "true")},
			{
				ResourceName:      "fleetdm_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
				// Fleet touches the policy row just after the update returns,
				// moving updated_at by a second.
				ImportStateVerifyIgnore: []string{"updated_at"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["fleetdm_policy.test"]
					if !ok {
						return "", fmt.Errorf("fleetdm_policy.test not found in state")
					}
					return rs.Primary.Attributes["team_id"] + ":" + rs.Primary.Attributes["id"], nil
				},
			},
			{Config: cfg(false, false), Check: flags("false", "false")},
		},
	})
}

func TestAccPolicyResource_patchDeadlineValidators(t *testing.T) {
	policyName := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                           = %[1]q
  query                          = "SELECT 1;"
  team_id                        = 1
  continuous_automations_enabled = true
  patch_deadline                 = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`(?s)patch_deadline\s+is\s+only\s+supported\s+when\s+type`),
			},
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                    = %[1]q
  team_id                 = 1
  type                    = "patch"
  patch_software_title_id = 999
  patch_deadline          = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`(?s)continuous_automations_enabled\s+must\s+be\s+true\s+when\s+patch_deadline`),
			},
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                           = %[1]q
  team_id                        = 1
  type                           = "patch"
  patch_software_title_id        = 999
  continuous_automations_enabled = true
  notify_before_patching         = true
  patch_deadline                 = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`(?s)Only\s+one\s+of\s+patch_when_closed,\s+notify_before_patching\s+or\s+patch_deadline`),
			},
			{
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name           = %[1]q
  query          = "SELECT 1;"
  patch_deadline = true
}
`, policyName),
				ExpectError: regexp.MustCompile(`team_id\s+required`),
			},
		},
	})
}

// TestAccPolicyResource_patchDeadline exercises patch_deadline against a live
// Fleet 4.95+, switching between all three patch options in single applies.
// Fleet does not clear the other options itself, so each switch has to clear
// one flag and set the other in the same request.
func TestAccPolicyResource_patchDeadline(t *testing.T) {
	policyName := "tf-acc-test-pd-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	teamName := "tf-acc-team-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	// Out-of-band installer and early gates for the same reasons as
	// TestAccPolicyResource_patchWhenClosed.
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC must be set for live acceptance tests")
	}
	testAccPreCheck(t)
	fleetID, titleID := addFleetMaintainedAppOutOfBand(t, teamName, "1Password", "darwin")

	cfg := func(patchWhenClosed, notify, deadline bool) string {
		return providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name                           = %[1]q
  team_id                        = %[2]d
  type                           = "patch"
  patch_software_title_id        = %[3]d
  continuous_automations_enabled = true
  patch_when_closed              = %[4]t
  notify_before_patching         = %[5]t
  patch_deadline                 = %[6]t
}
`, policyName, fleetID, titleID, patchWhenClosed, notify, deadline)
	}
	flags := func(patchWhenClosed, notify, deadline string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("fleetdm_policy.test", "patch_when_closed", patchWhenClosed),
			resource.TestCheckResourceAttr("fleetdm_policy.test", "notify_before_patching", notify),
			resource.TestCheckResourceAttr("fleetdm_policy.test", "patch_deadline", deadline),
		)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg(false, false, true), Check: flags("false", "false", "true")},
			{Config: cfg(false, false, true), PlanOnly: true},
			{Config: cfg(false, true, false), Check: flags("false", "true", "false")},
			{Config: cfg(true, false, false), Check: flags("true", "false", "false")},
			{Config: cfg(false, false, true), Check: flags("false", "false", "true")},
			{
				ResourceName:      "fleetdm_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
				// Fleet touches the policy row just after the update returns,
				// moving updated_at by a second.
				ImportStateVerifyIgnore: []string{"updated_at"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["fleetdm_policy.test"]
					if !ok {
						return "", fmt.Errorf("fleetdm_policy.test not found in state")
					}
					return rs.Primary.Attributes["team_id"] + ":" + rs.Primary.Attributes["id"], nil
				},
			},
			{Config: cfg(false, false, false), Check: flags("false", "false", "false")},
		},
	})
}

// TestBuildPolicyUpdateRequest_premiumFlags pins what reaches the wire for the
// premium-only switches. Fleet Free answers "option X requires a premium
// license" to any of them being present, even as false, so a switch that is
// off and was off must be left out entirely.
func TestBuildPolicyUpdateRequest_premiumFlags(t *testing.T) {
	keys := []string{"continuous_automations_enabled", "patch_when_closed", "notify_before_patching", "patch_deadline", "hidden"}
	tests := []struct {
		name    string
		planned bool
		prior   types.Bool
		want    string // "" means the key must be absent
	}{
		{name: "off and was off", planned: false, prior: types.BoolValue(false), want: ""},
		{name: "off on create follow-up", planned: false, prior: types.BoolNull(), want: ""},
		{name: "turned on", planned: true, prior: types.BoolValue(false), want: "true"},
		{name: "stays on", planned: true, prior: types.BoolValue(true), want: "true"},
		{name: "cleared", planned: false, prior: types.BoolValue(true), want: "false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := PolicyResourceModel{
				Name:                         types.StringValue("p"),
				Query:                        types.StringValue("SELECT 1;"),
				Type:                         types.StringValue("dynamic"),
				Platform:                     types.ListNull(types.StringType),
				ContinuousAutomationsEnabled: types.BoolValue(tt.planned),
				PatchWhenClosed:              types.BoolValue(tt.planned),
				NotifyBeforePatching:         types.BoolValue(tt.planned),
				PatchDeadline:                types.BoolValue(tt.planned),
				Hidden:                       types.BoolValue(tt.planned),
			}
			prior := policyPriorAutomations{
				ContinuousAutomationsEnabled: tt.prior,
				PatchWhenClosed:              tt.prior,
				NotifyBeforePatching:         tt.prior,
				PatchDeadline:                tt.prior,
				Hidden:                       tt.prior,
			}
			var diags diag.Diagnostics
			req := buildPolicyUpdateRequest(context.Background(), data, prior, &diags)
			if diags.HasError() {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
			raw, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			for _, k := range keys {
				got, present := body[k]
				switch {
				case tt.want == "" && present:
					t.Errorf("%s: expected the key to be omitted, got %s", k, got)
				case tt.want != "" && string(got) != tt.want:
					t.Errorf("%s: expected %s, got %q (present=%v)", k, tt.want, got, present)
				}
			}
		})
	}
}

// addFleetMaintainedAppOutOfBand creates a fleet and adds a Fleet-maintained
// app to it directly through the API, returning the fleet ID and the resulting
// software title ID. Used where a Terraform-managed installer would contend
// with Fleet's own writes.
//
// The app is resolved by name and platform rather than by catalog ID: those IDs
// are assigned by Fleet's own catalog and shift between releases, so a
// hardcoded one would break against the non-blocking `latest` Fleet job for a
// reason unrelated to the test.
func addFleetMaintainedAppOutOfBand(t *testing.T, fleetName, appName, platform string) (int64, int64) {
	t.Helper()
	verifyTLS := true
	if v := os.Getenv("FLEETDM_VERIFY_TLS"); v == "false" || v == "0" {
		verifyTLS = false
	}
	client, err := fleetdm.NewClient(fleetdm.ClientConfig{
		ServerAddress: os.Getenv("FLEETDM_URL"),
		APIKey:        os.Getenv("FLEETDM_API_TOKEN"),
		VerifyTLS:     verifyTLS,
	})
	if err != nil {
		t.Fatalf("failed to build fleet client: %v", err)
	}

	ctx := context.Background()
	fleet, err := client.CreateTeam(ctx, fleetdm.CreateTeamRequest{Name: fleetName})
	if err != nil {
		t.Fatalf("failed to create fleet %q: %v", fleetName, err)
	}
	// Registered before the catalog lookup and the install below: either can
	// t.Fatalf, and without this the fleet would be left behind on the server.
	t.Cleanup(func() {
		if err := client.DeleteTeam(context.Background(), fleet.ID); err != nil {
			t.Logf("failed to clean up fleet %d: %v", fleet.ID, err)
		}
	})
	apps, err := client.ListFleetMaintainedApps(ctx, nil)
	if err != nil {
		t.Fatalf("failed to list fleet-maintained apps: %v", err)
	}
	appID := 0
	for _, app := range apps {
		if app.Name == appName && app.Platform == platform {
			appID = app.ID
			break
		}
	}
	if appID == 0 {
		t.Fatalf("fleet-maintained app %q for %s not found in Fleet's catalog", appName, platform)
	}

	// AddFleetMaintainedAppRequest still takes int team IDs, so bound the
	// conversion rather than truncating silently.
	if fleet.ID > math.MaxInt32 {
		t.Fatalf("fleet id %d does not fit an int32", fleet.ID)
	}
	title, err := client.AddFleetMaintainedApp(ctx, &fleetdm.AddFleetMaintainedAppRequest{
		TeamID:               int(fleet.ID),
		FleetMaintainedAppID: appID,
	})
	if err != nil {
		t.Fatalf("failed to add fleet-maintained app %q: %v", appName, err)
	}
	return fleet.ID, int64(title.ID)
}

// fakePolicyAutomationServer is a stateful stand-in for Fleet 4.92's team
// policy endpoints, covering software_package_id and profile_uuid. It records
// every create/update body so tests can assert what went on the wire.
type fakePolicyAutomationServer struct {
	srv *httptest.Server

	mu          sync.Mutex
	bodies      []map[string]json.RawMessage
	description string
	platform    string
	titleID     int64
	packageID   int64
	profileUUID string
	// pre492 makes the fake behave like an older Fleet: the two 4.92 keys are
	// ignored on write and never echoed.
	pre492 bool
	// deleted counts the delete requests the fake received.
	deleted int
}

// fakePolicyDefaultPackageID is the package the fake resolves when a title is
// set without a pinned package, like Fleet's first-added package.
const fakePolicyDefaultPackageID = 501

func newFakePolicyAutomationServer(t *testing.T) *fakePolicyAutomationServer {
	t.Helper()
	f := &fakePolicyAutomationServer{}
	const base = "/api/v1/fleet/fleets/7/policies"
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if serveFleetVersion(w, r, "4.95.0") {
			return
		}
		switch {
		case r.URL.Path == base && r.Method == http.MethodPost:
			f.apply(t, r, true)
		case r.URL.Path == base+"/42" && r.Method == http.MethodPatch:
			f.apply(t, r, false)
		case r.URL.Path == base+"/42" && r.Method == http.MethodGet:
		case r.URL.Path == base+"/delete" && r.Method == http.MethodPost:
			f.deleted++
			_, _ = w.Write([]byte(`{"deleted":[42]}`))
			return
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"policy": f.policy()})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// apply mirrors Fleet's handling: the title is re-resolved whenever it is
// sent (a zero or absent package selecting the default), and an absent
// profile_uuid leaves the profile unchanged.
func (f *fakePolicyAutomationServer) apply(t *testing.T, r *http.Request, create bool) {
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Errorf("decode request body: %v", err)
		return
	}
	f.bodies = append(f.bodies, body)
	if raw, ok := body["description"]; ok {
		_ = json.Unmarshal(raw, &f.description)
	}
	if raw, ok := body["platform"]; ok {
		_ = json.Unmarshal(raw, &f.platform)
	}
	if raw, ok := body["software_title_id"]; ok || create {
		var title, pkg int64
		_ = json.Unmarshal(raw, &title)
		_ = json.Unmarshal(body["software_package_id"], &pkg)
		f.titleID, f.packageID = title, 0
		if title != 0 {
			f.packageID = fakePolicyDefaultPackageID
			if pkg != 0 && !f.pre492 {
				f.packageID = pkg
			}
		}
	}
	if raw, ok := body["profile_uuid"]; ok && !f.pre492 {
		_ = json.Unmarshal(raw, &f.profileUUID)
	}
}

func (f *fakePolicyAutomationServer) policy() map[string]any {
	p := map[string]any{
		"id":          42,
		"name":        "tf-mock-policy",
		"query":       "SELECT 1;",
		"description": f.description,
		"platform":    f.platform,
		"team_id":     7,
		"type":        "dynamic",
	}
	if f.titleID != 0 {
		p["install_software"] = map[string]any{
			"name":              "Mock App",
			"software_title_id": f.titleID,
		}
		if !f.pre492 {
			p["install_software"].(map[string]any)["software_package_id"] = f.packageID
		}
	}
	if f.profileUUID != "" {
		p["resend_configuration_profile"] = map[string]any{
			"profile_uuid": f.profileUUID,
			"name":         "Profile " + f.profileUUID,
		}
	}
	return p
}

// expectLastBody asserts the most recent create/update body carries each key
// with the given raw JSON value, or lacks the key when the value is "".
func (f *fakePolicyAutomationServer) expectLastBody(want map[string]string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.bodies) == 0 {
			return fmt.Errorf("no create/update request recorded")
		}
		body := f.bodies[len(f.bodies)-1]
		for key, value := range want {
			raw, ok := body[key]
			switch {
			case value == "" && ok:
				return fmt.Errorf("expected %s to be absent from the request, got %s", key, raw)
			case value != "" && string(raw) != value:
				return fmt.Errorf("expected %s=%s in the request, got %q", key, value, raw)
			}
		}
		return nil
	}
}

func testAccPolicyAutomationMockConfig(serverURL, description, automation string) string {
	return fmt.Sprintf(`
provider "fleetdm" {
  server_address = %[1]q
  server_version = "4.95.0"
  api_key        = "test-token"
}

resource "fleetdm_policy" "test" {
  name              = "tf-mock-policy"
  query             = "SELECT 1;"
  description       = %[2]q
  team_id           = 7
  platform          = ["darwin"]
  software_title_id = 12
%[3]s}
`, serverURL, description, automation)
}

// TestAccPolicyResource_automationsNotEchoedMock pins a package and a profile
// against a fake that ignores both, as a Fleet before 4.92 does, and expects
// the named errors instead of a generic inconsistent result. Each failed
// create must also delete the policy Fleet made, or a retry would duplicate it.
func TestAccPolicyResource_automationsNotEchoedMock(t *testing.T) {
	f := newFakePolicyAutomationServer(t)
	f.pre492 = true

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccPolicyAutomationMockConfig(f.srv.URL, "one", "  software_package_id = 502\n"),
				ExpectError: regexp.MustCompile(`(?s)Software\s+package\s+pin\s+was\s+not\s+applied.*Fleet\s+4\.92\.0`),
			},
			{
				Config:      testAccPolicyAutomationMockConfig(f.srv.URL, "one", "  profile_uuid = \"a-profile-1\"\n"),
				ExpectError: regexp.MustCompile(`(?s)Configuration\s+profile\s+resend\s+was\s+not\s+applied.*Fleet\s+4\.92\.0`),
			},
		},
	})

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleted != 2 {
		t.Errorf("expected both failed creates to delete the policy, got %d delete requests", f.deleted)
	}
}

// TestAccPolicyResource_packageAndProfileMock walks software_package_id and
// profile_uuid through set, unrelated update, change and removal against a
// mock Fleet, asserting the wire body at each step.
func TestAccPolicyResource_packageAndProfileMock(t *testing.T) {
	f := newFakePolicyAutomationServer(t)
	pinned := func(pkg int, profile string) string {
		return fmt.Sprintf("  software_package_id = %d\n  profile_uuid        = %q\n", pkg, profile)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccPolicyAutomationMockConfig(f.srv.URL, "one", pinned(502, "a-profile-1")),
				Check: resource.ComposeAggregateTestCheckFunc(
					f.expectLastBody(map[string]string{"software_package_id": "502", "profile_uuid": `"a-profile-1"`}),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "software_package_id", "502"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "install_software.software_package_id", "502"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "profile_uuid", "a-profile-1"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "resend_configuration_profile.profile_uuid", "a-profile-1"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "resend_configuration_profile.name", "Profile a-profile-1"),
				),
			},
			{
				Config:   testAccPolicyAutomationMockConfig(f.srv.URL, "one", pinned(502, "a-profile-1")),
				PlanOnly: true,
			},
			{
				// Import cannot tell a pinned package from Fleet's default, so
				// software_package_id is not adopted.
				ResourceName:            "fleetdm_policy.test",
				ImportState:             true,
				ImportStateId:           "7:42",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"software_package_id"},
			},
			{
				// An unrelated change must still send the pin, or Fleet would
				// fall back to the default package.
				Config: testAccPolicyAutomationMockConfig(f.srv.URL, "two", pinned(502, "a-profile-1")),
				Check: resource.ComposeAggregateTestCheckFunc(
					f.expectLastBody(map[string]string{"software_package_id": "502", "profile_uuid": `"a-profile-1"`}),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "install_software.software_package_id", "502"),
				),
			},
			{
				Config: testAccPolicyAutomationMockConfig(f.srv.URL, "two", pinned(503, "a-profile-2")),
				Check: resource.ComposeAggregateTestCheckFunc(
					f.expectLastBody(map[string]string{"software_package_id": "503", "profile_uuid": `"a-profile-2"`}),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "software_package_id", "503"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "resend_configuration_profile.profile_uuid", "a-profile-2"),
				),
			},
			{
				Config: testAccPolicyAutomationMockConfig(f.srv.URL, "two", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					f.expectLastBody(map[string]string{"software_package_id": "0", "profile_uuid": `""`}),
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "software_package_id"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "install_software.software_package_id", strconv.Itoa(fakePolicyDefaultPackageID)),
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "profile_uuid"),
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "resend_configuration_profile.profile_uuid"),
				),
			},
			{
				Config:   testAccPolicyAutomationMockConfig(f.srv.URL, "two", ""),
				PlanOnly: true,
			},
			{
				// With nothing to clear, neither key goes on the wire.
				Config: testAccPolicyAutomationMockConfig(f.srv.URL, "three", ""),
				Check:  f.expectLastBody(map[string]string{"software_package_id": "", "profile_uuid": ""}),
			},
		},
	})
}

// TestAccPolicyResource_packageAndProfileValidators pins the plan-time checks
// on software_package_id and profile_uuid. No request reaches the server.
func TestAccPolicyResource_packageAndProfileValidators(t *testing.T) {
	cfg := func(body string) string {
		return `
provider "fleetdm" {
  server_address = "http://127.0.0.1:1"
  server_version = "4.95.0"
  api_key        = "test-token"
}

resource "fleetdm_policy" "test" {
  name  = "tf-mock-policy"
  query = "SELECT 1;"
` + body + `}
`
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      cfg("  team_id = 7\n  platform = [\"linux\"]\n  profile_uuid = \"a-profile\"\n"),
				ExpectError: regexp.MustCompile(`(?s)profile_uuid\s+is\s+only\s+supported\s+on\s+policies\s+whose\s+platform\s+includes`),
			},
			{
				Config:      cfg("  team_id = 7\n  platform = [\"linux\", \"chrome\"]\n  profile_uuid = \"w-profile\"\n"),
				ExpectError: regexp.MustCompile(`(?s)Unsupported\s+platform`),
			},
			{
				Config:      cfg("  profile_uuid = \"a-profile\"\n"),
				ExpectError: regexp.MustCompile(`(?s)profile_uuid\s+is\s+only\s+supported\s+on\s+team\s+policies`),
			},
			{
				Config:      cfg("  team_id = 7\n  profile_uuid = \"\"\n"),
				ExpectError: regexp.MustCompile(`(?s)string\s+length\s+must\s+be\s+at\s+least\s+1`),
			},
			{
				Config:      cfg("  team_id = 7\n  software_package_id = 5\n"),
				ExpectError: regexp.MustCompile(`(?s)Attribute\s+"software_title_id"\s+must\s+be\s+specified\s+when\s+"software_package_id"\s+is\s+specified`),
			},
			{
				Config:      cfg("  team_id = 7\n  software_title_id = 12\n  software_package_id = 0\n"),
				ExpectError: regexp.MustCompile(`(?s)must\s+be\s+at\s+least\s+1`),
			},
			{
				Config:      cfg("  software_title_id = 12\n  software_package_id = 5\n"),
				ExpectError: regexp.MustCompile(`(?s)software_package_id\s+is\s+only\s+supported\s+on\s+team\s+policies`),
			},
		},
	})
}

// TestPolicyPlatformsCanResendProfile mirrors Fleet's PolicyVerifyResendProfile
// platform rule.
func TestPolicyPlatformsCanResendProfile(t *testing.T) {
	list := func(elems ...attr.Value) types.List {
		return types.ListValueMust(types.StringType, elems)
	}
	cases := []struct {
		name string
		in   types.List
		want bool
	}{
		{"null", types.ListNull(types.StringType), true},
		{"unknown", types.ListUnknown(types.StringType), true},
		{"empty means all platforms", list(), true},
		{"darwin", list(types.StringValue("darwin")), true},
		{"windows among others", list(types.StringValue("linux"), types.StringValue("windows")), true},
		{"linux only", list(types.StringValue("linux")), false},
		{"linux and chrome", list(types.StringValue("linux"), types.StringValue("chrome")), false},
		{"unknown element defers", list(types.StringValue("linux"), types.StringUnknown()), true},
	}
	for _, tc := range cases {
		if got := policyPlatformsCanResendProfile(tc.in); got != tc.want {
			t.Errorf("%s: want %t, got %t", tc.name, tc.want, got)
		}
	}
}

// skipBeforeFleet492 skips a live test when the server predates Fleet 4.92,
// which ignores the 4.92 keys and never echoes them. An unparsable version
// runs the test rather than hiding it.
func skipBeforeFleet492(t *testing.T) {
	t.Helper()
	client, err := fleetdm.NewClient(fleetdm.ClientConfig{
		ServerAddress: os.Getenv("FLEETDM_URL"),
		APIKey:        os.Getenv("FLEETDM_API_TOKEN"),
		VerifyTLS:     os.Getenv("FLEETDM_VERIFY_TLS") != "false" && os.Getenv("FLEETDM_VERIFY_TLS") != "0",
	})
	if err != nil {
		t.Fatalf("failed to build fleet client: %v", err)
	}
	info, err := client.GetVersion(context.Background())
	if err != nil {
		t.Fatalf("failed to read the Fleet version: %v", err)
	}
	parts := strings.SplitN(strings.TrimPrefix(info.Version, "v"), ".", 3)
	if len(parts) < 2 {
		return
	}
	major, errMajor := strconv.Atoi(parts[0])
	minor, errMinor := strconv.Atoi(parts[1])
	if errMajor != nil || errMinor != nil {
		return
	}
	if major < 4 || (major == 4 && minor < 92) {
		t.Skipf("profile_uuid needs Fleet 4.92+, server reports %s", info.Version)
	}
}

// TestAccPolicyResource_profileUUIDLive attaches a team Apple configuration
// profile to a policy's resend automation against a live Fleet, then clears it.
func TestAccPolicyResource_profileUUIDLive(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	fleetName := "tf-acc-resend-" + suffix
	policyName := "tf-acc-test-resend-" + suffix
	profileName := "TF Acc Resend " + suffix

	cfg := func(withProfile bool) string {
		profileLine := ""
		if withProfile {
			profileLine = "  profile_uuid = fleetdm_configuration_profile.test.profile_uuid\n"
		}
		return providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %[1]q
}

resource "fleetdm_configuration_profile" "test" {
  team_id         = fleetdm_fleet.test.id
  profile_content = %[2]q
}

resource "fleetdm_policy" "test" {
  name     = %[3]q
  query    = "SELECT 1;"
  team_id  = fleetdm_fleet.test.id
  platform = ["darwin"]
%[4]s}
`, fleetName, appleLiveMobileConfig("com.example.tfacc.resend."+suffix, profileName), policyName, profileLine)
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			skipBeforeFleet492(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("fleetdm_policy.test", "profile_uuid", "fleetdm_configuration_profile.test", "profile_uuid"),
					resource.TestCheckResourceAttrPair("fleetdm_policy.test", "resend_configuration_profile.profile_uuid", "fleetdm_configuration_profile.test", "profile_uuid"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "resend_configuration_profile.name", profileName),
				),
			},
			{
				Config:   cfg(true),
				PlanOnly: true,
			},
			{
				ResourceName:      "fleetdm_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["fleetdm_policy.test"]
					if !ok {
						return "", fmt.Errorf("fleetdm_policy.test not found in state")
					}
					return rs.Primary.Attributes["team_id"] + ":" + rs.Primary.Attributes["id"], nil
				},
			},
			{
				Config: cfg(false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "profile_uuid"),
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "resend_configuration_profile.profile_uuid"),
				),
			},
			{
				Config:   cfg(false),
				PlanOnly: true,
			},
		},
	})
}

// TestCheckPatchOptionsAtApply covers patch options that were Unknown at plan,
// where ValidateConfig could not apply the rules.
func TestCheckPatchOptionsAtApply(t *testing.T) {
	tests := []struct {
		name                              string
		continuous, pwc, notify, deadline bool
		wantErr                           bool
	}{
		{name: "nothing on"},
		{name: "notify with continuous", continuous: true, notify: true},
		{name: "notify without continuous", notify: true, wantErr: true},
		{name: "patch_when_closed without continuous", pwc: true, wantErr: true},
		{name: "deadline with continuous", continuous: true, deadline: true},
		{name: "deadline without continuous", deadline: true, wantErr: true},
		{name: "pwc and notify", continuous: true, pwc: true, notify: true, wantErr: true},
		{name: "pwc and deadline", continuous: true, pwc: true, deadline: true, wantErr: true},
		{name: "notify and deadline", continuous: true, notify: true, deadline: true, wantErr: true},
		{name: "all three", continuous: true, pwc: true, notify: true, deadline: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var diags diag.Diagnostics
			checkPatchOptionsAtApply(PolicyResourceModel{
				ContinuousAutomationsEnabled: types.BoolValue(tt.continuous),
				PatchWhenClosed:              types.BoolValue(tt.pwc),
				NotifyBeforePatching:         types.BoolValue(tt.notify),
				PatchDeadline:                types.BoolValue(tt.deadline),
			}, &diags)
			if diags.HasError() != tt.wantErr {
				t.Errorf("HasError() = %v, want %v: %v", diags.HasError(), tt.wantErr, diags)
			}
		})
	}
}

// TestCheckPatchOptionsExclusive covers Fleet 4.95's rule that at most one of
// the three patch options is true. Unknown values defer to the API.
func TestCheckPatchOptionsExclusive(t *testing.T) {
	on, off, unknown := types.BoolValue(true), types.BoolValue(false), types.BoolUnknown()
	tests := []struct {
		name                    string
		pwc, notify, deadline   types.Bool
		wantErr                 bool
		wantPath, wantInMessage string
	}{
		{name: "none", pwc: off, notify: off, deadline: off},
		{name: "pwc only", pwc: on, notify: off, deadline: off},
		{name: "notify only", pwc: off, notify: on, deadline: off},
		{name: "deadline only", pwc: off, notify: off, deadline: on},
		{name: "null deadline", pwc: on, notify: off, deadline: types.BoolNull()},
		{name: "deadline with unknown other", pwc: unknown, notify: unknown, deadline: on},
		{name: "pwc and notify", pwc: on, notify: on, deadline: off, wantErr: true, wantPath: "notify_before_patching", wantInMessage: "patch_when_closed, notify_before_patching)"},
		{name: "pwc and deadline", pwc: on, notify: off, deadline: on, wantErr: true, wantPath: "patch_deadline", wantInMessage: "patch_when_closed, patch_deadline)"},
		{name: "notify and deadline", pwc: off, notify: on, deadline: on, wantErr: true, wantPath: "patch_deadline", wantInMessage: "notify_before_patching, patch_deadline)"},
		{name: "all three", pwc: on, notify: on, deadline: on, wantErr: true, wantPath: "patch_deadline", wantInMessage: "patch_when_closed, notify_before_patching, patch_deadline)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var diags diag.Diagnostics
			checkPatchOptionsExclusive(PolicyResourceModel{
				PatchWhenClosed:      tt.pwc,
				NotifyBeforePatching: tt.notify,
				PatchDeadline:        tt.deadline,
			}, &diags)
			if diags.HasError() != tt.wantErr {
				t.Fatalf("HasError() = %v, want %v: %v", diags.HasError(), tt.wantErr, diags)
			}
			if !tt.wantErr {
				return
			}
			if diags.ErrorsCount() != 1 {
				t.Fatalf("expected one error, got %v", diags)
			}
			d, ok := diags.Errors()[0].(diag.DiagnosticWithPath)
			if !ok || !d.Path().Equal(path.Root(tt.wantPath)) {
				t.Errorf("expected the error on %s, got %v", tt.wantPath, diags.Errors()[0])
			}
			if !strings.Contains(diags.Errors()[0].Detail(), tt.wantInMessage) {
				t.Errorf("expected detail to contain %q, got %q", tt.wantInMessage, diags.Errors()[0].Detail())
			}
		})
	}
}

// TestCheckPolicyAutomationsEchoed_patchDeadline covers a Fleet before 4.95,
// which drops patch_deadline and echoes it as false.
func TestCheckPolicyAutomationsEchoed_patchDeadline(t *testing.T) {
	planned := policyPriorAutomations{PatchDeadline: types.BoolValue(true)}

	var diags diag.Diagnostics
	checkPolicyAutomationsEchoed(planned, PolicyResourceModel{PatchDeadline: types.BoolValue(false)}, &diags)
	if !diags.HasError() || !strings.Contains(diags.Errors()[0].Detail(), "Fleet 4.95.0") {
		t.Errorf("expected a patch_deadline error naming Fleet 4.95.0, got %v", diags)
	}

	diags = nil
	checkPolicyAutomationsEchoed(planned, PolicyResourceModel{PatchDeadline: types.BoolValue(true)}, &diags)
	if diags.HasError() {
		t.Errorf("expected no error when Fleet echoes patch_deadline, got %v", diags)
	}

	diags = nil
	checkPolicyAutomationsEchoed(policyPriorAutomations{PatchDeadline: types.BoolValue(false)}, PolicyResourceModel{PatchDeadline: types.BoolValue(false)}, &diags)
	if diags.HasError() {
		t.Errorf("expected no error when patch_deadline is off, got %v", diags)
	}
}

// TestAccPolicyResource_patchDeadlineNotEchoedMock creates a patch policy with
// patch_deadline against a fake Fleet that drops the field, as Fleet before
// 4.95 does. The create must send it, fail with the named error, and delete
// the policy it made.
func TestAccPolicyResource_patchDeadlineNotEchoedMock(t *testing.T) {
	const base = "/api/v1/fleet/fleets/7/policies"
	var (
		mu      sync.Mutex
		bodies  []map[string]json.RawMessage
		deleted int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if serveFleetVersion(w, r, "4.95.0") {
			return
		}
		switch {
		case r.URL.Path == base && r.Method == http.MethodPost:
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request body: %v", err)
			}
			bodies = append(bodies, body)
			_, _ = w.Write([]byte(`{"policy":{"id":42,"name":"tf-mock-policy","team_id":7,"type":"patch",` +
				`"patch_software":{"name":"Mock App","software_title_id":12},"continuous_automations_enabled":true}}`))
		case r.URL.Path == base+"/delete" && r.Method == http.MethodPost:
			deleted++
			_, _ = w.Write([]byte(`{"deleted":[42]}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
provider "fleetdm" {
  server_address = %q
  server_version = "4.95.0"
  api_key        = "test-token"
}

resource "fleetdm_policy" "test" {
  name                           = "tf-mock-policy"
  team_id                        = 7
  type                           = "patch"
  patch_software_title_id        = 12
  continuous_automations_enabled = true
  patch_deadline                 = true
}
`, srv.URL),
				ExpectError: regexp.MustCompile(`(?s)Patch\s+deadline\s+was\s+not\s+applied.*Fleet\s+4\.95\.0`),
			},
		},
	})

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 {
		t.Fatalf("expected one create request, got %d", len(bodies))
	}
	for key, want := range map[string]string{"patch_deadline": "true", "continuous_automations_enabled": "true"} {
		if got := string(bodies[0][key]); got != want {
			t.Errorf("expected %s=%s in the create body, got %q", key, want, got)
		}
	}
	for _, key := range []string{"patch_when_closed", "notify_before_patching"} {
		if raw, ok := bodies[0][key]; ok {
			t.Errorf("expected %s to be absent from the create body, got %s", key, raw)
		}
	}
	if deleted != 1 {
		t.Errorf("expected the failed create to delete the policy, got %d delete requests", deleted)
	}
}

// TestBuildPolicyUpdateRequest_freeTier pins issue #175: a plain update must
// carry no Premium field at all, because Fleet Free rejects one that is
// present even as false, null or []. Clearing a value the policy had still
// sends the explicit null or [].
func TestBuildPolicyUpdateRequest_freeTier(t *testing.T) {
	premiumKeys := []string{
		"critical", "hidden", "calendar_events_enabled", "conditional_access_enabled", "software_title_id", "script_id", "labels_include_any", "labels_exclude_any",
		"labels_include_all", "labels_exclude_all", "continuous_automations_enabled", "patch_when_closed",
		"notify_before_patching", "patch_deadline", "software_package_id", "profile_uuid",
	}
	nullSet := types.SetNull(types.StringType)
	plain := PolicyResourceModel{
		Name:                         types.StringValue("p"),
		Query:                        types.StringValue("SELECT 1;"),
		Type:                         types.StringValue("dynamic"),
		Platform:                     types.ListNull(types.StringType),
		Critical:                     types.BoolValue(false),
		Hidden:                       types.BoolValue(false),
		CalendarEventsEnabled:        types.BoolValue(false),
		ConditionalAccessEnabled:     types.BoolValue(false),
		SoftwareTitleID:              types.Int64Null(),
		ScriptID:                     types.Int64Null(),
		SoftwarePackageID:            types.Int64Null(),
		ProfileUUID:                  types.StringNull(),
		ContinuousAutomationsEnabled: types.BoolValue(false),
		PatchWhenClosed:              types.BoolValue(false),
		NotifyBeforePatching:         types.BoolValue(false),
		PatchDeadline:                types.BoolValue(false),
		LabelsIncludeAny:             nullSet,
		LabelsExcludeAny:             nullSet,
		LabelsIncludeAll:             nullSet,
		LabelsExcludeAll:             nullSet,
	}
	body := func(prior policyPriorAutomations) map[string]json.RawMessage {
		t.Helper()
		var diags diag.Diagnostics
		req := buildPolicyUpdateRequest(context.Background(), plain, prior, &diags)
		if diags.HasError() {
			t.Fatalf("unexpected diagnostics: %v", diags)
		}
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]json.RawMessage
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	got := body(policyPriorAutomations{
		Critical: types.BoolValue(false), Hidden: types.BoolValue(false), SoftwareTitleID: types.Int64Null(), ScriptID: types.Int64Null(),
		LabelsIncludeAny: nullSet, LabelsExcludeAny: nullSet, LabelsIncludeAll: nullSet, LabelsExcludeAll: nullSet,
	})
	for _, k := range premiumKeys {
		if v, ok := got[k]; ok {
			t.Errorf("plain update must leave out %s, got %s", k, v)
		}
	}

	cleared := body(policyPriorAutomations{
		Critical:                 types.BoolValue(true),
		Hidden:                   types.BoolValue(true),
		CalendarEventsEnabled:    types.BoolValue(true),
		ConditionalAccessEnabled: types.BoolValue(true),
		SoftwareTitleID:          types.Int64Value(7),
		ScriptID:                 types.Int64Value(9),
		LabelsIncludeAny:         types.SetValueMust(types.StringType, []attr.Value{types.StringValue("Macs")}),
		LabelsExcludeAny:         nullSet, LabelsIncludeAll: nullSet, LabelsExcludeAll: nullSet,
	})
	for k, want := range map[string]string{
		"critical": "false", "hidden": "false", "calendar_events_enabled": "false", "conditional_access_enabled": "false",
		"software_title_id": "null", "script_id": "null", "labels_include_any": "[]",
	} {
		if string(cleared[k]) != want {
			t.Errorf("clearing %s: got %q, want %s", k, cleared[k], want)
		}
	}
	if _, ok := cleared["labels_exclude_any"]; ok {
		t.Error("a label selector that had no value must stay out of the request")
	}

	// An unchanged software title is still sent: Fleet re-resolves the pinned
	// package from it. Swapping selectors sends the new one and clears the old.
	plain.SoftwareTitleID = types.Int64Value(7)
	plain.LabelsIncludeAll = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("Macs")})
	swapped := body(policyPriorAutomations{
		SoftwareTitleID:  types.Int64Value(7),
		LabelsIncludeAny: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("Macs")}),
		LabelsExcludeAny: nullSet, LabelsIncludeAll: nullSet, LabelsExcludeAll: nullSet,
	})
	for k, want := range map[string]string{
		"software_title_id": "7", "labels_include_any": "[]", "labels_include_all": `["Macs"]`,
	} {
		if string(swapped[k]) != want {
			t.Errorf("unchanged title / selector swap, %s: got %q, want %s", k, swapped[k], want)
		}
	}
}

// TestAccPolicyResource_withoutPremiumFeatures creates and updates a global
// policy using only what Fleet Free supports. Before #175 every update failed
// on Free because the request carried Premium fields set to false, null or
// []. CI's Fleet runs with a Premium dev license, so there it only checks that
// Premium is unaffected; run it against a Free server (fleet serve --dev,
// without --dev_license) to check that tier. TestBuildPolicyUpdateRequest_freeTier
// guards the request body in every run.
func TestAccPolicyResource_withoutPremiumFeatures(t *testing.T) {
	name := "tf-acc-test-free-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	cfg := func(description, query, platform, resolution string) string {
		return providerConfig() + fmt.Sprintf(`
resource "fleetdm_policy" "test" {
  name        = %q
  description = %q
  query       = %q
  platform    = [%q]
  resolution  = %q
}
`, name, description, query, platform, resolution)
	}
	const attr = "fleetdm_policy.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("first", "SELECT 1;", "darwin", "Restart."),
				Check:  resource.TestCheckResourceAttr(attr, "description", "first"),
			},
			{
				Config: cfg("second", "SELECT 2;", "windows", "Reboot."),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(attr, "description", "second"),
					resource.TestCheckResourceAttr(attr, "query", "SELECT 2;"),
					resource.TestCheckResourceAttr(attr, "platform.0", "windows"),
					resource.TestCheckResourceAttr(attr, "resolution", "Reboot."),
				),
			},
			{Config: cfg("second", "SELECT 2;", "windows", "Reboot."), PlanOnly: true},
			{
				ResourceName:            attr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"conditional_access_bypass_enabled", "updated_at"},
			},
		},
	})
}

// Unassigned (team_id = 0) policies accept script, software and profile
// automations, but calendar events stay fleet-only. Plan-only against a mock,
// since ValidateConfig decides before any request.
func TestPolicyResource_unassignedAutomationsAtPlan(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"5.0.0"}`))
	}))
	defer server.Close()
	provider := `
provider "fleetdm" {
  server_address = "` + server.URL + `"
  api_key        = "test-token"
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: provider + `
resource "fleetdm_policy" "test" {
  name      = "unassigned"
  query     = "SELECT 1;"
  team_id   = 0
  script_id = 3
}
`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: provider + `
resource "fleetdm_policy" "test" {
  name                    = "unassigned"
  query                   = "SELECT 1;"
  team_id                 = 0
  calendar_events_enabled = true
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("team_id required"),
			},
			{
				Config: provider + `
resource "fleetdm_policy" "test" {
  name      = "global"
  query     = "SELECT 1;"
  script_id = 3
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("team_id required"),
			},
		},
	})
}
