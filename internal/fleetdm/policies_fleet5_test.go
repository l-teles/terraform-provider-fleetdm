package fleetdm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type policyRecordedRequest struct {
	method, path, query string
	body                map[string]any
}

// fleet5PolicyServer records requests to a Fleet 5 server that answers every
// policy call with respBody.
func fleet5PolicyServer(t *testing.T, respBody string) (*Client, *[]policyRecordedRequest) {
	t.Helper()
	var reqs []policyRecordedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/fleet/version" {
			_, _ = w.Write([]byte(`{"version":"5.0.0"}`))
			return
		}
		rec := policyRecordedRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			if err := json.Unmarshal(b, &rec.body); err != nil {
				t.Errorf("request body is not a JSON object: %s", b)
			}
		}
		reqs = append(reqs, rec)
		_, _ = w.Write([]byte(respBody))
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "k"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client, &reqs
}

// fleet5RemovedPolicyKeys are keys Fleet 5 rejects in a policy request even
// when false or null.
var fleet5RemovedPolicyKeys = []string{"calendar_events_enabled", "conditional_access_enabled", "patch_software_title_id", "query_id", "team_id"}

func assertNoRemovedPolicyKeys(t *testing.T, body map[string]any) {
	t.Helper()
	for _, k := range fleet5RemovedPolicyKeys {
		if _, ok := body[k]; ok {
			t.Errorf("Fleet 5 body carries removed key %q: %v", k, body)
		}
	}
}

func onlyRequest(t *testing.T, reqs *[]policyRecordedRequest) policyRecordedRequest {
	t.Helper()
	if len(*reqs) != 1 {
		t.Fatalf("expected 1 request, got %d: %+v", len(*reqs), *reqs)
	}
	return (*reqs)[0]
}

func TestClient_Fleet5_CreatePolicy(t *testing.T) {
	ctx := context.Background()
	const resp = `{"policy":{"id":3,"name":"p","fleet_id":7,"automation_type":"calendar"}}`
	team := 7

	t.Run("global", func(t *testing.T) {
		client, reqs := fleet5PolicyServer(t, `{"policy":{"id":2,"name":"p","fleet_id":null,"automation_type":null}}`)
		p, err := client.CreatePolicy(ctx, nil, CreatePolicyRequest{Name: "p", Query: "SELECT 1;"})
		if err != nil {
			t.Fatal(err)
		}
		r := onlyRequest(t, reqs)
		if r.method != http.MethodPost || r.path != "/api/v1/fleet/policies" {
			t.Errorf("got %s %s, want POST /api/v1/fleet/policies", r.method, r.path)
		}
		for _, k := range []string{"fleet_id", "automation_type"} {
			if _, ok := r.body[k]; ok {
				t.Errorf("global create should not send %q: %v", k, r.body)
			}
		}
		assertNoRemovedPolicyKeys(t, r.body)
		if p.TeamID != nil {
			t.Errorf("TeamID = %v, want nil for an All fleets policy", *p.TeamID)
		}
	})

	t.Run("unassigned keeps fleet_id 0", func(t *testing.T) {
		client, reqs := fleet5PolicyServer(t, `{"policy":{"id":4,"name":"p","fleet_id":0}}`)
		unassigned := 0
		p, err := client.CreatePolicy(ctx, &unassigned, CreatePolicyRequest{Name: "p", Query: "SELECT 1;"})
		if err != nil {
			t.Fatal(err)
		}
		r := onlyRequest(t, reqs)
		if v, ok := r.body["fleet_id"]; !ok || v != float64(0) {
			t.Errorf("Unassigned create body = %v, want fleet_id 0", r.body)
		}
		if p.TeamID == nil || *p.TeamID != 0 {
			t.Errorf("TeamID = %v, want 0 for an Unassigned policy", p.TeamID)
		}
	})

	t.Run("fleet with calendar", func(t *testing.T) {
		client, reqs := fleet5PolicyServer(t, resp)
		p, err := client.CreatePolicy(ctx, &team, CreatePolicyRequest{Name: "p", Query: "SELECT 1;", CalendarEventsEnabled: true})
		if err != nil {
			t.Fatal(err)
		}
		r := onlyRequest(t, reqs)
		if r.path != "/api/v1/fleet/policies" || r.body["fleet_id"] != float64(7) || r.body["automation_type"] != "calendar" {
			t.Errorf("unexpected request %s %v", r.path, r.body)
		}
		assertNoRemovedPolicyKeys(t, r.body)
		if p.TeamID == nil || *p.TeamID != 7 || !p.CalendarEventsEnabled {
			t.Errorf("decoded policy = %+v, want fleet 7 with calendar on", p)
		}
	})

	t.Run("patch policy names its app with software_title_id", func(t *testing.T) {
		client, reqs := fleet5PolicyServer(t, resp)
		title := 42
		_, err := client.CreatePolicy(ctx, &team, CreatePolicyRequest{Name: "p", Type: "patch", PatchSoftwareTitleID: &title})
		if err != nil {
			t.Fatal(err)
		}
		r := onlyRequest(t, reqs)
		if r.body["software_title_id"] != float64(42) || r.body["type"] != "patch" {
			t.Errorf("unexpected body %v", r.body)
		}
		if _, ok := r.body["automation_type"]; ok {
			t.Errorf("a patch policy without an install should send no automation_type: %v", r.body)
		}
		assertNoRemovedPolicyKeys(t, r.body)
	})

	t.Run("patch policy that installs its app", func(t *testing.T) {
		client, reqs := fleet5PolicyServer(t, resp)
		title := 42
		_, err := client.CreatePolicy(ctx, &team, CreatePolicyRequest{Name: "p", Type: "patch", PatchSoftwareTitleID: &title, SoftwareTitleID: &title})
		if err != nil {
			t.Fatal(err)
		}
		if r := onlyRequest(t, reqs); r.body["automation_type"] != "software" || r.body["software_title_id"] != float64(42) {
			t.Errorf("unexpected body %v", r.body)
		}
	})

	t.Run("script", func(t *testing.T) {
		client, reqs := fleet5PolicyServer(t, resp)
		script := 9
		if _, err := client.CreatePolicy(ctx, &team, CreatePolicyRequest{Name: "p", Query: "SELECT 1;", ScriptID: &script}); err != nil {
			t.Fatal(err)
		}
		if r := onlyRequest(t, reqs); r.body["automation_type"] != "script" || r.body["script_id"] != float64(9) {
			t.Errorf("unexpected body %v", r.body)
		}
	})

	t.Run("two automations are refused before any request", func(t *testing.T) {
		client, reqs := fleet5PolicyServer(t, resp)
		script := 9
		_, err := client.CreatePolicy(ctx, &team, CreatePolicyRequest{Name: "p", ScriptID: &script, ConditionalAccessEnabled: true})
		if err == nil || !strings.Contains(err.Error(), "script_id, conditional_access_enabled") {
			t.Fatalf("expected a one-automation error naming both fields, got %v", err)
		}
		if len(*reqs) != 0 {
			t.Errorf("expected no request, got %+v", *reqs)
		}
	})
}

func TestClient_Fleet5_UpdatePolicy(t *testing.T) {
	ctx := context.Background()
	team := 7
	tr := true
	fa := false
	cases := []struct {
		name           string
		req            UpdatePolicyRequest
		wantAutomation any // absent when wantNoKey
		wantNoKey      bool
		wantItem       map[string]any
	}{
		{
			name:           "script set",
			req:            UpdatePolicyRequest{Name: "p", ScriptID: Value[int64](9)},
			wantAutomation: "script",
			wantItem:       map[string]any{"script_id": float64(9)},
		},
		{
			name:           "software with package",
			req:            UpdatePolicyRequest{SoftwareTitleID: Value[int64](4), SoftwarePackageID: new(int64(11)), ScriptID: Null[int64]()},
			wantAutomation: "software",
			wantItem:       map[string]any{"software_title_id": float64(4), "software_package_id": float64(11)},
		},
		{
			name:           "calendar replaces a cleared conditional access",
			req:            UpdatePolicyRequest{CalendarEventsEnabled: &tr, ConditionalAccessEnabled: &fa},
			wantAutomation: "calendar",
		},
		{
			name:           "clearing the only automation sends null",
			req:            UpdatePolicyRequest{ScriptID: Null[int64]()},
			wantAutomation: nil,
		},
		{
			name:           "clearing a profile sends null",
			req:            UpdatePolicyRequest{ProfileUUID: new("")},
			wantAutomation: nil,
		},
		{
			name:      "no automation change leaves automation_type out",
			req:       UpdatePolicyRequest{Name: "renamed"},
			wantNoKey: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, reqs := fleet5PolicyServer(t, `{"policy":{"id":3,"fleet_id":7}}`)
			if _, err := client.UpdatePolicy(ctx, 3, &team, tc.req); err != nil {
				t.Fatal(err)
			}
			r := onlyRequest(t, reqs)
			if r.method != http.MethodPatch || r.path != "/api/v1/fleet/policies/3" {
				t.Errorf("got %s %s, want PATCH /api/v1/fleet/policies/3", r.method, r.path)
			}
			assertNoRemovedPolicyKeys(t, r.body)
			got, ok := r.body["automation_type"]
			if tc.wantNoKey {
				if ok {
					t.Errorf("expected no automation_type, got %v", r.body)
				}
				return
			}
			if !ok || got != tc.wantAutomation {
				t.Errorf("automation_type = %v (present %v), want %v; body %v", got, ok, tc.wantAutomation, r.body)
			}
			for _, k := range []string{"software_title_id", "software_package_id", "script_id", "profile_uuid"} {
				want, wantIt := tc.wantItem[k]
				gotV, gotIt := r.body[k]
				if wantIt != gotIt || (wantIt && gotV != want) {
					t.Errorf("%s = %v (present %v), want %v (present %v)", k, gotV, gotIt, want, wantIt)
				}
			}
		})
	}

	t.Run("two automations are refused", func(t *testing.T) {
		client, reqs := fleet5PolicyServer(t, `{}`)
		_, err := client.UpdatePolicy(ctx, 3, &team, UpdatePolicyRequest{ScriptID: Value[int64](9), CalendarEventsEnabled: &tr})
		if err == nil || !strings.Contains(err.Error(), "one automation") {
			t.Fatalf("expected a one-automation error, got %v", err)
		}
		if len(*reqs) != 0 {
			t.Errorf("expected no request, got %+v", *reqs)
		}
	})
}

func TestClient_Fleet5_PolicyPaths(t *testing.T) {
	ctx := context.Background()
	team := 7

	client, reqs := fleet5PolicyServer(t, `{"policies":[{"id":3,"fleet_id":7,"automation_type":"conditional_access"}],"policy":{"id":3},"deleted":[3]}`)
	policies, err := client.ListPolicies(ctx, ListPoliciesOptions{TeamID: &team, Platform: "darwin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(policies) != 1 || !policies[0].ConditionalAccessEnabled || policies[0].CalendarEventsEnabled {
		t.Errorf("decoded %+v, want conditional access derived from automation_type", policies)
	}
	if _, err := client.ListPolicies(ctx, ListPoliciesOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetPolicy(ctx, 3, &team); err != nil {
		t.Fatal(err)
	}
	if err := client.DeletePolicy(ctx, 3, &team); err != nil {
		t.Fatal(err)
	}
	if err := client.SetPolicyInstallSoftwareTitleID(ctx, 3, &team, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.SetPolicyPatchSoftwareTitleID(ctx, 3, &team, nil); err == nil || !strings.Contains(err.Error(), "delete the policy first") {
		t.Fatalf("patch detach on Fleet 5 = %v, want an error asking to delete the policy", err)
	}
	unassigned := 0
	if _, err := client.ListPolicies(ctx, ListPoliciesOptions{TeamID: &unassigned}); err != nil {
		t.Fatal(err)
	}

	want := []struct{ method, path, query string }{
		{http.MethodGet, "/api/v1/fleet/policies", "fleet_id=7&platform=darwin"},
		{http.MethodGet, "/api/v1/fleet/policies", ""},
		{http.MethodGet, "/api/v1/fleet/policies/3", ""},
		{http.MethodPost, "/api/v1/fleet/policies/delete", ""},
		{http.MethodPatch, "/api/v1/fleet/policies/3", ""},
		{http.MethodGet, "/api/v1/fleet/policies", "fleet_id=0"},
	}
	if len(*reqs) != len(want) {
		t.Fatalf("got %d requests, want %d (the patch detach sends none): %+v", len(*reqs), len(want), *reqs)
	}
	for i, w := range want {
		g := (*reqs)[i]
		if g.method != w.method || g.path != w.path || g.query != w.query {
			t.Errorf("request %d = %s %s?%s, want %s %s?%s", i, g.method, g.path, g.query, w.method, w.path, w.query)
		}
	}
	if del := (*reqs)[3].body; len(del) != 1 || del["ids"] == nil {
		t.Errorf("delete body = %v, want only ids", del)
	}
	if detach := (*reqs)[4].body; len(detach) != 1 || detach["automation_type"] != nil {
		t.Errorf("install detach body = %v, want {\"automation_type\": null}", detach)
	} else if _, ok := detach["automation_type"]; !ok {
		t.Errorf("install detach body = %v, want automation_type null", detach)
	}
}

func TestPolicy_UnmarshalJSON_bothShapes(t *testing.T) {
	for name, tc := range map[string]struct {
		in             string
		team           *int
		calendar, cAcc bool
	}{
		"fleet 4":              {`{"team_id":5,"calendar_events_enabled":true,"conditional_access_enabled":false}`, new(5), true, false},
		"fleet 5":              {`{"fleet_id":5,"automation_type":"conditional_access"}`, new(5), false, true},
		"fleet 5 all fleets":   {`{"fleet_id":null,"automation_type":null}`, nil, false, false},
		"fleet 5 unassigned":   {`{"fleet_id":0,"automation_type":"script"}`, new(0), false, false},
		"booleans win if sent": {`{"fleet_id":5,"automation_type":"calendar","calendar_events_enabled":false}`, new(5), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			var p Policy
			if err := json.Unmarshal([]byte(tc.in), &p); err != nil {
				t.Fatal(err)
			}
			if (p.TeamID == nil) != (tc.team == nil) || (p.TeamID != nil && *p.TeamID != *tc.team) {
				t.Errorf("TeamID = %v, want %v", p.TeamID, tc.team)
			}
			if p.CalendarEventsEnabled != tc.calendar || p.ConditionalAccessEnabled != tc.cAcc {
				t.Errorf("calendar=%v ca=%v, want %v %v", p.CalendarEventsEnabled, p.ConditionalAccessEnabled, tc.calendar, tc.cAcc)
			}
		})
	}
}

// Fleet 0 is Unassigned ("No team") on both versions, never global.
func TestPolicies_fleetZeroIsUnassigned(t *testing.T) {
	ctx := context.Background()
	unassigned := 0
	cases := map[string]struct{ createPath, listPath, listFleetID string }{
		"4.95.0": {"/api/v1/fleet/fleets/0/policies", "/api/v1/fleet/fleets/0/policies", ""},
		"5.0.0":  {"/api/v1/fleet/policies", "/api/v1/fleet/policies", "0"},
	}
	for version, want := range cases {
		client, reqs, _ := recordingServer(t, version, `{"policy":{"id":1,"fleet_id":0},"policies":[]}`)
		if _, err := client.CreatePolicy(ctx, &unassigned, CreatePolicyRequest{Name: "p", Query: "SELECT 1;"}); err != nil {
			t.Fatalf("%s: CreatePolicy: %v", version, err)
		}
		if _, err := client.ListPolicies(ctx, ListPoliciesOptions{TeamID: &unassigned}); err != nil {
			t.Fatalf("%s: ListPolicies: %v", version, err)
		}
		if got := (*reqs)[0].Path; got != want.createPath {
			t.Errorf("%s: create path = %s, want %s", version, got, want.createPath)
		}
		got := (*reqs)[1]
		if fid := strings.Join(got.Query["fleet_id"], ","); got.Path != want.listPath || fid != want.listFleetID {
			t.Errorf("%s: list = %s fleet_id=%q, want %s fleet_id=%q", version, got.Path, fid, want.listPath, want.listFleetID)
		}
	}
	if got := policyScopeName(&unassigned); got != "Unassigned" {
		t.Errorf("policyScopeName(0) = %q, want Unassigned", got)
	}
}
