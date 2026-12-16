package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/l-teles/terraform-provider-fleetdm/internal/fleetdm"
)

// ---------------------------------------------------------------------------
// Mock Fleet
// ---------------------------------------------------------------------------

// fakeFleet is a stand-in for Fleet's fleets endpoints that reproduces the
// merge semantics of v4.91.0's PATCH handler. It exists because several of the
// new attributes cannot be exercised against a live Fleet in dev mode: the
// Google Calendar and conditional access toggles need matching global
// integrations, and Apple OS minimum_version is validated against Apple's live
// Software Lookup Service. enable_recovery_lock_password used to belong on that
// list too; the rig now turns Apple MDM on, so it has live coverage in
// mdm_apple_live_test.go.
//
// Reproducing the merge rules rather than echoing the request back is the point:
// the provider's refresh logic has to survive a server that reports a concrete
// value for every field regardless of what was sent, which is what Fleet does.
type fakeFleet struct {
	mu                 sync.Mutex
	state              map[string]any
	bodies             []string
	agentOptionsBodies []string
	// agentOptionsStatus, when non-zero, makes the agent options endpoint fail.
	agentOptionsStatus int
	// version is the Fleet version the fake reports; empty means 4.95.0.
	version string
}

func newFakeFleet() *fakeFleet {
	return &fakeFleet{state: map[string]any{
		"id":   float64(1),
		"name": "placeholder",
		// A new fleet starts with a copy of the global agent options.
		"agent_options": map[string]any{
			"config": map[string]any{
				"options": map[string]any{"distributed_interval": float64(10)},
			},
		},
		"description": "",
		"user_count":  float64(0),
		"host_count":  float64(0),
		"host_expiry_settings": map[string]any{
			"host_expiry_enabled": false,
			"host_expiry_window":  float64(0),
		},
		// Fleet reports host_status_webhook as null until it is configured, and
		// always reports failing_policies_webhook as a fully-populated object.
		"webhook_settings": map[string]any{
			"host_status_webhook":     nil,
			"host_activities_webhook": nil,
			"failing_policies_webhook": map[string]any{
				"enable_failing_policies_webhook": false,
				"destination_url":                 "",
				"policy_ids":                      nil,
				"host_batch_size":                 float64(0),
			},
		},
		"integrations": map[string]any{
			"jira":                       nil,
			"zendesk":                    nil,
			"google_calendar":            nil,
			"conditional_access_enabled": nil,
		},
		"mdm": map[string]any{
			"enable_disk_encryption":        false,
			"enable_recovery_lock_password": false,
			"windows_require_bitlocker_pin": false,
			"name_template":                 "",
			"macos_updates":                 appleOSUpdatesZero(),
			"ios_updates":                   appleOSUpdatesZero(),
			"ipados_updates":                appleOSUpdatesZero(),
			"windows_updates": map[string]any{
				"deadline_days":     nil,
				"grace_period_days": nil,
			},
			"macos_settings": map[string]any{
				"custom_settings":                   nil,
				"enable_disk_encryption":            false,
				"enable_escrow_disk_encryption_key": false,
			},
			"windows_settings": map[string]any{
				"custom_settings":              nil,
				"enable_managed_local_account": false,
				"enable_disk_encryption":       false,
				"require_bitlocker_pin":        false,
			},
			"linux_settings": map[string]any{
				"enable_escrow_disk_encryption_key": false,
			},
		},
		"features": map[string]any{
			"enable_host_users":         true,
			"enable_software_inventory": true,
			"historical_data": map[string]any{
				"uptime":          true,
				"vulnerabilities": true,
			},
		},
	}}
}

func appleOSUpdatesZero() map[string]any {
	return map[string]any{
		"update_new_hosts": nil,
		"minimum_version":  nil,
		"deadline":         nil,
		"deadline_days":    nil,
	}
}

// patchBodies returns every PATCH body the fake received, so tests can assert
// on which keys made it onto the wire.
func (f *fakeFleet) patchBodies() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.bodies...)
}

// agentOptionsRequests returns every body sent to the agent options endpoint.
func (f *fakeFleet) agentOptionsRequests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.agentOptionsBodies...)
}

func (f *fakeFleet) start(t *testing.T) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")

		switch {
		case serveFleetVersion(w, r, f.version):
		case r.URL.Path == "/api/v1/fleet/fleets" && r.Method == http.MethodPost:
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("failed to decode create body: %v", err)
			}
			if v, ok := req["name"].(string); ok {
				f.state["name"] = v
			}
			if v, ok := req["description"].(string); ok {
				f.state["description"] = v
			}
			f.respond(t, w)

		case r.URL.Path == "/api/v1/fleet/fleets/1" && r.Method == http.MethodGet:
			f.respond(t, w)

		case r.URL.Path == "/api/v1/fleet/fleets/1" && r.Method == http.MethodPatch:
			var raw json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
				t.Errorf("failed to decode patch body: %v", err)
			}
			f.bodies = append(f.bodies, string(raw))

			var req map[string]any
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Errorf("failed to unmarshal patch body: %v", err)
			}
			if msg := f.apply(req); msg != "" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				if err := json.NewEncoder(w).Encode(map[string]any{
					"message": "Validation Failed",
					"errors":  []map[string]string{{"name": "mdm", "reason": msg}},
				}); err != nil {
					t.Errorf("failed to encode error response: %v", err)
				}
				return
			}
			f.respond(t, w)

		case r.URL.Path == "/api/v1/fleet/fleets/1/agent_options" && r.Method == http.MethodPost:
			var raw json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
				t.Errorf("failed to decode agent options body: %v", err)
			}
			f.agentOptionsBodies = append(f.agentOptionsBodies, string(raw))
			if f.agentOptionsStatus != 0 {
				w.WriteHeader(f.agentOptionsStatus)
				if err := json.NewEncoder(w).Encode(map[string]any{
					"message": "Bad request",
					"errors":  []map[string]string{{"name": "base", "reason": "invalid agent options"}},
				}); err != nil {
					t.Errorf("failed to encode error response: %v", err)
				}
				return
			}
			// Stored as a map, so the response comes back with its keys
			// re-ordered, as Fleet's JSON column does.
			var options any
			if err := json.Unmarshal(raw, &options); err != nil {
				t.Errorf("failed to unmarshal agent options body: %v", err)
			}
			f.state["agent_options"] = options
			f.respond(t, w)

		case r.URL.Path == "/api/v1/fleet/fleets/1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusOK)
			if err := json.NewEncoder(w).Encode(map[string]any{}); err != nil {
				t.Errorf("failed to encode delete response: %v", err)
			}

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func (f *fakeFleet) respond(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(map[string]any{"fleet": f.state}); err != nil {
		t.Errorf("failed to encode fleet response: %v", err)
	}
}

// apply mirrors Fleet's ModifyTeam merge rules: v4.91.0 for most keys, and
// v4.92.1 for disk encryption. It returns a validation message when Fleet
// would reject the request, in which case nothing is stored.
func (f *fakeFleet) apply(req map[string]any) string {
	if v, ok := req["mdm"].(map[string]any); ok {
		if msg := f.applyDiskEncryption(v); msg != "" {
			return msg
		}
	}

	for _, key := range []string{"name", "description"} {
		if v, ok := req[key]; ok {
			f.state[key] = v
		}
	}

	// host_expiry_settings and webhook_settings are assigned wholesale:
	// `team.Config.WebhookSettings = *payload.WebhookSettings`. A sub-block the
	// request omits is therefore cleared, not preserved.
	if v, ok := req["host_expiry_settings"]; ok {
		f.state["host_expiry_settings"] = v
	}
	if v, ok := req["webhook_settings"].(map[string]any); ok {
		replacement := map[string]any{"host_status_webhook": nil, "failing_policies_webhook": nil, "host_activities_webhook": nil}
		if hs, ok := v["host_status_webhook"].(map[string]any); ok {
			replacement["host_status_webhook"] = withDefaults(hs, map[string]any{
				"enable_host_status_webhook": false,
				"destination_url":            "",
				"host_percentage":            float64(0),
				"days_count":                 float64(0),
			})
		}
		if fp, ok := v["failing_policies_webhook"].(map[string]any); ok {
			replacement["failing_policies_webhook"] = withDefaults(fp, map[string]any{
				"enable_failing_policies_webhook": false,
				"destination_url":                 "",
				"policy_ids":                      nil,
				"host_batch_size":                 float64(0),
			})
		}
		if ha, ok := v["host_activities_webhook"].(map[string]any); ok {
			replacement["host_activities_webhook"] = withDefaults(ha, map[string]any{
				"enable_host_activities_webhook": false,
				"destination_url":                "",
			})
		}
		f.state["webhook_settings"] = replacement
	}

	// mdm, integrations and features merge per sub-key via optjson.
	if v, ok := req["mdm"].(map[string]any); ok {
		mdm := f.state["mdm"].(map[string]any)
		// Disk encryption and the BitLocker PIN were merged by
		// applyDiskEncryption above.
		for _, key := range []string{"enable_recovery_lock_password", "name_template"} {
			if val, ok := v[key]; ok {
				mdm[key] = val
			}
		}
		// Fleet replaces each Apple OS update object wholesale rather than
		// merging its keys: verified on 4.91, where a PATCH that omits
		// deadline_days clears the stored value. That is how a fleet migrates
		// off minimum_version "latest".
		for _, key := range []string{"macos_updates", "ios_updates", "ipados_updates"} {
			if sub, ok := v[key].(map[string]any); ok {
				mdm[key] = withDefaults(sub, appleOSUpdatesZero())
			}
		}
		// windows_updates is replaced wholesale as well: sending only
		// grace_period_days makes Fleet 4.91 answer 422 "deadline_days is
		// required when grace_period_days is provided", so it clearly does not
		// merge the absent key from the stored value. The schema's mutual
		// AlsoRequires stops the provider from sending a half object anyway.
		if sub, ok := v["windows_updates"].(map[string]any); ok {
			mdm["windows_updates"] = withDefaults(sub, map[string]any{
				"deadline_days":     nil,
				"grace_period_days": nil,
			})
		}
		// windows_settings merges per sub-key so that custom_settings, which the
		// provider never sends, survives a PATCH.
		if sub, ok := v["windows_settings"].(map[string]any); ok {
			if val, ok := sub["enable_managed_local_account"]; ok && val != nil {
				mdm["windows_settings"].(map[string]any)["enable_managed_local_account"] = val
			}
		}
	}

	if v, ok := req["integrations"].(map[string]any); ok {
		integrations := f.state["integrations"].(map[string]any)
		if gc, ok := v["google_calendar"]; ok {
			integrations["google_calendar"] = gc
		}
		if ca, ok := v["conditional_access_enabled"]; ok {
			integrations["conditional_access_enabled"] = ca
		}
	}

	// features merges per sub-key: probed on 4.91, a PATCH carrying only
	// enable_software_inventory leaves historical_data and enable_host_users
	// as they were.
	if v, ok := req["features"].(map[string]any); ok {
		if esi, ok := v["enable_software_inventory"]; ok {
			f.state["features"].(map[string]any)["enable_software_inventory"] = esi
		}
		if hd, ok := v["historical_data"].(map[string]any); ok {
			target := f.state["features"].(map[string]any)["historical_data"].(map[string]any)
			for k, val := range hd {
				target[k] = val
			}
		}
	}
	return ""
}

// fakeDiskEncryptionKeys are the four per-platform settings the deprecated
// flat enable_disk_encryption fans out to, as {block, key}.
var fakeDiskEncryptionKeys = [][2]string{
	{"macos_settings", "enable_disk_encryption"},
	{"macos_settings", "enable_escrow_disk_encryption_key"},
	{"windows_settings", "enable_disk_encryption"},
	{"linux_settings", "enable_escrow_disk_encryption_key"},
}

// applyDiskEncryption ports the disk encryption and BitLocker PIN merge from
// Fleet v4.92.1's ModifyTeam (ee/server/service/teams.go). The flat
// enable_disk_encryption is virtual: it is stored as the AND of the four.
func (f *fakeFleet) applyDiskEncryption(req map[string]any) string {
	mdm := f.state["mdm"].(map[string]any)
	stored := func(k [2]string) bool { return mdm[k[0]].(map[string]any)[k[1]].(bool) }
	incoming := func(block, key string) (bool, bool) {
		sub, _ := req[block].(map[string]any)
		val, ok := sub[key].(bool)
		return val, ok
	}

	oldAll := true
	for _, k := range fakeDiskEncryptionKeys {
		oldAll = oldAll && stored(k)
	}
	flat, flatValid := req["enable_disk_encryption"].(bool)
	flatChanged := flatValid && flat != oldAll

	next := make([]bool, len(fakeDiskEncryptionKeys))
	for i, k := range fakeDiskEncryptionKeys {
		old := stored(k)
		inc, incValid := incoming(k[0], k[1])
		incChanged := incValid && inc != old
		switch {
		case incChanged && flatChanged && inc != flat:
			return "mdm.enable_disk_encryption conflicts with per-platform disk encryption settings"
		case incChanged:
			next[i] = inc
		case flatValid && (flatChanged || !incValid):
			next[i] = flat
		case incValid:
			next[i] = inc
		default:
			next[i] = old
		}
	}

	winSettings := mdm["windows_settings"].(map[string]any)
	oldWindows := winSettings["enable_disk_encryption"].(bool)
	pin := winSettings["require_bitlocker_pin"].(bool)
	deprecatedPIN, deprecatedValid := req["windows_require_bitlocker_pin"].(bool)
	canonicalPIN, canonicalValid := incoming("windows_settings", "require_bitlocker_pin")
	switch {
	case deprecatedValid && canonicalValid && deprecatedPIN != canonicalPIN:
		return "mdm.windows_require_bitlocker_pin conflicts with mdm.windows_settings.require_bitlocker_pin"
	case canonicalValid:
		pin = canonicalPIN
	case deprecatedValid:
		pin = deprecatedPIN
	}
	if newWindows := next[2]; pin && !newWindows {
		if oldWindows {
			return "mdm.windows_settings.enable_disk_encryption can't be disabled while a BitLocker PIN is required"
		}
		return "mdm.windows_settings.require_bitlocker_pin requires Windows disk encryption"
	}

	all := true
	for i, k := range fakeDiskEncryptionKeys {
		mdm[k[0]].(map[string]any)[k[1]] = next[i]
		all = all && next[i]
	}
	mdm["enable_disk_encryption"] = all
	winSettings["require_bitlocker_pin"] = pin
	mdm["windows_require_bitlocker_pin"] = pin
	return ""
}

// withDefaults fills in the keys a Go value-struct would have zeroed.
func withDefaults(got, defaults map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range defaults {
		if val, ok := got[k]; ok {
			out[k] = val
		} else {
			out[k] = v
		}
	}
	return out
}

func fakeFleetProviderConfig(serverURL string) string {
	return fmt.Sprintf(`
provider "fleetdm" {
  server_address = %q
  api_key        = "test-token"
}
`, serverURL)
}

// ---------------------------------------------------------------------------
// The opt-in convention
// ---------------------------------------------------------------------------

// TestAccFleetResource_optInBlocksStayNull is the load-bearing test for the
// opt-in convention. The mock reports a concrete value for every attribute in
// every block, exactly as Fleet does. A config that declares none of the blocks
// must still end up with all four null in state: anything else would either
// produce a permanent diff or have Terraform reject the apply for returning a
// value the config never asked for.
func TestAccFleetResource_optInBlocksStayNull(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	config := fakeFleetProviderConfig(server.URL) + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q
}
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("webhook_settings"), knownvalue.Null()),
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("mdm"), knownvalue.Null()),
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("integrations"), knownvalue.Null()),
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("features"), knownvalue.Null()),
				},
			},
			{
				// No permanent diff.
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

// TestAccFleetResource_legacyDiskEncryptionDoesNotClobberSiblings is the
// provider-level counterpart to the wire pins in internal/fleetdm: a config that
// only touches the legacy top-level enable_disk_encryption must not put
// windows_require_bitlocker_pin on the wire. Before the request structs were
// pointerized this body always carried
// `"windows_require_bitlocker_pin":false`, which reset a BitLocker PIN
// requirement an operator had enabled in the Fleet UI.
func TestAccFleetResource_legacyDiskEncryptionDoesNotClobberSiblings(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fakeFleetProviderConfig(server.URL) + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name                   = %q
  enable_disk_encryption = true
}
`, name),
				Check: resource.TestCheckResourceAttr("fleetdm_fleet.test", "enable_disk_encryption", "true"),
			},
		},
	})

	bodies := fake.patchBodies()
	if len(bodies) == 0 {
		t.Fatal("expected at least one PATCH request")
	}
	for _, body := range bodies {
		if !strings.Contains(body, `"enable_disk_encryption":true`) {
			t.Errorf("PATCH body should set enable_disk_encryption: %s", body)
		}
		for _, forbidden := range []string{
			"windows_require_bitlocker_pin",
			"enable_recovery_lock_password",
			"name_template",
			"macos_updates",
			"ios_updates",
			"ipados_updates",
			"windows_updates",
			"windows_settings",
			"webhook_settings",
			"integrations",
			"features",
		} {
			if strings.Contains(body, forbidden) {
				t.Errorf("PATCH body must not mention %q when it is not configured: %s", forbidden, body)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Per-block coverage against the mock
// ---------------------------------------------------------------------------

func TestAccFleetResource_webhookSettingsMock(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	both := provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  webhook_settings = {
    failing_policies_webhook = {
      enable_failing_policies_webhook = true
      destination_url                 = "https://example.com/failing-policies"
      policy_ids                      = [7, 11]
      host_batch_size                 = 50
    }
    host_status_webhook = {
      enable_host_status_webhook = true
      destination_url            = "https://example.com/host-status"
      host_percentage            = 25.5
      days_count                 = 7
    }
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: both,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.failing_policies_webhook.enable_failing_policies_webhook", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.failing_policies_webhook.destination_url", "https://example.com/failing-policies"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.failing_policies_webhook.host_batch_size", "50"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.failing_policies_webhook.policy_ids.#", "2"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.host_status_webhook.enable_host_status_webhook", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.host_status_webhook.host_percentage", "25.5"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.host_status_webhook.days_count", "7"),
				),
			},
			{
				Config:   both,
				PlanOnly: true,
			},
			{
				// Dropping host_status_webhook clears it server-side, which is
				// what declaring the parent block means.
				Config: provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  webhook_settings = {
    failing_policies_webhook = {
      enable_failing_policies_webhook = false
      destination_url                 = ""
    }
  }
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.failing_policies_webhook.enable_failing_policies_webhook", "false"),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "webhook_settings.host_status_webhook.enable_host_status_webhook"),
				),
			},
			{
				// Removing the whole block leaves it null without touching Fleet.
				Config: provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q
}
`, name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("webhook_settings"), knownvalue.Null()),
				},
			},
		},
	})
}

func TestAccFleetResource_mdmBlockMock(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	full := provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name                   = %q
  enable_disk_encryption = true

  mdm = {
    enable_recovery_lock_password = true
    windows_require_bitlocker_pin = true
    name_template                 = "$FLEET_VAR_HOST_HARDWARE_SERIAL"

    macos_updates = {
      minimum_version  = "26.6.1"
      deadline         = "2026-12-01"
      update_new_hosts = true
    }
    ios_updates = {
      minimum_version = "26.6"
      deadline        = "2026-12-02"
    }
    ipados_updates = {
      minimum_version = "26.6"
      deadline        = "2026-12-03"
    }
    windows_updates = {
      deadline_days     = 7
      grace_period_days = 2
    }
  }
}
`, name)

	cleared := provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  mdm = {
    name_template = ""
    macos_updates = {
      minimum_version = ""
      deadline        = ""
    }
    windows_updates = {}
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: full,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "enable_disk_encryption", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.enable_recovery_lock_password", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_require_bitlocker_pin", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.name_template", "$FLEET_VAR_HOST_HARDWARE_SERIAL"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.minimum_version", "26.6.1"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.deadline", "2026-12-01"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.update_new_hosts", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.ios_updates.minimum_version", "26.6"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.ipados_updates.deadline", "2026-12-03"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.deadline_days", "7"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.grace_period_days", "2"),
					// Never declared, so never read back.
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.ios_updates.update_new_hosts"),
				),
			},
			{
				Config:   full,
				PlanOnly: true,
			},
			{
				// The clear path: empty strings for the Apple settings, an
				// empty block for Windows, and an empty name template.
				Config: cleared,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.name_template", ""),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.minimum_version", ""),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.deadline", ""),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.deadline_days"),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.grace_period_days"),
					fake.checkWindowsUpdates(nil, nil),
					// Dropped from the config, so dropped from state.
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.ios_updates.minimum_version"),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.enable_recovery_lock_password"),
				),
			},
			{
				Config:   cleared,
				PlanOnly: true,
			},
			{
				// Re-enabled outside Terraform: the empty block is drift.
				PreConfig:          func() { fake.setWindowsUpdates(3, 2) },
				Config:             cleared,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				// Zero is a real deadline, kept distinct from the clear.
				Config: provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  mdm = {
    windows_updates = {
      deadline_days     = 0
      grace_period_days = 0
    }
  }
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.deadline_days", "0"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.grace_period_days", "0"),
					fake.checkWindowsUpdates(new(int64(0)), new(int64(0))),
				),
			},
		},
	})
}

// setWindowsUpdates stands in for a change made in the Fleet UI.
func (f *fakeFleet) setWindowsUpdates(deadline, grace int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state["mdm"].(map[string]any)["windows_updates"] = map[string]any{
		"deadline_days":     float64(deadline),
		"grace_period_days": float64(grace),
	}
}

// checkWindowsUpdates asserts what the fake stored, nil meaning JSON null.
func (f *fakeFleet) checkWindowsUpdates(deadline, grace *int64) resource.TestCheckFunc {
	return func(*terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		got := f.state["mdm"].(map[string]any)["windows_updates"].(map[string]any)
		for key, want := range map[string]*int64{"deadline_days": deadline, "grace_period_days": grace} {
			v := got[key]
			switch {
			case want == nil && v != nil:
				return fmt.Errorf("windows_updates.%s = %v in Fleet, want null", key, v)
			case want != nil && v != float64(*want):
				return fmt.Errorf("windows_updates.%s = %v in Fleet, want %d", key, v, *want)
			}
		}
		return nil
	}
}

func TestAccFleetResource_integrationsMock(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	config := provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  integrations = {
    conditional_access_enabled = true
    google_calendar = {
      enable_calendar_events = true
      webhook_url            = "https://example.com/calendar"
    }
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "integrations.conditional_access_enabled", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "integrations.google_calendar.enable_calendar_events", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "integrations.google_calendar.webhook_url", "https://example.com/calendar"),
				),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
			{
				Config: provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  integrations = {
    conditional_access_enabled = false
  }
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "integrations.conditional_access_enabled", "false"),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "integrations.google_calendar.enable_calendar_events"),
				),
			},
		},
	})

	// Jira and Zendesk are deliberately unmodelled; the provider must never
	// mention them, since Fleet would otherwise reject or replace them.
	for _, body := range fake.patchBodies() {
		for _, forbidden := range []string{"jira", "zendesk"} {
			if strings.Contains(body, forbidden) {
				t.Errorf("PATCH body must not mention %q: %s", forbidden, body)
			}
		}
	}
}

func TestAccFleetResource_featuresMock(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	config := provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  features = {
    historical_data = {
      vulnerabilities = false
    }
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "features.historical_data.vulnerabilities", "false"),
					// uptime was never declared, so it stays out of state even
					// though Fleet reports it as true.
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "features.historical_data.uptime"),
				),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
			{
				Config: provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  features = {
    historical_data = {
      uptime          = false
      vulnerabilities = true
    }
  }
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "features.historical_data.uptime", "false"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "features.historical_data.vulnerabilities", "true"),
				),
			},
		},
	})

	// enable_host_users and enable_software_inventory are read-only on this
	// endpoint; sending them would be silently ignored, which is worse than not
	// offering them at all.
	for _, body := range fake.patchBodies() {
		for _, forbidden := range []string{"enable_host_users", "enable_software_inventory", "additional_queries"} {
			if strings.Contains(body, forbidden) {
				t.Errorf("PATCH body must not mention %q: %s", forbidden, body)
			}
		}
	}
}

// TestAccFleetResource_moveStateWithNewBlocks covers the fleetdm_team ->
// fleetdm_fleet move now that the shared schema carries four nested blocks and
// a set. The blocks are null in the source state, so the mover has to round-trip
// null objects without the framework complaining about unassigned values.
func TestAccFleetResource_moveStateWithNewBlocks(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_8_0),
		},
		Steps: []resource.TestStep{
			{
				Config: provider + fmt.Sprintf(`
resource "fleetdm_team" "test" {
  name = %q
}
`, name),
			},
			{
				Config: provider + fmt.Sprintf(`
moved {
  from = fleetdm_team.test
  to   = fleetdm_fleet.test
}

resource "fleetdm_fleet" "test" {
  name = %q
}
`, name),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("webhook_settings"), knownvalue.Null()),
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("mdm"), knownvalue.Null()),
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("integrations"), knownvalue.Null()),
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("features"), knownvalue.Null()),
				},
			},
		},
	})
}

// TestAccFleetResource_moveStateWithPopulatedBlocks is the harder move: the
// source state has every block populated, including the policy_ids set, so the
// mover must carry nested objects and collections across rather than just nulls.
func TestAccFleetResource_moveStateWithPopulatedBlocks(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	blocks := `
  webhook_settings = {
    failing_policies_webhook = {
      enable_failing_policies_webhook = true
      destination_url                 = "https://example.com/failing-policies"
      policy_ids                      = [3, 9]
    }
  }

  mdm = {
    windows_require_bitlocker_pin = true
    windows_settings = {
      enable_disk_encryption = true
    }
    windows_updates = {
      deadline_days     = 5
      grace_period_days = 1
    }
  }

  integrations = {
    conditional_access_enabled = false
  }

  features = {
    historical_data = {
      uptime = false
    }
  }
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_8_0),
		},
		Steps: []resource.TestStep{
			{
				Config: provider + fmt.Sprintf(`
resource "fleetdm_team" "test" {
  name = %q
%s
}
`, name, blocks),
			},
			{
				Config: provider + fmt.Sprintf(`
moved {
  from = fleetdm_team.test
  to   = fleetdm_fleet.test
}

resource "fleetdm_fleet" "test" {
  name = %q
%s
}
`, name, blocks),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.failing_policies_webhook.policy_ids.#", "2"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_require_bitlocker_pin", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.deadline_days", "5"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.grace_period_days", "1"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "integrations.conditional_access_enabled", "false"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "features.historical_data.uptime", "false"),
				),
			},
		},
	})
}

// TestAccFleetResource_settingsValidators checks that the constraints Fleet
// enforces at apply time are caught at plan time instead, so a practitioner sees
// the problem before a partially-applied change. Every message below was
// reproduced as a 422 from a live Fleet v4.90.0 first.
func TestAccFleetResource_settingsValidators(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	provider := fakeFleetProviderConfig(server.URL)

	tests := []struct {
		name        string
		block       string
		expectError string
	}{
		{
			name: "windows_updates deadline_days without grace_period_days",
			block: `
  mdm = {
    windows_updates = { deadline_days = 7 }
  }`,
			expectError: `Invalid Attribute Combination`,
		},
		{
			name: "windows_updates grace_period_days without deadline_days",
			block: `
  mdm = {
    windows_updates = { grace_period_days = 2 }
  }`,
			expectError: `Invalid Attribute Combination`,
		},
		{
			name: "windows_updates deadline_days above 30",
			block: `
  mdm = {
    windows_updates = { deadline_days = 31, grace_period_days = 2 }
  }`,
			expectError: `Invalid Attribute Value`,
		},
		{
			name: "windows_updates grace_period_days above 7",
			block: `
  mdm = {
    windows_updates = { deadline_days = 7, grace_period_days = 8 }
  }`,
			expectError: `Invalid Attribute Value`,
		},
		{
			// minimum_version no longer declares AlsoRequires(deadline): that
			// made minimum_version = "latest" impossible to express. The
			// requirement is now enforced by the block-level validator, which
			// reports it as a missing value on `deadline`.
			name: "macos_updates minimum_version without deadline",
			block: `
  mdm = {
    macos_updates = { minimum_version = "26.6.1" }
  }`,
			expectError: `Missing required value`,
		},
		{
			name: "ios_updates deadline without minimum_version",
			block: `
  mdm = {
    ios_updates = { deadline = "2026-12-01" }
  }`,
			expectError: `Invalid Attribute Combination`,
		},
		{
			name: "macos_updates deadline in the wrong date format",
			block: `
  mdm = {
    macos_updates = { minimum_version = "26.6.1", deadline = "01/12/2026" }
  }`,
			expectError: `must\s+be\s+a\s+date\s+in\s+YYYY-MM-DD\s+form`,
		},
		{
			name: "ipados_updates deadline as a timestamp",
			block: `
  mdm = {
    ipados_updates = { minimum_version = "26.6", deadline = "2026-12-01T00:00:00Z" }
  }`,
			expectError: `must\s+be\s+a\s+date\s+in\s+YYYY-MM-DD\s+form`,
		},
		{
			name: "failing policies destination_url is relative",
			block: `
  webhook_settings = {
    failing_policies_webhook = {
      enable_failing_policies_webhook = true
      destination_url                 = "/fleet/failing-policies"
    }
  }`,
			expectError: `must\s+be\s+an\s+absolute`,
		},
		{
			name: "host status destination_url has a non-http scheme",
			block: `
  webhook_settings = {
    host_status_webhook = {
      enable_host_status_webhook = true
      destination_url            = "ftp://example.com/host-status"
    }
  }`,
			expectError: `must\s+be\s+an\s+absolute`,
		},
		{
			name: "google_calendar webhook_url is not a URL",
			block: `
  integrations = {
    google_calendar = {
      enable_calendar_events = true
      webhook_url            = "example.com/calendar"
    }
  }`,
			expectError: `must\s+be\s+an\s+absolute`,
		},
		{
			name: "google_calendar enable_calendar_events without webhook_url",
			block: `
  integrations = {
    google_calendar = { enable_calendar_events = false }
  }`,
			expectError: `Invalid Attribute Combination`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q
%s
}
`, name, tt.block),
						ExpectError: regexp.MustCompile(tt.expectError),
					},
				},
			})
		})
	}
}

// ---------------------------------------------------------------------------
// Live Fleet
// ---------------------------------------------------------------------------

// TestAccFleetResource_settingsLive exercises the blocks a live Fleet accepts in
// dev mode. Deliberately excluded, because Fleet rejects them without
// infrastructure a test rig does not have:
//
//   - mdm.enable_recovery_lock_password: needs MDM turned on.
//   - integrations.google_calendar with events enabled, and
//     integrations.conditional_access_enabled = true: need matching global
//     integrations.
//   - mdm.macos_updates/ios_updates/ipados_updates minimum_version: validated
//     against Apple's live Software Lookup Service with an exact version match,
//     so any value hard-coded here would rot as Apple rotates its published
//     versions.
//
// All of those are covered against the mock above.
func TestAccFleetResource_settingsLive(t *testing.T) {
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	withSettings := providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  webhook_settings = {
    failing_policies_webhook = {
      enable_failing_policies_webhook = true
      destination_url                 = "https://example.com/failing-policies"
      host_batch_size                 = 25
    }
    host_status_webhook = {
      enable_host_status_webhook = true
      destination_url            = "https://example.com/host-status"
      host_percentage            = 10
      days_count                 = 3
    }
  }

  mdm = {
    # Fleet 4.92 rejects a BitLocker PIN unless Windows disk encryption is on.
    windows_settings = {
      enable_disk_encryption = true
    }
    windows_require_bitlocker_pin = true
    name_template                 = "tf-acc-$FLEET_VAR_HOST_HARDWARE_SERIAL"
    windows_updates = {
      deadline_days     = 7
      grace_period_days = 2
    }
  }

  integrations = {
    conditional_access_enabled = false
  }

  features = {
    historical_data = {
      vulnerabilities = false
    }
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: withSettings,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.failing_policies_webhook.enable_failing_policies_webhook", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.failing_policies_webhook.host_batch_size", "25"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.host_status_webhook.host_percentage", "10"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.host_status_webhook.days_count", "3"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_settings.enable_disk_encryption", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_require_bitlocker_pin", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.name_template", "tf-acc-$FLEET_VAR_HOST_HARDWARE_SERIAL"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.deadline_days", "7"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.grace_period_days", "2"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "integrations.conditional_access_enabled", "false"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "features.historical_data.vulnerabilities", "false"),
				),
			},
			{
				Config:   withSettings,
				PlanOnly: true,
			},
			{
				// Update and clear paths.
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  webhook_settings = {
    failing_policies_webhook = {
      enable_failing_policies_webhook = false
      destination_url                 = ""
    }
  }

  mdm = {
    windows_require_bitlocker_pin = false
    name_template                 = ""
    windows_updates               = {}
  }

  features = {
    historical_data = {
      vulnerabilities = true
    }
  }
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.failing_policies_webhook.enable_failing_policies_webhook", "false"),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "webhook_settings.host_status_webhook.enable_host_status_webhook"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_require_bitlocker_pin", "false"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.name_template", ""),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.deadline_days"),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.grace_period_days"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "features.historical_data.vulnerabilities", "true"),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "integrations.conditional_access_enabled"),
				),
			},
			{
				// Import cannot recover which opt-in blocks the practitioner
				// declared -- that information only exists in the config -- so
				// an imported fleet starts with all four null and the following
				// plan shows whatever the config asks Fleet to write. The
				// alternative would be importing every block fully populated,
				// which would hand the practitioner a diff against settings
				// they never intended to manage.
				ResourceName:            "fleetdm_fleet.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"webhook_settings", "mdm", "integrations", "features"},
			},
		},
	})
}

// TestAccFleetResource_windowsUpdatesToCustomProfileLive moves a fleet from the
// built-in Windows update enforcement to a custom Update CSP profile in one
// apply. Fleet rejects that profile while the built-in setting is configured,
// so this only passes if the empty block really clears it.
func TestAccFleetResource_windowsUpdatesToCustomProfileLive(t *testing.T) {
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	config := func(windowsUpdates, profile string) string {
		return providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q
  mdm = {
    windows_updates = %s
  }
}
%s`, name, windowsUpdates, profile)
	}
	profile := `
resource "fleetdm_configuration_profile" "updates" {
  name    = "tf-acc-windows-updates"
  team_id = fleetdm_fleet.test.id
  profile_content = <<-EOT
    <Replace>
      <Item>
        <Meta><Format xmlns="syncml:metinf">int</Format></Meta>
        <Target><LocURI>./Device/Vendor/MSFT/Policy/Config/Update/AllowMUUpdateService</LocURI></Target>
        <Data>1</Data>
      </Item>
    </Replace>
  EOT
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(`{ deadline_days = 3, grace_period_days = 2 }`, ""),
				Check:  resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.deadline_days", "3"),
			},
			{
				Config: config(`{}`, profile),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.deadline_days"),
					resource.TestCheckResourceAttrSet("fleetdm_configuration_profile.updates", "profile_uuid"),
				),
			},
			{Config: config(`{}`, profile), PlanOnly: true},
		},
	})
}

// TestAccFleetResource_upgradeFromPreBlockConfigLive proves no state migration
// is needed: a fleet created by a config that predates these attributes gains
// them in place, with no replacement and no migration step.
func TestAccFleetResource_upgradeFromPreBlockConfigLive(t *testing.T) {
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// The pre-4.87 shape of this resource.
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name                   = %q
  description            = "Created before the settings blocks existed"
  host_expiry_enabled    = true
  host_expiry_window     = 30
  enable_disk_encryption = false
}
`, name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("webhook_settings"), knownvalue.Null()),
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("mdm"), knownvalue.Null()),
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("integrations"), knownvalue.Null()),
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("features"), knownvalue.Null()),
				},
			},
			{
				// Adding a block must be an in-place update, not a replacement.
				Config: providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name                   = %q
  description            = "Created before the settings blocks existed"
  host_expiry_enabled    = true
  host_expiry_window     = 30
  enable_disk_encryption = false

  mdm = {
    windows_updates = {
      deadline_days     = 14
      grace_period_days = 3
    }
  }
}
`, name),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("fleetdm_fleet.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "host_expiry_window", "30"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.deadline_days", "14"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_updates.grace_period_days", "3"),
				),
			},
		},
	})
}

// ---------------------------------------------------------------------------
// Fleet 4.91 additions
// ---------------------------------------------------------------------------

// TestAccFleetResource_hostActivitiesWebhookMock covers the per-fleet activities
// webhook added in Fleet 4.91, including the explicit-null read that Fleet
// reports for an unconfigured webhook.
func TestAccFleetResource_hostActivitiesWebhookMock(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	configured := provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  webhook_settings = {
    host_activities_webhook = {
      enable_host_activities_webhook = true
      destination_url                = "https://example.com/activities"
    }
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: configured,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.host_activities_webhook.enable_host_activities_webhook", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.host_activities_webhook.destination_url", "https://example.com/activities"),
				),
			},
			{
				Config:   configured,
				PlanOnly: true,
			},
			{
				// Removing the whole block leaves it null without touching Fleet.
				Config: provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q
}
`, name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("fleetdm_fleet.test", tfjsonpath.New("webhook_settings"), knownvalue.Null()),
				},
			},
		},
	})
}

// TestAccFleetResource_appleUpdatesLatestMock covers minimum_version "latest"
// with deadline_days, and the migration back to an exact version. The provider
// must leave deadline_days off the wire in the second case: Fleet rejects it
// alongside an exact version, and omitting it is what clears the stored value.
func TestAccFleetResource_appleUpdatesLatestMock(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	latest := provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  mdm = {
    macos_updates = {
      minimum_version = "latest"
      deadline_days   = 7
    }
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: latest,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.minimum_version", "latest"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.deadline_days", "7"),
				),
			},
			{
				Config:   latest,
				PlanOnly: true,
			},
			{
				// Migrating off "latest": deadline_days must not be sent.
				Config: provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  mdm = {
    macos_updates = {
      minimum_version = "26.6.1"
      deadline        = "2027-01-01"
    }
  }
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.minimum_version", "26.6.1"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.deadline", "2027-01-01"),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.deadline_days"),
					func(*terraform.State) error {
						for _, body := range fake.patchBodies() {
							if strings.Contains(body, `"minimum_version":"26.6.1"`) && strings.Contains(body, "deadline_days") {
								return fmt.Errorf("deadline_days must not be sent with an exact minimum_version: %s", body)
							}
						}
						return nil
					},
				),
			},
		},
	})
}

// ---------------------------------------------------------------------------
// Fleet 4.92 per-platform disk encryption
// ---------------------------------------------------------------------------

func TestBuildMDMSettings_PerPlatformDiskEncryption(t *testing.T) {
	tests := []struct {
		name string
		flat types.Bool
		mdm  *fleetMDMModel
		want string
	}{
		{
			name: "nothing configured sends no mdm object",
			flat: types.BoolNull(),
			want: `null`,
		},
		{
			name: "flat only",
			flat: types.BoolValue(false),
			want: `{"enable_disk_encryption":false}`,
		},
		{
			name: "declared blocks with unset attributes send empty objects",
			flat: types.BoolNull(),
			mdm: &fleetMDMModel{
				MacOSSettings:   &fleetMacOSSettingsModel{},
				WindowsSettings: &fleetWindowsSettingsModel{},
				LinuxSettings:   &fleetLinuxSettingsModel{},
			},
			want: `{"macos_settings":{},"windows_settings":{},"linux_settings":{}}`,
		},
		{
			name: "mixed per-platform values, false included",
			flat: types.BoolNull(),
			mdm: &fleetMDMModel{
				MacOSSettings: &fleetMacOSSettingsModel{
					EnableDiskEncryption:          types.BoolValue(true),
					EnableEscrowDiskEncryptionKey: types.BoolNull(),
				},
				WindowsSettings: &fleetWindowsSettingsModel{
					EnableDiskEncryption: types.BoolValue(false),
					RequireBitlockerPIN:  types.BoolValue(false),
				},
				LinuxSettings: &fleetLinuxSettingsModel{
					EnableEscrowDiskEncryptionKey: types.BoolValue(true),
				},
			},
			want: `{"macos_settings":{"enable_disk_encryption":true},` +
				`"windows_settings":{"enable_disk_encryption":false,"require_bitlocker_pin":false},` +
				`"linux_settings":{"enable_escrow_disk_encryption_key":true}}`,
		},
		{
			name: "unknown values are not sent",
			flat: types.BoolUnknown(),
			mdm: &fleetMDMModel{
				MacOSSettings: &fleetMacOSSettingsModel{EnableEscrowDiskEncryptionKey: types.BoolUnknown()},
			},
			want: `{"macos_settings":{}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(buildMDMSettings(tt.flat, tt.mdm))
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("mdm payload mismatch\n got: %s\nwant: %s", got, tt.want)
			}
		})
	}
}

func TestRefreshMDM_PerPlatformDiskEncryption(t *testing.T) {
	boolPtr := func(b bool) *bool { return &b }

	t.Run("declared attributes take the echoed values", func(t *testing.T) {
		m := &fleetMDMModel{
			MacOSSettings: &fleetMacOSSettingsModel{
				EnableDiskEncryption:          types.BoolValue(false),
				EnableEscrowDiskEncryptionKey: types.BoolNull(),
			},
			WindowsSettings: &fleetWindowsSettingsModel{
				EnableDiskEncryption: types.BoolValue(false),
				RequireBitlockerPIN:  types.BoolValue(false),
			},
			LinuxSettings: &fleetLinuxSettingsModel{EnableEscrowDiskEncryptionKey: types.BoolValue(false)},
		}
		refreshMDM(m, &fleetdm.TeamMDMSettings{
			MacOSSettings: &fleetdm.MacOSMDMSettings{
				EnableDiskEncryption:          boolPtr(true),
				EnableEscrowDiskEncryptionKey: boolPtr(true),
			},
			WindowsSettings: &fleetdm.WindowsMDMSettings{
				EnableDiskEncryption: boolPtr(true),
				RequireBitlockerPIN:  boolPtr(true),
			},
			LinuxSettings: &fleetdm.LinuxMDMSettings{EnableEscrowDiskEncryptionKey: boolPtr(true)},
		})
		if !m.MacOSSettings.EnableDiskEncryption.ValueBool() ||
			!m.WindowsSettings.EnableDiskEncryption.ValueBool() ||
			!m.WindowsSettings.RequireBitlockerPIN.ValueBool() ||
			!m.LinuxSettings.EnableEscrowDiskEncryptionKey.ValueBool() {
			t.Errorf("declared attributes should read back true, got %+v %+v %+v", *m.MacOSSettings, *m.WindowsSettings, *m.LinuxSettings)
		}
		if !m.MacOSSettings.EnableEscrowDiskEncryptionKey.IsNull() {
			t.Errorf("an undeclared attribute must stay null, got %s", m.MacOSSettings.EnableEscrowDiskEncryptionKey)
		}
	})

	t.Run("undeclared blocks stay nil", func(t *testing.T) {
		m := &fleetMDMModel{}
		refreshMDM(m, &fleetdm.TeamMDMSettings{
			MacOSSettings: &fleetdm.MacOSMDMSettings{EnableDiskEncryption: boolPtr(true)},
			LinuxSettings: &fleetdm.LinuxMDMSettings{EnableEscrowDiskEncryptionKey: boolPtr(true)},
		})
		if m.MacOSSettings != nil || m.WindowsSettings != nil || m.LinuxSettings != nil {
			t.Errorf("undeclared blocks must not be populated: %+v", m)
		}
	})

	t.Run("apple_settings is the fallback spelling", func(t *testing.T) {
		m := &fleetMDMModel{MacOSSettings: &fleetMacOSSettingsModel{EnableDiskEncryption: types.BoolValue(false)}}
		refreshMDM(m, &fleetdm.TeamMDMSettings{
			AppleSettings: &fleetdm.MacOSMDMSettings{EnableDiskEncryption: boolPtr(true)},
		})
		if m.MacOSSettings == nil || !m.MacOSSettings.EnableDiskEncryption.ValueBool() {
			t.Errorf("expected macos_settings to be read from apple_settings, got %+v", m.MacOSSettings)
		}
	})

	// A pre-4.92 Fleet ignores the keys: macos_settings and linux_settings are
	// missing or lack them. That must not read back as applied.
	t.Run("keys an older Fleet does not echo are cleared", func(t *testing.T) {
		m := &fleetMDMModel{
			MacOSSettings:   &fleetMacOSSettingsModel{EnableDiskEncryption: types.BoolValue(true)},
			WindowsSettings: &fleetWindowsSettingsModel{EnableDiskEncryption: types.BoolValue(true)},
			LinuxSettings:   &fleetLinuxSettingsModel{EnableEscrowDiskEncryptionKey: types.BoolValue(true)},
		}
		refreshMDM(m, &fleetdm.TeamMDMSettings{
			MacOSSettings:   &fleetdm.MacOSMDMSettings{},
			WindowsSettings: &fleetdm.WindowsMDMSettings{EnableManagedLocalAccount: boolPtr(false)},
		})
		if m.MacOSSettings == nil || !m.MacOSSettings.EnableDiskEncryption.IsNull() {
			t.Errorf("macos enable_disk_encryption should be cleared, got %+v", m.MacOSSettings)
		}
		if m.WindowsSettings == nil || !m.WindowsSettings.EnableDiskEncryption.IsNull() {
			t.Errorf("windows enable_disk_encryption should be cleared, got %+v", m.WindowsSettings)
		}
		if m.LinuxSettings != nil {
			t.Errorf("linux_settings should be dropped when Fleet does not report it, got %+v", m.LinuxSettings)
		}
	})
}

// TestAccFleetResource_flatDiskEncryptionNotSentWhenUnset is the regression
// test for the flat attribute's old default: every apply sent
// enable_disk_encryption:false, which on Fleet 4.92 zeroes all four
// per-platform settings, including ones an operator enabled in the UI.
func TestAccFleetResource_flatDiskEncryptionNotSentWhenUnset(t *testing.T) {
	fake := newFakeFleet()
	// macOS encryption enabled outside Terraform: the flat value reads false.
	fake.state["mdm"].(map[string]any)["macos_settings"].(map[string]any)["enable_disk_encryption"] = true
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	cfg := func(description string) string {
		return provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name        = %q
  description = %q
}
`, name, description)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("first"),
				Check:  resource.TestCheckResourceAttr("fleetdm_fleet.test", "enable_disk_encryption", "false"),
			},
			{
				// An unrelated update is where the old default clobbered.
				Config: cfg("second"),
				Check:  resource.TestCheckResourceAttr("fleetdm_fleet.test", "enable_disk_encryption", "false"),
			},
			{
				Config:   cfg("second"),
				PlanOnly: true,
			},
		},
	})

	bodies := fake.patchBodies()
	if len(bodies) < 2 {
		t.Fatalf("expected a PATCH for create and for update, got %d", len(bodies))
	}
	for _, body := range bodies {
		if strings.Contains(body, "enable_disk_encryption") || strings.Contains(body, `"mdm"`) {
			t.Errorf("PATCH body must not carry disk encryption when it is not configured: %s", body)
		}
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if !fake.state["mdm"].(map[string]any)["macos_settings"].(map[string]any)["enable_disk_encryption"].(bool) {
		t.Error("macOS disk encryption enabled outside Terraform was cleared")
	}
}

// TestAccFleetResource_perPlatformDiskEncryptionMock round-trips a mixed
// per-platform config, then flips it so the AND the flat attribute reports
// goes from false to true. The flip is what an UseStateForUnknown plan
// modifier on the flat attribute would turn into an inconsistent-result error.
func TestAccFleetResource_perPlatformDiskEncryptionMock(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	cfg := func(windows bool) string {
		return provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  mdm = {
    macos_settings = {
      enable_disk_encryption            = true
      enable_escrow_disk_encryption_key = true
    }
    windows_settings = {
      enable_disk_encryption = %t
    }
    linux_settings = {
      enable_escrow_disk_encryption_key = true
    }
  }
}
`, name, windows)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_settings.enable_disk_encryption", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_settings.enable_escrow_disk_encryption_key", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_settings.enable_disk_encryption", "false"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.linux_settings.enable_escrow_disk_encryption_key", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "enable_disk_encryption", "false"),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.windows_settings.require_bitlocker_pin"),
				),
			},
			{
				Config:   cfg(false),
				PlanOnly: true,
			},
			{
				Config: cfg(true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_settings.enable_disk_encryption", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "enable_disk_encryption", "true"),
				),
			},
			{
				Config:   cfg(true),
				PlanOnly: true,
			},
		},
	})

	for _, body := range fake.patchBodies() {
		if strings.Contains(body, `"mdm":{"enable_disk_encryption"`) || strings.Contains(body, "custom_settings") {
			t.Errorf("per-platform config must not send the flat key or profiles: %s", body)
		}
	}
}

// TestAccFleetResource_bitlockerPINCanonicalKeyMock covers the canonical
// windows_settings.require_bitlocker_pin. Fleet refuses the PIN without
// Windows disk encryption, so the two are set together.
func TestAccFleetResource_bitlockerPINCanonicalKeyMock(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	config := fakeFleetProviderConfig(server.URL) + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  mdm = {
    windows_settings = {
      enable_disk_encryption = true
      require_bitlocker_pin  = true
    }
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_settings.require_bitlocker_pin", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_settings.enable_disk_encryption", "true"),
					resource.TestCheckNoResourceAttr("fleetdm_fleet.test", "mdm.windows_require_bitlocker_pin"),
				),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})

	for _, body := range fake.patchBodies() {
		if strings.Contains(body, "windows_require_bitlocker_pin") {
			t.Errorf("the deprecated key must not be sent when only the canonical one is configured: %s", body)
		}
	}
}

// TestAccFleetResource_diskEncryptionConflicts pins the plan-time refusals.
// Fleet answers the flat/per-platform mix with a 400 when the values disagree
// and silently prefers one side otherwise, so the provider refuses it outright.
func TestAccFleetResource_diskEncryptionConflicts(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	provider := fakeFleetProviderConfig(server.URL)

	tests := []struct {
		name  string
		attrs string
	}{
		{
			name: "flat with macos enable_disk_encryption",
			attrs: `
  enable_disk_encryption = true
  mdm = {
    macos_settings = { enable_disk_encryption = true }
  }`,
		},
		{
			name: "flat with macos escrow",
			attrs: `
  enable_disk_encryption = false
  mdm = {
    macos_settings = { enable_escrow_disk_encryption_key = true }
  }`,
		},
		{
			name: "flat with windows enable_disk_encryption",
			attrs: `
  enable_disk_encryption = true
  mdm = {
    windows_settings = { enable_disk_encryption = false }
  }`,
		},
		{
			name: "flat with linux escrow",
			attrs: `
  enable_disk_encryption = true
  mdm = {
    linux_settings = { enable_escrow_disk_encryption_key = true }
  }`,
		},
		{
			name: "deprecated and canonical BitLocker PIN",
			attrs: `
  mdm = {
    windows_require_bitlocker_pin = true
    windows_settings = {
      enable_disk_encryption = true
      require_bitlocker_pin  = true
    }
  }`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q
%s
}
`, name, tt.attrs),
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(`(?s)Invalid\s+Attribute\s+Combination.*cannot\s+be\s+specified`),
					},
				},
			})
		})
	}

	if bodies := fake.patchBodies(); len(bodies) != 0 {
		t.Errorf("a refused combination must never reach Fleet, got %v", bodies)
	}
}

// TestAccFleetResource_windowsSettingsMock covers mdm.windows_settings'
// managed local account toggle. Configuration profiles must never be sent
// through the block.
func TestAccFleetResource_windowsSettingsMock(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	configured := provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  mdm = {
    windows_settings = {
      enable_managed_local_account = true
    }
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: configured,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_settings.enable_managed_local_account", "true"),
					func(*terraform.State) error {
						for _, body := range fake.patchBodies() {
							if strings.Contains(body, "custom_settings") {
								return fmt.Errorf("windows_settings must not carry custom_settings: %s", body)
							}
						}
						return nil
					},
				),
			},
			{
				Config:   configured,
				PlanOnly: true,
			},
		},
	})
}

// TestAccFleetResource_enableSoftwareInventoryMock covers the per-fleet software
// inventory toggle, which Fleet 4.91 added to the fleet PATCH endpoint inside
// the existing features object.
func TestAccFleetResource_enableSoftwareInventoryMock(t *testing.T) {
	fake := newFakeFleet()
	server := fake.start(t)
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	provider := fakeFleetProviderConfig(server.URL)

	configured := provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  features = {
    enable_software_inventory = false
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: configured,
				Check: resource.TestCheckResourceAttr(
					"fleetdm_fleet.test", "features.enable_software_inventory", "false"),
			},
			{
				Config:   configured,
				PlanOnly: true,
			},
			{
				// Omitting the attribute inside a declared block leaves the
				// stored value alone rather than writing a zero value.
				Config: provider + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  features = {
    historical_data = {
      uptime          = true
      vulnerabilities = true
    }
  }
}
`, name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("fleetdm_fleet.test",
						tfjsonpath.New("features").AtMapKey("enable_software_inventory"), knownvalue.Null()),
				},
			},
		},
	})
}

// TestAccFleetResource_appleUpdatesLatestValidators pins the plan-time rules
// that mirror Fleet 4.91's 422s. Before this, minimum_version declared
// AlsoRequires(deadline), which made "latest" impossible to express: Terraform
// demanded a deadline that Fleet then rejected for being set at all.
func TestAccFleetResource_appleUpdatesLatestValidators(t *testing.T) {
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	cfg := func(body string) string {
		return fakeFleetProviderConfig("http://127.0.0.1:1") + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q

  mdm = {
    macos_updates = {
%s
    }
  }
}
`, name, body)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(`      minimum_version = "latest"
      deadline        = "2027-01-01"
      deadline_days   = 7`),
				ExpectError: regexp.MustCompile(`(?s)deadline\s+cannot\s+be\s+set\s+when\s+minimum_version`),
			},
			{
				Config:      cfg(`      minimum_version = "latest"`),
				ExpectError: regexp.MustCompile(`(?s)deadline_days\s+is\s+required\s+when\s+minimum_version`),
			},
			{
				Config: cfg(`      minimum_version = "latest"
      deadline_days   = 0`),
				ExpectError: regexp.MustCompile(`(?s)at\s+least\s+1`),
			},
			{
				Config: cfg(`      minimum_version = "26.6.1"
      deadline        = "2027-01-01"
      deadline_days   = 7`),
				ExpectError: regexp.MustCompile(`(?s)deadline_days\s+can\s+only\s+be\s+set\s+when\s+minimum_version`),
			},
			{
				Config:      cfg(`      minimum_version = "26.6.1"`),
				ExpectError: regexp.MustCompile(`(?s)deadline\s+is\s+required\s+when\s+minimum_version`),
			},
			{
				// Fleet treats key presence separately from value: it rejects
				// minimum_version "" with deadline absent, while accepting both
				// as "" together to clear the requirement.
				Config:      cfg(`      minimum_version = ""`),
				ExpectError: regexp.MustCompile(`(?s)deadline\s+is\s+required\s+when\s+minimum_version\s+is\s+set`),
			},
		},
	})
}

// TestAccFleetResource_nameLengthValidator pins the 255-character cap Fleet
// enforces on a fleet name (422 "may not exceed 255 characters").
func TestAccFleetResource_nameLengthValidator(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fakeFleetProviderConfig("http://127.0.0.1:1") + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %q
}
`, strings.Repeat("n", 256)),
				ExpectError: regexp.MustCompile(`(?s)at\s+most\s+255`),
			},
		},
	})
}

// TestAccFleetResource_fleet491SettingsLive round-trips the three fleet fields
// Fleet 4.91 added against a live server. The mock tests cannot catch a field
// the server accepts but does not persist: fakeFleet stores whatever it is
// handed, so a value Fleet quietly ignored would still read back correctly
// there and only fail against the real API with "Provider produced
// inconsistent result after apply".
func TestAccFleetResource_fleet491SettingsLive(t *testing.T) {
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	cfg := func(softwareInventory bool, managedLocalAccount bool, webhookURL string) string {
		return providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %[1]q

  features = {
    enable_software_inventory = %[2]t
  }

  mdm = {
    windows_settings = {
      enable_managed_local_account = %[3]t
    }
  }

  webhook_settings = {
    host_activities_webhook = {
      enable_host_activities_webhook = true
      destination_url                = %[4]q
    }
  }
}
`, name, softwareInventory, managedLocalAccount, webhookURL)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(false, true, "https://example.com/activities"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "features.enable_software_inventory", "false"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_settings.enable_managed_local_account", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.host_activities_webhook.enable_host_activities_webhook", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.host_activities_webhook.destination_url", "https://example.com/activities"),
				),
			},
			{
				Config:   cfg(false, true, "https://example.com/activities"),
				PlanOnly: true,
			},
			{
				// Flip every one of them, so a field the server accepts but
				// never actually stores shows up as an inconsistent result.
				Config: cfg(true, false, "https://example.com/activities-2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "features.enable_software_inventory", "true"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.windows_settings.enable_managed_local_account", "false"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "webhook_settings.host_activities_webhook.destination_url", "https://example.com/activities-2"),
				),
			},
			{
				Config:   cfg(true, false, "https://example.com/activities-2"),
				PlanOnly: true,
			},
		},
	})
}

// TestAccFleetResource_appleUpdatesLatestLive round-trips minimum_version
// "latest" against a live server, including the migration back to an exact
// version, which is the case that depends on Fleet replacing the whole updates
// object rather than merging deadline_days from the stored value.
func TestAccFleetResource_appleUpdatesLatestLive(t *testing.T) {
	name := "tf-acc-test-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)

	latest := providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %[1]q

  mdm = {
    macos_updates = {
      minimum_version = "latest"
      deadline_days   = 7
    }
  }
}
`, name)

	cleared := providerConfig() + fmt.Sprintf(`
resource "fleetdm_fleet" "test" {
  name = %[1]q

  mdm = {
    macos_updates = {
      minimum_version = ""
      deadline        = ""
    }
  }
}
`, name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: latest,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.minimum_version", "latest"),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.deadline_days", "7"),
				),
			},
			{
				Config:   latest,
				PlanOnly: true,
			},
			{
				// Migrating off "latest" must leave deadline_days off the wire;
				// Fleet rejects it next to an exact version.
				Config: cleared,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.minimum_version", ""),
					resource.TestCheckResourceAttr("fleetdm_fleet.test", "mdm.macos_updates.deadline", ""),
				),
			},
			{
				Config:   cleared,
				PlanOnly: true,
			},
		},
	})
}
