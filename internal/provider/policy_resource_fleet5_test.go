package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// fakeFleet5PolicyServer is a Fleet 5 server holding one fleet policy (id 42,
// fleet 7). Like Fleet 5 it rejects the removed automation keys, keeps one
// automation in automation_type, and answers with fleet_id.
type fakeFleet5PolicyServer struct {
	srv *httptest.Server

	mu         sync.Mutex
	exists     bool
	automation *string
	scriptID   int64
	bodies     []map[string]json.RawMessage
}

func newFakeFleet5PolicyServer(t *testing.T) *fakeFleet5PolicyServer {
	t.Helper()
	f := &fakeFleet5PolicyServer{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/fleet/version":
			_, _ = w.Write([]byte(`{"version":"5.0.0"}`))
			return
		case r.URL.Path == "/api/v1/fleet/policies" && r.Method == http.MethodPost:
			if !f.apply(t, w, r) {
				return
			}
			f.exists = true
		case r.URL.Path == "/api/v1/fleet/policies/42" && r.Method == http.MethodPatch:
			if !f.apply(t, w, r) {
				return
			}
		case r.URL.Path == "/api/v1/fleet/policies/42" && r.Method == http.MethodGet:
			if !f.exists {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"not found"}`))
				return
			}
		case r.URL.Path == "/api/v1/fleet/policies/delete" && r.Method == http.MethodPost:
			f.exists = false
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

// apply records the body and applies its automation, answering 422 for a
// removed key as Fleet 5 does.
func (f *fakeFleet5PolicyServer) apply(t *testing.T, w http.ResponseWriter, r *http.Request) bool {
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Errorf("decode request body: %v", err)
		return false
	}
	f.bodies = append(f.bodies, body)
	for _, k := range []string{"calendar_events_enabled", "conditional_access_enabled", "patch_software_title_id", "team_id"} {
		if _, ok := body[k]; ok {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = fmt.Fprintf(w, `{"message":"Validation Failed","errors":[{"name":%q,"reason":"not available anymore"}]}`, k)
			return false
		}
	}
	if raw, ok := body["automation_type"]; ok {
		f.automation = nil
		_ = json.Unmarshal(raw, &f.automation)
		f.scriptID = 0
		if f.automation != nil && *f.automation == "script" {
			_ = json.Unmarshal(body["script_id"], &f.scriptID)
		}
	}
	return true
}

func (f *fakeFleet5PolicyServer) policy() map[string]any {
	p := map[string]any{
		"id": 42, "name": "fleet5-policy", "query": "SELECT 1;", "fleet_id": 7, "type": "dynamic",
		"automation_type": f.automation,
	}
	if f.scriptID != 0 {
		p["run_script"] = map[string]any{"id": f.scriptID, "name": "s.sh"}
	}
	return p
}

func fleet5PolicyConfig(serverURL, automation string) string {
	return fmt.Sprintf(`
provider "fleetdm" {
  server_address = %q
  api_key        = "test-token"
}

resource "fleetdm_policy" "test" {
  name    = "fleet5-policy"
  query   = "SELECT 1;"
  team_id = 7
  %s
}
`, serverURL, automation)
}

// TestAccPolicyResource_fleet5Automations walks a fleet policy through
// calendar, script and no automation on Fleet 5, which takes one
// automation_type instead of the calendar and conditional access booleans.
func TestAccPolicyResource_fleet5Automations(t *testing.T) {
	f := newFakeFleet5PolicyServer(t)
	lastAutomation := func(want any) resource.TestCheckFunc {
		return func(*terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			body := f.bodies[len(f.bodies)-1]
			raw, ok := body["automation_type"]
			if !ok {
				return fmt.Errorf("last request has no automation_type: %v", body)
			}
			var got any
			_ = json.Unmarshal(raw, &got)
			if got != want {
				return fmt.Errorf("automation_type = %v, want %v", got, want)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fleet5PolicyConfig(f.srv.URL, "calendar_events_enabled = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "calendar_events_enabled", "true"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "conditional_access_enabled", "false"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "team_id", "7"),
					lastAutomation("calendar"),
				),
			},
			{
				Config:   fleet5PolicyConfig(f.srv.URL, "calendar_events_enabled = true"),
				PlanOnly: true,
			},
			{
				Config: fleet5PolicyConfig(f.srv.URL, "script_id = 9"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fleetdm_policy.test", "calendar_events_enabled", "false"),
					resource.TestCheckResourceAttr("fleetdm_policy.test", "script_id", "9"),
					lastAutomation("script"),
				),
			},
			{
				Config: fleet5PolicyConfig(f.srv.URL, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("fleetdm_policy.test", "script_id"),
					lastAutomation(nil),
				),
			},
			{
				Config:      fleet5PolicyConfig(f.srv.URL, "script_id = 9\n  conditional_access_enabled = true"),
				ExpectError: regexp.MustCompile(`(?s)Fleet\s+5\s+allows\s+one\s+automation\s+per\s+policy`),
			},
		},
	})
}
