package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/l-teles/terraform-provider-fleetdm/internal/fleetdm"
)

// On Fleet 5 a patch policy can't be detached, so the delete must stop before
// any install automation is cleared.
func TestDetachPoliciesBeforeTitleDelete_fleet5PatchPolicyBlocksFirst(t *testing.T) {
	var mu sync.Mutex
	var writes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/fleet/version":
			_, _ = w.Write([]byte(`{"version":"5.0.0"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/fleet/policies":
			_, _ = w.Write([]byte(`{"policies":[
				{"id":1,"name":"install","fleet_id":7,"automation_type":"software","install_software":{"software_title_id":42}},
				{"id":2,"name":"patch","fleet_id":7,"type":"patch","patch_software":{"software_title_id":42}}
			]}`))
		default:
			mu.Lock()
			writes = append(writes, r.Method+" "+r.URL.Path)
			mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer server.Close()
	client, err := fleetdm.NewClient(fleetdm.ClientConfig{ServerAddress: server.URL, APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	team := 7
	diags := detachPoliciesBeforeTitleDelete(context.Background(), client, 42, &team)
	if !diags.HasError() {
		t.Fatal("expected an error for the patch policy")
	}
	if len(writes) != 0 {
		t.Errorf("no policy should change before the patch policy error, got %v", writes)
	}
}

// Software has no global scope, so a nil team (Unassigned) looks up fleet 0's
// policies, not the global ones.
func TestDetachPoliciesBeforeTitleDelete_unassignedListsFleetZero(t *testing.T) {
	var mu sync.Mutex
	var listQueries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/fleet/version" {
			_, _ = w.Write([]byte(`{"version":"5.0.0"}`))
			return
		}
		mu.Lock()
		listQueries = append(listQueries, r.URL.Query().Get("fleet_id"))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"policies":[]}`))
	}))
	defer server.Close()
	client, err := fleetdm.NewClient(fleetdm.ClientConfig{ServerAddress: server.URL, APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if diags := detachPoliciesBeforeTitleDelete(context.Background(), client, 42, nil); diags.HasError() {
		t.Fatalf("detach: %v", diags)
	}
	if len(listQueries) == 0 {
		t.Fatal("expected policy list requests")
	}
	for _, q := range listQueries {
		if q != "0" {
			t.Errorf("policy list fleet_id = %q, want 0 for Unassigned", q)
		}
	}
}
