package fleetdm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestClient_ListGlobalPolicies(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET request, got: %s", r.Method)
		}

		if r.URL.Path != "/api/v1/fleet/global/policies" {
			t.Errorf("expected path /api/v1/fleet/global/policies, got: %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ListPoliciesResponse{
			Policies: []Policy{
				{ID: 1, Name: "Disk Encryption", Query: "SELECT 1 FROM disk_encryption WHERE encrypted = 1"},
				{ID: 2, Name: "Firewall Enabled", Query: "SELECT 1 FROM alf WHERE global_state >= 1"},
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerVersion: "4.95.0",
		ServerAddress: server.URL,
		APIKey:        "test-api-key",
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	policies, err := client.ListGlobalPolicies(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if len(policies) != 2 {
		t.Errorf("expected 2 policies, got: %d", len(policies))
	}

	if policies[0].Name != "Disk Encryption" {
		t.Errorf("expected first policy name 'Disk Encryption', got: %s", policies[0].Name)
	}
}

func TestClient_ListTeamPolicies(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET request, got: %s", r.Method)
		}

		if r.URL.Path != "/api/v1/fleet/fleets/1/policies" {
			t.Errorf("expected path /api/v1/fleet/fleets/1/policies, got: %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "application/json")
		teamID := 1
		json.NewEncoder(w).Encode(ListPoliciesResponse{
			Policies: []Policy{
				{ID: 3, Name: "Team Policy", Query: "SELECT 1", TeamID: &teamID},
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerVersion: "4.95.0",
		ServerAddress: server.URL,
		APIKey:        "test-api-key",
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	policies, err := client.ListTeamPolicies(context.Background(), 1)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if len(policies) != 1 {
		t.Errorf("expected 1 policy, got: %d", len(policies))
	}

	if policies[0].TeamID == nil || *policies[0].TeamID != 1 {
		t.Error("expected team ID 1")
	}
}

func TestClient_GetGlobalPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET request, got: %s", r.Method)
		}

		if r.URL.Path != "/api/v1/fleet/global/policies/1" {
			t.Errorf("expected path /api/v1/fleet/global/policies/1, got: %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(GetPolicyResponse{
			Policy: Policy{
				ID:               1,
				Name:             "Disk Encryption",
				Description:      "Verifies disk encryption is enabled",
				Query:            "SELECT 1 FROM disk_encryption WHERE encrypted = 1",
				Critical:         true,
				Resolution:       "Enable FileVault",
				Platform:         "darwin",
				PassingHostCount: 50,
				FailingHostCount: 5,
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerVersion: "4.95.0",
		ServerAddress: server.URL,
		APIKey:        "test-api-key",
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	policy, err := client.GetGlobalPolicy(context.Background(), 1)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if policy.ID != 1 {
		t.Errorf("expected policy ID 1, got: %d", policy.ID)
	}

	if policy.Name != "Disk Encryption" {
		t.Errorf("expected policy name 'Disk Encryption', got: %s", policy.Name)
	}

	if !policy.Critical {
		t.Error("expected policy to be critical")
	}
}

func TestClient_CreateGlobalPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST request, got: %s", r.Method)
		}

		if r.URL.Path != "/api/v1/fleet/global/policies" {
			t.Errorf("expected path /api/v1/fleet/global/policies, got: %s", r.URL.Path)
		}

		var req CreatePolicyRequest
		json.NewDecoder(r.Body).Decode(&req)

		if req.Name != "New Policy" {
			t.Errorf("expected name 'New Policy', got: %s", req.Name)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(CreatePolicyResponse{
			Policy: Policy{
				ID:          3,
				Name:        req.Name,
				Description: req.Description,
				Query:       req.Query,
				Critical:    req.Critical,
				Resolution:  req.Resolution,
				Platform:    req.Platform,
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerVersion: "4.95.0",
		ServerAddress: server.URL,
		APIKey:        "test-api-key",
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	policy, err := client.CreateGlobalPolicy(context.Background(), CreatePolicyRequest{
		Name:        "New Policy",
		Description: "A new security policy",
		Query:       "SELECT 1 FROM security_check",
		Critical:    true,
		Resolution:  "Fix the issue",
		Platform:    "darwin,linux",
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if policy.ID != 3 {
		t.Errorf("expected policy ID 3, got: %d", policy.ID)
	}

	if policy.Name != "New Policy" {
		t.Errorf("expected policy name 'New Policy', got: %s", policy.Name)
	}
}

func TestClient_UpdateGlobalPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("expected PATCH request, got: %s", r.Method)
		}

		if r.URL.Path != "/api/v1/fleet/global/policies/3" {
			t.Errorf("expected path /api/v1/fleet/global/policies/3, got: %s", r.URL.Path)
		}

		var req UpdatePolicyRequest
		json.NewDecoder(r.Body).Decode(&req)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(UpdatePolicyResponse{
			Policy: Policy{
				ID:          3,
				Name:        req.Name,
				Description: req.Description,
				Critical:    req.Critical != nil && *req.Critical,
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerVersion: "4.95.0",
		ServerAddress: server.URL,
		APIKey:        "test-api-key",
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	policy, err := client.UpdateGlobalPolicy(context.Background(), 3, UpdatePolicyRequest{
		Name:        "Updated Policy",
		Description: "Updated description",
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if policy.Name != "Updated Policy" {
		t.Errorf("expected policy name 'Updated Policy', got: %s", policy.Name)
	}
}

func TestClient_DeleteGlobalPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST request, got: %s", r.Method)
		}

		if r.URL.Path != "/api/v1/fleet/global/policies/delete" {
			t.Errorf("expected path /api/v1/fleet/global/policies/delete, got: %s", r.URL.Path)
		}

		var body struct {
			IDs []int `json:"ids"`
		}
		json.NewDecoder(r.Body).Decode(&body)

		if len(body.IDs) != 1 || body.IDs[0] != 3 {
			t.Errorf("expected IDs [3], got: %v", body.IDs)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string][]int{"deleted": {3}})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerVersion: "4.95.0",
		ServerAddress: server.URL,
		APIKey:        "test-api-key",
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	err = client.DeleteGlobalPolicy(context.Background(), 3)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestClient_DeleteTeamPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST request, got: %s", r.Method)
		}

		if r.URL.Path != "/api/v1/fleet/fleets/1/policies/delete" {
			t.Errorf("expected path /api/v1/fleet/fleets/1/policies/delete, got: %s", r.URL.Path)
		}

		var body struct {
			IDs []int `json:"ids"`
		}
		json.NewDecoder(r.Body).Decode(&body)

		if len(body.IDs) != 1 || body.IDs[0] != 3 {
			t.Errorf("expected IDs [3], got: %v", body.IDs)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string][]int{"deleted": {3}})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerVersion: "4.95.0",
		ServerAddress: server.URL,
		APIKey:        "test-api-key",
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	err = client.DeleteTeamPolicy(context.Background(), 1, 3)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestClient_CreateTeamPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST request, got: %s", r.Method)
		}

		if r.URL.Path != "/api/v1/fleet/fleets/1/policies" {
			t.Errorf("expected path /api/v1/fleet/fleets/1/policies, got: %s", r.URL.Path)
		}

		var req CreatePolicyRequest
		json.NewDecoder(r.Body).Decode(&req)

		teamID := 1
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(CreatePolicyResponse{
			Policy: Policy{
				ID:     4,
				Name:   req.Name,
				Query:  req.Query,
				TeamID: &teamID,
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerVersion: "4.95.0",
		ServerAddress: server.URL,
		APIKey:        "test-api-key",
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	policy, err := client.CreateTeamPolicy(context.Background(), 1, CreatePolicyRequest{
		Name:  "Team Policy",
		Query: "SELECT 1",
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if policy.ID != 4 {
		t.Errorf("expected policy ID 4, got: %d", policy.ID)
	}

	if policy.TeamID == nil || *policy.TeamID != 1 {
		t.Error("expected team ID 1")
	}
}

func TestClient_GetTeamPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET request, got: %s", r.Method)
		}
		if r.URL.Path != "/api/v1/fleet/fleets/1/policies/5" {
			t.Errorf("expected path /api/v1/fleet/fleets/1/policies/5, got: %s", r.URL.Path)
		}

		teamID := 1
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(GetPolicyResponse{
			Policy: Policy{ID: 5, Name: "Team Policy", Query: "SELECT 1", TeamID: &teamID},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	policy, err := client.GetTeamPolicy(context.Background(), 1, 5)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if policy.ID != 5 {
		t.Errorf("expected policy ID 5, got: %d", policy.ID)
	}
}

func TestClient_UpdateTeamPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("expected PATCH request, got: %s", r.Method)
		}
		if r.URL.Path != "/api/v1/fleet/fleets/1/policies/5" {
			t.Errorf("expected path /api/v1/fleet/fleets/1/policies/5, got: %s", r.URL.Path)
		}

		var req UpdatePolicyRequest
		json.NewDecoder(r.Body).Decode(&req)

		teamID := 1
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(UpdatePolicyResponse{
			Policy: Policy{ID: 5, Name: req.Name, TeamID: &teamID},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	policy, err := client.UpdateTeamPolicy(context.Background(), 1, 5, UpdatePolicyRequest{Name: "Updated Team Policy"})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if policy.Name != "Updated Team Policy" {
		t.Errorf("expected name 'Updated Team Policy', got: %s", policy.Name)
	}
}

func TestClient_GetPolicy_Global(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/global/policies/1" {
			t.Errorf("expected global path, got: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(GetPolicyResponse{Policy: Policy{ID: 1, Name: "Global"}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	policy, err := client.GetPolicy(context.Background(), 1, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if policy.Name != "Global" {
		t.Errorf("expected name 'Global', got: %s", policy.Name)
	}
}

func TestClient_GetPolicy_Team(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/2/policies/3" {
			t.Errorf("expected team path, got: %s", r.URL.Path)
		}
		teamID := 2
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(GetPolicyResponse{Policy: Policy{ID: 3, Name: "Team", TeamID: &teamID}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	teamID := 2
	policy, err := client.GetPolicy(context.Background(), 3, &teamID)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if policy.Name != "Team" {
		t.Errorf("expected name 'Team', got: %s", policy.Name)
	}
}

func TestClient_CreatePolicy_Global(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/global/policies" {
			t.Errorf("expected global path, got: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(CreatePolicyResponse{Policy: Policy{ID: 10, Name: "New Global"}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	policy, err := client.CreatePolicy(context.Background(), nil, CreatePolicyRequest{Name: "New Global", Query: "SELECT 1"})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if policy.ID != 10 {
		t.Errorf("expected ID 10, got: %d", policy.ID)
	}
}

func TestClient_CreatePolicy_Team(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/3/policies" {
			t.Errorf("expected team path, got: %s", r.URL.Path)
		}
		teamID := 3
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(CreatePolicyResponse{Policy: Policy{ID: 11, Name: "New Team", TeamID: &teamID}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	teamID := 3
	policy, err := client.CreatePolicy(context.Background(), &teamID, CreatePolicyRequest{Name: "New Team", Query: "SELECT 1"})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if policy.ID != 11 {
		t.Errorf("expected ID 11, got: %d", policy.ID)
	}
}

func TestClient_UpdatePolicy_Global(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/global/policies/1" {
			t.Errorf("expected global path, got: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(UpdatePolicyResponse{Policy: Policy{ID: 1, Name: "Updated"}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	policy, err := client.UpdatePolicy(context.Background(), 1, nil, UpdatePolicyRequest{Name: "Updated"})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if policy.Name != "Updated" {
		t.Errorf("expected name 'Updated', got: %s", policy.Name)
	}
}

func TestClient_UpdatePolicy_Team(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/2/policies/5" {
			t.Errorf("expected team path, got: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(UpdatePolicyResponse{Policy: Policy{ID: 5, Name: "Updated Team"}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	teamID := 2
	policy, err := client.UpdatePolicy(context.Background(), 5, &teamID, UpdatePolicyRequest{Name: "Updated Team"})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if policy.Name != "Updated Team" {
		t.Errorf("expected name 'Updated Team', got: %s", policy.Name)
	}
}

func TestClient_DeletePolicy_Global(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/global/policies/delete" {
			t.Errorf("expected global delete path, got: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string][]int{"deleted": {1}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	err := client.DeletePolicy(context.Background(), 1, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestClient_DeletePolicy_Team(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/2/policies/delete" {
			t.Errorf("expected team delete path, got: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string][]int{"deleted": {5}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	teamID := 2
	err := client.DeletePolicy(context.Background(), 5, &teamID)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestClient_ListPolicies_Global(t *testing.T) {
	var rawQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/global/policies" {
			t.Errorf("expected global path, got: %s", r.URL.Path)
		}
		rawQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ListPoliciesResponse{
			Policies: []Policy{{ID: 1, Name: "P1"}, {ID: 2, Name: "P2"}},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	policies, err := client.ListPolicies(context.Background(), ListPoliciesOptions{})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(policies) != 2 {
		t.Errorf("expected 2 policies, got: %d", len(policies))
	}
	if rawQuery != "" {
		t.Errorf("expected no query parameters without a platform filter, got: %s", rawQuery)
	}
}

// TestClient_ListPolicies_PlatformFilter asserts the Fleet 4.90 `platform`
// query parameter reaches the wire on both the global and the fleet-scoped
// list endpoints. Fleet validates the value server-side (422 for anything
// outside darwin/windows/linux/chrome), so the client passes it through
// verbatim.
func TestClient_ListPolicies_PlatformFilter(t *testing.T) {
	teamID := 4
	for _, tc := range []struct {
		name     string
		opts     ListPoliciesOptions
		wantPath string
	}{
		{"global", ListPoliciesOptions{Platform: "darwin"}, "/api/v1/fleet/global/policies"},
		{"team", ListPoliciesOptions{TeamID: &teamID, Platform: "windows"}, "/api/v1/fleet/fleets/4/policies"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath, gotPlatform string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotPlatform = r.URL.Query().Get("platform")
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(ListPoliciesResponse{Policies: []Policy{{ID: 1, Name: "P1"}}})
			}))
			defer server.Close()

			client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
			if _, err := client.ListPolicies(context.Background(), tc.opts); err != nil {
				t.Fatalf("expected no error, got: %v", err)
			}
			if gotPath != tc.wantPath {
				t.Errorf("expected path %s, got: %s", tc.wantPath, gotPath)
			}
			if gotPlatform != tc.opts.Platform {
				t.Errorf("expected platform=%s, got: %q", tc.opts.Platform, gotPlatform)
			}
		})
	}
}

func TestClient_ListPolicies_Team(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/3/policies" {
			t.Errorf("expected team path, got: %s", r.URL.Path)
		}
		teamID := 3
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ListPoliciesResponse{
			Policies: []Policy{{ID: 10, Name: "TP", TeamID: &teamID}},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	teamID := 3
	policies, err := client.ListPolicies(context.Background(), ListPoliciesOptions{TeamID: &teamID})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(policies) != 1 {
		t.Errorf("expected 1 policy, got: %d", len(policies))
	}
}

// TestClient_CreateTeamPolicy_WithType verifies that the new fleet-only
// fields (type, patch_software_title_id, software_title_id, script_id,
// labels_*) round-trip through the Create endpoint.
func TestClient_CreateTeamPolicy_WithType(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req CreatePolicyRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}

		if req.Type != "patch" {
			t.Errorf("expected type 'patch', got: %q", req.Type)
		}
		if req.PatchSoftwareTitleID == nil || *req.PatchSoftwareTitleID != 99 {
			t.Errorf("expected patch_software_title_id 99, got: %v", req.PatchSoftwareTitleID)
		}
		if req.ScriptID == nil || *req.ScriptID != 7 {
			t.Errorf("expected script_id 7, got: %v", req.ScriptID)
		}
		if len(req.LabelsIncludeAny) != 1 || req.LabelsIncludeAny[0] != "Macs on Sonoma" {
			t.Errorf("expected labels_include_any [Macs on Sonoma], got: %v", req.LabelsIncludeAny)
		}

		teamID := 1
		echoLabels := make([]PolicyLabel, 0, len(req.LabelsIncludeAny))
		for i, n := range req.LabelsIncludeAny {
			echoLabels = append(echoLabels, PolicyLabel{ID: i + 1, Name: n})
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(CreatePolicyResponse{
			Policy: Policy{
				ID:               100,
				Name:             req.Name,
				Query:            req.Query,
				Type:             req.Type,
				LabelsIncludeAny: echoLabels,
				TeamID:           &teamID,
				RunScript:        &PolicyAutomationScript{Name: "do-thing", ID: *req.ScriptID},
				PatchSoftware:    &PolicyAutomationPatchSoftware{Name: "Adobe Acrobat.app", SoftwareTitleID: *req.PatchSoftwareTitleID},
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})

	patchID := 99
	scriptID := 7
	// Query intentionally left empty — Fleet rejects query together with
	// type=patch. The dedicated TestClient_CreateTeamPolicy_PatchOmitsQuery
	// test asserts the wire-level omission.
	policy, err := client.CreateTeamPolicy(context.Background(), 1, CreatePolicyRequest{
		Name:                 "Patch Acrobat",
		Type:                 "patch",
		PatchSoftwareTitleID: &patchID,
		ScriptID:             &scriptID,
		LabelsIncludeAny:     []string{"Macs on Sonoma"},
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if policy.Type != "patch" {
		t.Errorf("expected response type 'patch', got: %q", policy.Type)
	}
	if policy.PatchSoftware == nil || policy.PatchSoftware.SoftwareTitleID != 99 {
		t.Errorf("expected patch_software echo with id 99, got: %+v", policy.PatchSoftware)
	}
	if policy.RunScript == nil || policy.RunScript.ID != 7 {
		t.Errorf("expected run_script echo with id 7, got: %+v", policy.RunScript)
	}
}

// TestClient_CreateTeamPolicy_PatchOmitsQuery is the regression guard for
// patch-policy creation: Fleet rejects `query` together with `type=patch`,
// so an empty Query string on the request struct must serialize as an
// omitted field (via the `omitempty` JSON tag) rather than `"query": ""`.
func TestClient_CreateTeamPolicy_PatchOmitsQuery(t *testing.T) {
	var rawBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("failed to read request body: %v", err)
		}
		rawBody = string(body)

		teamID := 1
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(CreatePolicyResponse{
			Policy: Policy{ID: 200, Name: "Patch Acrobat", TeamID: &teamID, Type: "patch"},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	patchID := 99
	if _, err := client.CreateTeamPolicy(context.Background(), 1, CreatePolicyRequest{
		Name:                 "Patch Acrobat",
		Type:                 "patch",
		PatchSoftwareTitleID: &patchID,
		// Query intentionally left empty.
	}); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if strings.Contains(rawBody, `"query"`) {
		t.Errorf("expected request body to omit query for patch policy, body was: %s", rawBody)
	}
	if !strings.Contains(rawBody, `"type":"patch"`) {
		t.Errorf("expected request body to include type=patch, body was: %s", rawBody)
	}
}

// TestClient_UpdateTeamPolicy_PointerFieldsSerializeNullToClear pins how the
// clearable fields go on the wire. script_id and software_title_id are sent
// as null only when explicitly cleared and are otherwise left out, because
// Fleet Free rejects them when present at all. The conditional access bypass,
// which is not Premium-gated, is still sent as null and resets to default.
func TestClient_UpdateTeamPolicy_PointerFieldsSerializeNullToClear(t *testing.T) {
	var rawBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("failed to read request body: %v", err)
		}
		rawBody = string(body)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(UpdatePolicyResponse{Policy: Policy{ID: 5, Name: "Cleared"}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	if _, err := client.UpdateTeamPolicy(context.Background(), 1, 5, UpdatePolicyRequest{
		Name:                           "Cleared",
		Query:                          "SELECT 1",
		SoftwareTitleID:                Null[int64](),
		ScriptID:                       Null[int64](),
		CalendarEventsEnabled:          nil,
		ConditionalAccessEnabled:       nil,
		ConditionalAccessBypassEnabled: nil,
	}); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	for _, want := range []string{
		`"software_title_id":null`,
		`"script_id":null`,
		`"conditional_access_bypass_enabled":null`,
	} {
		if !strings.Contains(rawBody, want) {
			t.Errorf("expected request body to contain %q, body was: %s", want, rawBody)
		}
	}
	// The premium-only switches, critical and the labels are omitted rather
	// than sent as null: Fleet Free rejects them whenever they are present.
	for _, key := range []string{"continuous_automations_enabled", "patch_when_closed", "notify_before_patching", "patch_deadline",
		"critical", "calendar_events_enabled", "conditional_access_enabled", "labels_include_any", "labels_exclude_any", "labels_include_all", "labels_exclude_all"} {
		if strings.Contains(rawBody, `"`+key+`"`) {
			t.Errorf("expected request body to omit %q, body was: %s", key, rawBody)
		}
	}
}

// TestClient_UpdateTeamPolicy_LabelClearVsNoChange documents and asserts
// the asymmetric label semantics: a nil slice is left out of the request
// (with no selector sent Fleet keeps the labels, and Fleet Free does not
// reject it), while an empty slice serializes as JSON [] (Fleet clears the
// labels). Fleet treats the four selectors as a group, so once any is sent the
// ones left out are cleared too. The
// provider relies on this distinction to preserve UI-set labels when a
// label set is Unknown at plan time, and to actually clear labels when
// the user removes them from HCL.
func TestClient_UpdateTeamPolicy_LabelClearVsNoChange(t *testing.T) {
	captured := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		captured <- string(body)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(UpdatePolicyResponse{Policy: Policy{ID: 5, Name: "ok"}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})

	// nil slice => left out (no change semantics).
	if _, err := client.UpdateTeamPolicy(context.Background(), 1, 5, UpdatePolicyRequest{
		Name:             "ok",
		LabelsIncludeAny: nil,
	}); err != nil {
		t.Fatalf("nil-labels update failed: %v", err)
	}
	body := <-captured
	if strings.Contains(body, `"labels_include_any"`) {
		t.Errorf("nil slice should be left out; got: %s", body)
	}

	// Empty slice => [] (clear semantics).
	if _, err := client.UpdateTeamPolicy(context.Background(), 1, 5, UpdatePolicyRequest{
		Name:             "ok",
		LabelsIncludeAny: []string{},
	}); err != nil {
		t.Fatalf("empty-labels update failed: %v", err)
	}
	body = <-captured
	if !strings.Contains(body, `"labels_include_any":[]`) {
		t.Errorf("empty slice should serialize as JSON []; got: %s", body)
	}
}

// TestClient_UpdateTeamPolicy_AllLabelSelectorsClearVsNoChange extends the
// nil-vs-empty guard to the Fleet 4.90 "all" selectors. Every one of the four
// label fields is on the same convention, so a regression on any of them
// would silently drop or preserve the wrong targeting.
func TestClient_UpdateTeamPolicy_AllLabelSelectorsClearVsNoChange(t *testing.T) {
	captured := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		captured <- string(body)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(UpdatePolicyResponse{Policy: Policy{ID: 5, Name: "ok"}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})

	if _, err := client.UpdateTeamPolicy(context.Background(), 1, 5, UpdatePolicyRequest{Name: "ok"}); err != nil {
		t.Fatalf("nil-labels update failed: %v", err)
	}
	body := <-captured
	for _, key := range []string{"labels_include_any", "labels_exclude_any", "labels_include_all", "labels_exclude_all"} {
		if strings.Contains(body, `"`+key+`"`) {
			t.Errorf("expected request body to leave out %q, body was: %s", key, body)
		}
	}

	// Clearing the "any" selectors while switching to an "all" selector is
	// the shape the provider sends when a user swaps modes. Fleet rejects
	// two non-empty selectors of the same direction, so the unused half of
	// each pair must go out as [] rather than being dropped.
	if _, err := client.UpdateTeamPolicy(context.Background(), 1, 5, UpdatePolicyRequest{
		Name:             "ok",
		LabelsIncludeAny: []string{},
		LabelsExcludeAny: []string{},
		LabelsIncludeAll: []string{"Macs on Sonoma"},
		LabelsExcludeAll: []string{},
	}); err != nil {
		t.Fatalf("selector-swap update failed: %v", err)
	}
	body = <-captured
	for _, want := range []string{
		`"labels_include_any":[]`,
		`"labels_exclude_any":[]`,
		`"labels_include_all":["Macs on Sonoma"]`,
		`"labels_exclude_all":[]`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("expected request body to contain %q, body was: %s", want, body)
		}
	}
}

// TestClient_CreateTeamPolicy_AllLabelSelectors covers the create path for the
// Fleet 4.90 selectors, including the include+exclude combination Fleet allows
// (only two selectors of the same direction are rejected).
func TestClient_CreateTeamPolicy_AllLabelSelectors(t *testing.T) {
	var rawBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rawBody = string(body)

		var req CreatePolicyRequest
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}

		teamID := 1
		echo := func(names []string) []PolicyLabel {
			out := make([]PolicyLabel, 0, len(names))
			for i, n := range names {
				out = append(out, PolicyLabel{ID: i + 1, Name: n})
			}
			return out
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(CreatePolicyResponse{
			Policy: Policy{
				ID:                           100,
				Name:                         req.Name,
				Query:                        req.Query,
				TeamID:                       &teamID,
				LabelsIncludeAll:             echo(req.LabelsIncludeAll),
				LabelsExcludeAll:             echo(req.LabelsExcludeAll),
				ContinuousAutomationsEnabled: req.ContinuousAutomationsEnabled,
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	policy, err := client.CreateTeamPolicy(context.Background(), 1, CreatePolicyRequest{
		Name:                         "Scoped",
		Query:                        "SELECT 1;",
		LabelsIncludeAll:             []string{"Macs on Sonoma", "Engineering"},
		LabelsExcludeAll:             []string{"Kiosks"},
		ContinuousAutomationsEnabled: true,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	for _, want := range []string{
		`"labels_include_all":["Macs on Sonoma","Engineering"]`,
		`"labels_exclude_all":["Kiosks"]`,
		`"continuous_automations_enabled":true`,
	} {
		if !strings.Contains(rawBody, want) {
			t.Errorf("expected request body to contain %q, body was: %s", want, rawBody)
		}
	}
	// omitempty must keep the unused "any" selectors off the wire entirely —
	// an explicit null would be read as "no change" on create.
	for _, forbidden := range []string{"labels_include_any", "labels_exclude_any"} {
		if strings.Contains(rawBody, forbidden) {
			t.Errorf("expected request body to omit %q, body was: %s", forbidden, rawBody)
		}
	}
	if len(policy.LabelsIncludeAll) != 2 || policy.LabelsIncludeAll[0].Name != "Macs on Sonoma" {
		t.Errorf("expected labels_include_all echo, got: %+v", policy.LabelsIncludeAll)
	}
	if len(policy.LabelsExcludeAll) != 1 || policy.LabelsExcludeAll[0].Name != "Kiosks" {
		t.Errorf("expected labels_exclude_all echo, got: %+v", policy.LabelsExcludeAll)
	}
	if !policy.ContinuousAutomationsEnabled {
		t.Error("expected continuous_automations_enabled true in response")
	}
}

// TestClient_CreatePolicy_OmitsFalseContinuousAutomations is the regression
// guard for the omitempty on CreatePolicyRequest.ContinuousAutomationsEnabled.
// Fleet only accepts the field on fleet-scoped policies, so a global create
// carrying an explicit false would be sending a field the endpoint has no
// business seeing.
func TestClient_CreatePolicy_OmitsFalseContinuousAutomations(t *testing.T) {
	var rawBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rawBody = string(body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(CreatePolicyResponse{Policy: Policy{ID: 1, Name: "Global"}})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	if _, err := client.CreateGlobalPolicy(context.Background(), CreatePolicyRequest{
		Name:  "Global",
		Query: "SELECT 1;",
	}); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if strings.Contains(rawBody, "continuous_automations_enabled") {
		t.Errorf("expected request body to omit continuous_automations_enabled, body was: %s", rawBody)
	}
}

// TestClient_PolicyPatchDeadlineWire pins Fleet 4.95's patch_deadline: omitted
// from create while false (Fleet Free rejects present premium fields), sent
// when true, and decoded from the response.
func TestClient_PolicyPatchDeadlineWire(t *testing.T) {
	var rawBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rawBody = string(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"policy":{"id":1,"name":"p","type":"patch","patch_deadline":true}}`))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	ctx := context.Background()

	if _, err := client.CreateTeamPolicy(ctx, 7, CreatePolicyRequest{Name: "p", Type: "patch"}); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if strings.Contains(rawBody, "patch_deadline") {
		t.Errorf("expected create body to omit patch_deadline while false, body was: %s", rawBody)
	}

	policy, err := client.CreateTeamPolicy(ctx, 7, CreatePolicyRequest{Name: "p", Type: "patch", ContinuousAutomationsEnabled: true, PatchDeadline: true})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if !strings.Contains(rawBody, `"patch_deadline":true`) {
		t.Errorf("expected create body to carry patch_deadline=true, body was: %s", rawBody)
	}
	if !policy.PatchDeadline {
		t.Error("expected patch_deadline true decoded from the response")
	}

	off := false
	if _, err := client.UpdateTeamPolicy(ctx, 7, 1, UpdatePolicyRequest{Name: "p", PatchDeadline: &off}); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if !strings.Contains(rawBody, `"patch_deadline":false`) {
		t.Errorf("expected update body to carry patch_deadline=false, body was: %s", rawBody)
	}
}

// TestClient_GetTeamPolicy_FullResponse decodes a fixture that mirrors the
// Get fleet policy example in the upstream REST API docs (rest-api.md
// lines 8362-8401) and asserts every new field flows through.
func TestClient_GetTeamPolicy_FullResponse(t *testing.T) {
	body := `{
	  "policy": {
	    "id": 43,
	    "name": "Gatekeeper enabled",
	    "query": "SELECT 1 FROM gatekeeper WHERE assessments_enabled = 1;",
	    "description": "Checks if gatekeeper is enabled on macOS devices",
	    "critical": true,
	    "type": "dynamic",
	    "author_id": 42,
	    "author_name": "John",
	    "author_email": "john@example.com",
	    "team_id": 1,
	    "resolution": "Resolution steps",
	    "platform": "darwin",
	    "created_at": "2021-12-16T14:37:37Z",
	    "updated_at": "2021-12-16T16:39:00Z",
	    "passing_host_count": 0,
	    "failing_host_count": 0,
	    "host_count_updated_at": null,
	    "calendar_events_enabled": true,
	    "conditional_access_enabled": false,
	    "fleet_maintained": false,
	    "continuous_automations_enabled": true,
	    "labels_include_any": [{"id": 11, "name": "Macs on Sonoma"}],
	    "labels_exclude_all": [{"id": 12, "name": "Kiosks"}],
	    "patch_software": {
	      "display_name": "",
	      "name": "Adobe Acrobat.app",
	      "software_title_id": 1234
	    },
	    "install_software": {
	      "name": "Adobe Acrobat.app",
	      "software_title_id": 1234
	    },
	    "run_script": {
	      "name": "Enable gatekeeper",
	      "id": 1337
	    }
	  }
	}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	policy, err := client.GetTeamPolicy(context.Background(), 1, 43)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if policy.Type != "dynamic" {
		t.Errorf("expected type 'dynamic', got: %q", policy.Type)
	}
	if !policy.CalendarEventsEnabled {
		t.Error("expected calendar_events_enabled true")
	}
	if policy.ConditionalAccessEnabled {
		t.Error("expected conditional_access_enabled false")
	}
	if policy.FleetMaintained {
		t.Error("expected fleet_maintained false")
	}
	if len(policy.LabelsIncludeAny) != 1 || policy.LabelsIncludeAny[0].Name != "Macs on Sonoma" || policy.LabelsIncludeAny[0].ID != 11 {
		t.Errorf("expected labels_include_any [{id:11,name:\"Macs on Sonoma\"}], got: %+v", policy.LabelsIncludeAny)
	}
	if len(policy.LabelsExcludeAll) != 1 || policy.LabelsExcludeAll[0].Name != "Kiosks" || policy.LabelsExcludeAll[0].ID != 12 {
		t.Errorf("expected labels_exclude_all [{id:12,name:\"Kiosks\"}], got: %+v", policy.LabelsExcludeAll)
	}
	if !policy.ContinuousAutomationsEnabled {
		t.Error("expected continuous_automations_enabled true")
	}
	if policy.InstallSoftware == nil || policy.InstallSoftware.SoftwareTitleID != 1234 {
		t.Errorf("expected install_software.software_title_id 1234, got: %+v", policy.InstallSoftware)
	}
	if policy.RunScript == nil || policy.RunScript.ID != 1337 {
		t.Errorf("expected run_script.id 1337, got: %+v", policy.RunScript)
	}
	if policy.PatchSoftware == nil || policy.PatchSoftware.SoftwareTitleID != 1234 {
		t.Errorf("expected patch_software.software_title_id 1234, got: %+v", policy.PatchSoftware)
	}
}

func TestClient_ListPoliciesByInstallSoftwareTitleID_Global(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/global/policies" {
			t.Errorf("expected global policies path, got: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ListPoliciesResponse{
			Policies: []Policy{
				{ID: 1, Name: "No automation"},
				{ID: 2, Name: "Installs Other", InstallSoftware: &PolicyAutomationSoftware{SoftwareTitleID: 99}},
				{ID: 3, Name: "Installs Target A", InstallSoftware: &PolicyAutomationSoftware{SoftwareTitleID: 42}},
				{ID: 4, Name: "Installs Target B", InstallSoftware: &PolicyAutomationSoftware{SoftwareTitleID: 42}},
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	matches, err := client.ListPoliciesByInstallSoftwareTitleID(context.Background(), 42, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got: %d (%+v)", len(matches), matches)
	}
	if matches[0].ID != 3 || matches[1].ID != 4 {
		t.Errorf("expected policy IDs [3, 4], got: [%d, %d]", matches[0].ID, matches[1].ID)
	}
}

func TestClient_ListPoliciesByInstallSoftwareTitleID_Team(t *testing.T) {
	var sawTeamPath bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/fleet/fleets/7/policies" {
			sawTeamPath = true
		} else {
			t.Errorf("expected team policies path, got: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ListPoliciesResponse{
			Policies: []Policy{
				{ID: 10, Name: "Installs Target", InstallSoftware: &PolicyAutomationSoftware{SoftwareTitleID: 42}},
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	teamID := 7
	matches, err := client.ListPoliciesByInstallSoftwareTitleID(context.Background(), 42, &teamID)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if !sawTeamPath {
		t.Error("expected ListPoliciesByInstallSoftwareTitleID to hit the team-scoped endpoint")
	}
	if len(matches) != 1 || matches[0].ID != 10 {
		t.Errorf("expected one match with ID 10, got: %+v", matches)
	}
}

// TestClient_ListPoliciesByInstallSoftwareTitleID_ListsWholeScope pins the
// pagination contract of /global/policies as probed against a live Fleet 4.90
// server: sending no pagination parameters returns every policy in the scope,
// and the response carries no meta envelope at all.
//
// Both halves matter. The helper must send no per_page — opting into a page
// size is what makes Fleet truncate — and it must not depend on
// meta.has_next_results, which Fleet never sends on this endpoint. An earlier
// implementation did both: it requested per_page=100 and then stopped because
// meta was nil, silently capping results at 100 policies. The mock therefore
// serves more than that former cap and asserts the match beyond it is found.
func TestClient_ListPoliciesByInstallSoftwareTitleID_ListsWholeScope(t *testing.T) {
	const totalPolicies = 150

	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/api/v1/fleet/global/policies" {
			t.Errorf("expected /global/policies, got %s", r.URL.Path)
		}
		// Fleet only truncates when the caller opts into a page size, so the
		// helper must send neither parameter.
		if got := r.URL.Query().Get("per_page"); got != "" {
			t.Errorf("expected no per_page parameter, got per_page=%s", got)
		}
		if got := r.URL.Query().Get("page"); got != "" {
			t.Errorf("expected no page parameter, got page=%s", got)
		}

		// One unpaginated response holding the whole scope, with no meta key —
		// exactly what the live server returns.
		policies := make([]Policy, 0, totalPolicies)
		for i := 1; i <= totalPolicies; i++ {
			p := Policy{ID: i, Name: fmt.Sprintf("Policy %d", i)}
			// Two matches: one inside the former 100-item cap, one past it.
			if i == 2 || i == 130 {
				p.InstallSoftware = &PolicyAutomationSoftware{SoftwareTitleID: 42}
			} else if i%3 == 0 {
				p.InstallSoftware = &PolicyAutomationSoftware{SoftwareTitleID: 99}
			}
			policies = append(policies, p)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ListPoliciesResponse{Policies: policies})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	matches, err := client.ListPoliciesByInstallSoftwareTitleID(context.Background(), 42, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if requests != 1 {
		t.Errorf("expected exactly 1 request, got %d", requests)
	}
	wantIDs := []int{2, 130}
	gotIDs := make([]int, len(matches))
	for i, p := range matches {
		gotIDs[i] = p.ID
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Errorf("expected matches %v, got %v", wantIDs, gotIDs)
	}
}

// TestClient_ListPolicies_SendsNoPaginationParams pins the same contract on the
// method the fleetdm_policies data source uses. Supplying per_page would
// truncate the listing to that page size, and supplying page alone would opt
// into Fleet's 20-item default, so the correct request carries neither.
func TestClient_ListPolicies_SendsNoPaginationParams(t *testing.T) {
	for _, tc := range []struct {
		name         string
		opts         ListPoliciesOptions
		wantPath     string
		wantPlatform string
	}{
		{
			name:     "global scope",
			opts:     ListPoliciesOptions{},
			wantPath: "/api/v1/fleet/global/policies",
		},
		{
			name:     "team scope",
			opts:     ListPoliciesOptions{TeamID: intPtr(7)},
			wantPath: "/api/v1/fleet/fleets/7/policies",
		},
		{
			name:         "platform filter is still sent",
			opts:         ListPoliciesOptions{Platform: "darwin"},
			wantPath:     "/api/v1/fleet/global/policies",
			wantPlatform: "darwin",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const totalPolicies = 48

			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.URL.Path != tc.wantPath {
					t.Errorf("expected %s, got %s", tc.wantPath, r.URL.Path)
				}
				if got := r.URL.Query().Get("per_page"); got != "" {
					t.Errorf("expected no per_page parameter, got per_page=%s", got)
				}
				if got := r.URL.Query().Get("page"); got != "" {
					t.Errorf("expected no page parameter, got page=%s", got)
				}
				if got := r.URL.Query().Get("platform"); got != tc.wantPlatform {
					t.Errorf("expected platform=%q, got %q", tc.wantPlatform, got)
				}

				policies := make([]Policy, 0, totalPolicies)
				for i := 1; i <= totalPolicies; i++ {
					policies = append(policies, Policy{ID: i, Name: fmt.Sprintf("Policy %d", i)})
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(ListPoliciesResponse{Policies: policies})
			}))
			defer server.Close()

			client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
			policies, err := client.ListPolicies(context.Background(), tc.opts)
			if err != nil {
				t.Fatalf("expected no error, got: %v", err)
			}
			if requests != 1 {
				t.Errorf("expected exactly 1 request, got %d", requests)
			}
			// Every policy the server returned must survive, not just the
			// first 20 that Fleet's default page size would have yielded.
			if len(policies) != totalPolicies {
				t.Errorf("expected %d policies, got %d", totalPolicies, len(policies))
			}
		})
	}
}

func TestClient_ListPoliciesByInstallSoftwareTitleID_NoMatches(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ListPoliciesResponse{
			Policies: []Policy{
				{ID: 1, Name: "No automation"},
				{ID: 2, Name: "Installs Other", InstallSoftware: &PolicyAutomationSoftware{SoftwareTitleID: 99}},
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	matches, err := client.ListPoliciesByInstallSoftwareTitleID(context.Background(), 42, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(matches) != 0 {
		t.Errorf("expected zero matches, got: %d", len(matches))
	}
}

// TestClient_SetPolicyInstallSoftwareTitleID_Detach verifies the helper sends
// a single-field PATCH body with software_title_id=null and no other fields.
// Critically, Fleet rejects PATCH requests that include `query` or `platform`
// on a type=patch policy (errPolicyQueryUpdated / errPolicyPlatformUpdated in
// server/fleet/policies.go), so this test also acts as a regression guard
// against a future change that reintroduces a GET-then-PATCH round-trip.
func TestClient_SetPolicyInstallSoftwareTitleID_Detach(t *testing.T) {
	var sawPatch bool
	var rawBody map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("unexpected method %s — helper must not issue any GET round-trip", r.Method)
		}
		if r.URL.Path != "/api/v1/fleet/fleets/7/policies/55" {
			t.Errorf("unexpected PATCH path: %s", r.URL.Path)
		}
		sawPatch = true
		if err := json.NewDecoder(r.Body).Decode(&rawBody); err != nil {
			t.Fatalf("decode patch body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	teamID := 7
	if err := client.SetPolicyInstallSoftwareTitleID(context.Background(), 55, &teamID, nil); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if !sawPatch {
		t.Fatal("expected a PATCH request")
	}
	if len(rawBody) != 1 {
		t.Errorf("expected single-field PATCH body, got %d fields: %v", len(rawBody), rawBody)
	}
	raw, ok := rawBody["software_title_id"]
	if !ok {
		t.Fatal("expected software_title_id field in body")
	}
	if string(raw) != "null" {
		t.Errorf("expected software_title_id=null, got: %s", raw)
	}
	// Explicit guards for the fields that Fleet rejects on type=patch policies.
	for _, forbidden := range []string{"query", "platform", "name", "description", "resolution", "critical", "calendar_events_enabled", "conditional_access_enabled", "continuous_automations_enabled", "script_id", "labels_include_any", "labels_exclude_any", "labels_include_all", "labels_exclude_all"} {
		if _, present := rawBody[forbidden]; present {
			t.Errorf("PATCH body must not include %q — Fleet's policy PATCH validator rejects %q on type=patch policies, and any other echoed field risks unintended mutation", forbidden, forbidden)
		}
	}
}

// TestClient_SetPolicyInstallSoftwareTitleID_Reattach verifies the helper
// sends software_title_id=<value> when reattaching, against the global path.
func TestClient_SetPolicyInstallSoftwareTitleID_Reattach(t *testing.T) {
	var rawBody map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("unexpected method %s — helper must not issue any GET round-trip", r.Method)
		}
		if r.URL.Path != "/api/v1/fleet/global/policies/55" {
			t.Errorf("unexpected PATCH path (expected global): %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&rawBody); err != nil {
			t.Fatalf("decode patch body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	newID := 77
	if err := client.SetPolicyInstallSoftwareTitleID(context.Background(), 55, nil, &newID); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(rawBody) != 1 {
		t.Errorf("expected single-field PATCH body, got %d fields: %v", len(rawBody), rawBody)
	}
	if string(rawBody["software_title_id"]) != "77" {
		t.Errorf("expected software_title_id=77, got: %s", rawBody["software_title_id"])
	}
}

// TestClient_ListPoliciesByPatchSoftwareTitleID_Global verifies that the
// helper filters on Policy.PatchSoftware (not InstallSoftware), and ignores
// policies that don't reference the target title or have only install_software
// attached.
func TestClient_ListPoliciesByPatchSoftwareTitleID_Global(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/global/policies" {
			t.Errorf("expected global policies path, got: %s", r.URL.Path)
		}
		// The patch helper shares the whole-scope contract: no pagination
		// parameters, so Fleet returns every policy.
		if r.URL.Query().Has("page") || r.URL.Query().Has("per_page") {
			t.Errorf("expected no pagination params, got: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ListPoliciesResponse{
			Policies: []Policy{
				{ID: 1, Name: "No automation"},
				{ID: 2, Name: "Install only", InstallSoftware: &PolicyAutomationSoftware{SoftwareTitleID: 42}},
				{ID: 3, Name: "Patch other", PatchSoftware: &PolicyAutomationPatchSoftware{SoftwareTitleID: 99}},
				{ID: 4, Name: "Patch target A", PatchSoftware: &PolicyAutomationPatchSoftware{SoftwareTitleID: 42}},
				{ID: 5, Name: "Patch target B", PatchSoftware: &PolicyAutomationPatchSoftware{SoftwareTitleID: 42}},
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	matches, err := client.ListPoliciesByPatchSoftwareTitleID(context.Background(), 42, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches (4 and 5), got: %d (%+v)", len(matches), matches)
	}
	if matches[0].ID != 4 || matches[1].ID != 5 {
		t.Errorf("expected policy IDs [4, 5], got: [%d, %d]", matches[0].ID, matches[1].ID)
	}
}

// TestClient_ListPoliciesByPatchSoftwareTitleID_FallbackInstallSoftware
// verifies the fallback path: when Fleet's list response omits the
// `patch_software` block on a type=patch policy (a documented Fleet
// behavior — see mapPatchSoftware in the policy resource), the helper
// still recognizes the policy via the always-echoed install_software
// field. Without this fallback, detachPoliciesBeforeTitleDelete would
// miss the policy and Fleet would 409 on DeleteSoftwarePackage with
// "This software has a patch policy".
func TestClient_ListPoliciesByPatchSoftwareTitleID_FallbackInstallSoftware(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ListPoliciesResponse{
			Policies: []Policy{
				// type=patch policy with NO patch_software echoed — Fleet
				// sometimes omits it; install_software is always present.
				{ID: 11, Name: "Patch via install fallback", Type: "patch", InstallSoftware: &PolicyAutomationSoftware{SoftwareTitleID: 42}},
				// type=patch policy that DOES echo patch_software.
				{ID: 12, Name: "Patch explicit", Type: "patch", PatchSoftware: &PolicyAutomationPatchSoftware{SoftwareTitleID: 42}},
				// type=dynamic install_software policy — must NOT match here.
				{ID: 13, Name: "Install only (dynamic)", Type: "dynamic", InstallSoftware: &PolicyAutomationSoftware{SoftwareTitleID: 42}},
				// Different title.
				{ID: 14, Name: "Patch other title", Type: "patch", PatchSoftware: &PolicyAutomationPatchSoftware{SoftwareTitleID: 99}},
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	matches, err := client.ListPoliciesByPatchSoftwareTitleID(context.Background(), 42, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches (id 11 via fallback, id 12 explicit), got %d: %+v", len(matches), matches)
	}
	gotIDs := []int{matches[0].ID, matches[1].ID}
	wantIDs := []int{11, 12}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Errorf("expected ids %v, got %v", wantIDs, gotIDs)
	}
}

// TestClient_ListPoliciesByPatchSoftwareTitleID_Team verifies team scoping
// hits the team-scoped endpoint.
func TestClient_ListPoliciesByPatchSoftwareTitleID_Team(t *testing.T) {
	var sawTeamPath bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/fleet/fleets/7/policies" {
			sawTeamPath = true
		} else {
			t.Errorf("expected team policies path, got: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ListPoliciesResponse{
			Policies: []Policy{
				{ID: 10, Name: "Patch", PatchSoftware: &PolicyAutomationPatchSoftware{SoftwareTitleID: 42}},
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	teamID := 7
	matches, err := client.ListPoliciesByPatchSoftwareTitleID(context.Background(), 42, &teamID)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if !sawTeamPath {
		t.Error("expected ListPoliciesByPatchSoftwareTitleID to hit the team-scoped endpoint")
	}
	if len(matches) != 1 || matches[0].ID != 10 {
		t.Errorf("expected one match with ID 10, got: %+v", matches)
	}
}

// TestClient_SetPolicyPatchSoftwareTitleID_Detach verifies the helper sends
// a single-field PATCH body with patch_software_title_id=null and no other
// fields — Fleet's PATCH semantics treat absent fields as "no change", so
// the minimal body is enough to detach without round-tripping every field.
func TestClient_SetPolicyPatchSoftwareTitleID_Detach(t *testing.T) {
	var sawPatch bool
	var rawBody map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("unexpected method %s", r.Method)
		}
		if r.URL.Path != "/api/v1/fleet/fleets/7/policies/55" {
			t.Errorf("unexpected PATCH path: %s", r.URL.Path)
		}
		sawPatch = true
		if err := json.NewDecoder(r.Body).Decode(&rawBody); err != nil {
			t.Fatalf("decode patch body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	teamID := 7
	if err := client.SetPolicyPatchSoftwareTitleID(context.Background(), 55, &teamID, nil); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if !sawPatch {
		t.Fatal("expected a PATCH request")
	}
	if len(rawBody) != 1 {
		t.Errorf("expected single-field PATCH body, got %d fields: %v", len(rawBody), rawBody)
	}
	raw, ok := rawBody["patch_software_title_id"]
	if !ok {
		t.Fatal("expected patch_software_title_id field in body")
	}
	if string(raw) != "null" {
		t.Errorf("expected patch_software_title_id=null, got: %s", raw)
	}
}

// TestClient_SetPolicyPatchSoftwareTitleID_Reattach verifies the helper
// sends patch_software_title_id=<value> when reattaching.
func TestClient_SetPolicyPatchSoftwareTitleID_Reattach(t *testing.T) {
	var rawBody map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/global/policies/55" {
			t.Errorf("unexpected PATCH path (expected global): %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&rawBody); err != nil {
			t.Fatalf("decode patch body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	newID := 77
	if err := client.SetPolicyPatchSoftwareTitleID(context.Background(), 55, nil, &newID); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if string(rawBody["patch_software_title_id"]) != "77" {
		t.Errorf("expected patch_software_title_id=77, got: %s", rawBody["patch_software_title_id"])
	}
}

// TestClient_PolicyPackageAndProfileWire pins the wire shape of the Fleet
// 4.92 software_package_id and profile_uuid fields on create and update: a
// value is sent as-is, an explicit zero value is sent to clear, and nil
// leaves the key off the body entirely.
func TestClient_PolicyPackageAndProfileWire(t *testing.T) {
	cases := []struct {
		name       string
		packageID  *int64
		profile    *string
		wantKeys   map[string]string
		absentKeys []string
	}{
		{
			name:      "set",
			packageID: new(int64(77)),
			profile:   new("a1b2c3d4-profile"),
			wantKeys: map[string]string{
				"software_package_id": "77",
				"profile_uuid":        `"a1b2c3d4-profile"`,
			},
		},
		{
			name:      "cleared",
			packageID: new(int64(0)),
			profile:   new(""),
			wantKeys: map[string]string{
				"software_package_id": "0",
				"profile_uuid":        `""`,
			},
		},
		{
			name:       "omitted",
			absentKeys: []string{"software_package_id", "profile_uuid"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var bodies []map[string]json.RawMessage
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("failed to decode request body: %v", err)
				}
				bodies = append(bodies, body)
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(CreatePolicyResponse{Policy: Policy{ID: 5, Name: "p"}})
			}))
			defer server.Close()

			client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
			ctx := context.Background()
			if _, err := client.CreateTeamPolicy(ctx, 1, CreatePolicyRequest{
				Name: "p", Query: "SELECT 1;", SoftwarePackageID: tc.packageID, ProfileUUID: tc.profile,
			}); err != nil {
				t.Fatalf("create: %v", err)
			}
			if _, err := client.UpdateTeamPolicy(ctx, 1, 5, UpdatePolicyRequest{
				Name: "p", Query: "SELECT 1;", SoftwarePackageID: tc.packageID, ProfileUUID: tc.profile,
			}); err != nil {
				t.Fatalf("update: %v", err)
			}

			if len(bodies) != 2 {
				t.Fatalf("expected 2 requests, got %d", len(bodies))
			}
			for i, body := range bodies {
				for key, want := range tc.wantKeys {
					if got := string(body[key]); got != want {
						t.Errorf("request %d: expected %s=%s, got %q", i, key, want, got)
					}
				}
				for _, key := range tc.absentKeys {
					if _, ok := body[key]; ok {
						t.Errorf("request %d: expected %s to be absent, body: %v", i, key, body)
					}
				}
			}
		})
	}
}

// TestClient_GetTeamPolicy_PackageAndProfileEcho covers the Fleet 4.92
// echoes: install_software.software_package_id (under either the new key or
// the legacy software_installer_id key) and resend_configuration_profile.
func TestClient_GetTeamPolicy_PackageAndProfileEcho(t *testing.T) {
	cases := []struct {
		name        string
		install     string
		wantPackage *int64
	}{
		{"new key", `{"name":"App","software_title_id":12,"software_package_id":34}`, new(int64(34))},
		{"legacy key", `{"name":"App","software_title_id":12,"software_installer_id":35}`, new(int64(35))},
		{"both keys prefer new", `{"name":"App","software_title_id":12,"software_package_id":34,"software_installer_id":35}`, new(int64(34))},
		{"vpp title has no package", `{"name":"App","software_title_id":12}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"policy":{"id":1,"name":"p","team_id":1,"install_software":%s,
				"resend_configuration_profile":{"profile_uuid":"a1b2c3d4-profile","name":"Wi-Fi"}}}`, tc.install)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()

			client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
			policy, err := client.GetTeamPolicy(context.Background(), 1, 1)
			if err != nil {
				t.Fatalf("expected no error, got: %v", err)
			}
			if policy.InstallSoftware == nil || policy.InstallSoftware.SoftwareTitleID != 12 || policy.InstallSoftware.Name != "App" {
				t.Fatalf("unexpected install_software: %+v", policy.InstallSoftware)
			}
			got := policy.InstallSoftware.SoftwarePackageID
			if (got == nil) != (tc.wantPackage == nil) || (got != nil && *got != *tc.wantPackage) {
				t.Errorf("software_package_id: want %v, got %v", tc.wantPackage, got)
			}
			if p := policy.ResendConfigurationProfile; p == nil || p.ProfileUUID != "a1b2c3d4-profile" || p.Name != "Wi-Fi" {
				t.Errorf("unexpected resend_configuration_profile: %+v", p)
			}
		})
	}
}
