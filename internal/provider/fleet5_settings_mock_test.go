package provider

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Mock coverage of the Fleet 5 request and response names for app config,
// fleet settings and setup experience. The Fleet 4 shapes are pinned by the
// existing mock tests, whose mocks report 4.95.0.

func TestAccConfigurationResource_fleet5ServerSettingsWire(t *testing.T) {
	mock := newAppConfigMock(false)
	mock.version = "5.0.0"
	server := httptest.NewServer(mock.handler(t))
	defer server.Close()

	managed := mcpDisabledMockConfig(server.URL, "live_query_disabled = true\n  query_reports_disabled = true")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: managed,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_configuration.test", "live_query_disabled", "true"),
					resource.TestCheckResourceAttr("fleetdm_configuration.test", "query_reports_disabled", "true"),
					resource.TestCheckResourceAttr("fleetdm_configuration.test", "scripts_disabled", "false"),
				),
			},
			{Config: managed, PlanOnly: true},
			{
				Config:      mcpDisabledMockConfig(server.URL, "scripts_disabled = true"),
				ExpectError: regexp.MustCompile(`(?s)fleet\s+5\s+removed\s+"scripts_disabled"`),
			},
		},
	})

	mock.mu.Lock()
	defer mock.mu.Unlock()
	if len(mock.serverSettings) == 0 {
		t.Fatal("expected a PATCH request")
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(mock.serverSettings[0]), &sent); err != nil {
		t.Fatal(err)
	}
	if sent["live_reporting_disabled"] != true || sent["discard_reports_data"] != true {
		t.Errorf("Fleet 5 names not sent: %s", mock.serverSettings[0])
	}
	for _, removed := range []string{"live_query_disabled", "query_reports_disabled", "scripts_disabled"} {
		if _, ok := sent[removed]; ok {
			t.Errorf("Fleet 5 body carries removed key %s: %s", removed, mock.serverSettings[0])
		}
	}
}

func TestAccFleetResource_fleet5PolicyIDsRejected(t *testing.T) {
	fake := newFakeFleet()
	fake.version = "5.0.0"
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	cfg := func(policyIDs string) string {
		return fakeFleetProviderConfig(server.URL) + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  webhook_settings = {
    failing_policies_webhook = {
      enable_failing_policies_webhook = true
      destination_url                 = "https://example.com/failing-policies"
      host_batch_size                 = 50
      %s
    }
  }
}
`, name, policyIDs)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(""),
				Check: resource.TestCheckResourceAttr("fleetdm_fleet.test",
					"webhook_settings.failing_policies_webhook.enable_failing_policies_webhook", "true"),
			},
			{
				Config:      cfg("policy_ids = [7]"),
				ExpectError: regexp.MustCompile(`(?s)fleet\s+5\s+removed\s+"policy_ids".*webhook_or_ticket`),
			},
		},
	})

	for _, body := range fake.patchBodies() {
		if strings.Contains(body, "policy_ids") {
			t.Errorf("Fleet 5 PATCH carries policy_ids: %s", body)
		}
	}
}

func TestAccSetupExperienceResource_fleet5Names(t *testing.T) {
	mock := &setupExperienceMock{version: "5.0.0", settings: map[string]any{
		"enable_end_user_authentication":       true,
		"apple_enable_release_device_manually": false,
		"macos_require_all_software":           true,
	}}
	server := httptest.NewServer(mock.handler(t))
	defer server.Close()

	cfg := fmt.Sprintf(`
provider "fleetdm" {
  server_address = %q
  api_key        = "test-token"
}

resource "fleetdm_setup_experience" "test" {
  team_id                        = 4
  enable_end_user_authentication = true
  enable_release_device_manually = false
  require_all_software_macos     = true
}
`, server.URL)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_setup_experience.test", "enable_release_device_manually", "false"),
					resource.TestCheckResourceAttr("fleetdm_setup_experience.test", "require_all_software_macos", "true"),
				),
			},
			{Config: cfg, PlanOnly: true},
		},
	})

	patches := mock.recorded()
	if len(patches) == 0 {
		t.Fatal("expected a PATCH request")
	}
	got := patches[0]
	if got["fleet_id"] != float64(4) || got["apple_enable_release_device_manually"] != false || got["macos_require_all_software"] != true {
		t.Errorf("Fleet 5 names not sent: %v", got)
	}
	for _, removed := range []string{"team_id", "enable_release_device_manually", "require_all_software_macos"} {
		if _, ok := got[removed]; ok {
			t.Errorf("Fleet 5 body carries removed key %s: %v", removed, got)
		}
	}
}
