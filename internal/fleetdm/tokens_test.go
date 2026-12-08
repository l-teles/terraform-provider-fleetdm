package fleetdm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListABMTokens(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/ab_tokens" {
			t.Errorf("Expected path /api/v1/fleet/ab_tokens, got %s", r.URL.Path)
		}
		if r.Method != "GET" {
			t.Errorf("Expected GET method, got %s", r.Method)
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"ab_tokens": []map[string]interface{}{
				{
					"id":       1,
					"apple_id": "admin@example.com",
					"org_name": "Test Corp",
				},
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-token",
		VerifyTLS:     false,
	})
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	tokens, err := client.ListABMTokens(context.Background())
	if err != nil {
		t.Fatalf("ListABMTokens failed: %v", err)
	}

	if len(tokens) != 1 {
		t.Fatalf("Expected 1 ABM token, got %d", len(tokens))
	}

	if tokens[0].AppleID != "admin@example.com" {
		t.Errorf("Expected apple_id 'admin@example.com', got '%s'", tokens[0].AppleID)
	}

	if tokens[0].OrganizationName != "Test Corp" {
		t.Errorf("Expected org_name 'Test Corp', got '%s'", tokens[0].OrganizationName)
	}
}

func TestListABMTokensLegacyKeyOnNewPath(t *testing.T) {
	// A Fleet version may serve /ab_tokens but still respond with the legacy
	// "abm_tokens" key; the client must decode either.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/ab_tokens" {
			t.Errorf("Expected path /api/v1/fleet/ab_tokens, got %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"abm_tokens": []map[string]interface{}{
				{"id": 1, "apple_id": "admin@example.com", "org_name": "Test Corp"},
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-token",
		VerifyTLS:     false,
	})
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	tokens, err := client.ListABMTokens(context.Background())
	if err != nil {
		t.Fatalf("ListABMTokens failed: %v", err)
	}
	if len(tokens) != 1 || tokens[0].OrganizationName != "Test Corp" {
		t.Fatalf("Expected 1 token for 'Test Corp', got %+v", tokens)
	}
}

func TestListABMTokensFallbackToLegacyPath(t *testing.T) {
	// Fleet < 4.87 has no /ab_tokens; the client must fall back to /abm_tokens.
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		switch r.URL.Path {
		case "/api/v1/fleet/ab_tokens":
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]interface{}{"message": "Resource Not Found"})
		case "/api/v1/fleet/abm_tokens":
			json.NewEncoder(w).Encode(map[string]interface{}{
				"abm_tokens": []map[string]interface{}{
					{"id": 2, "apple_id": "legacy@example.com", "org_name": "Legacy Corp"},
				},
			})
		default:
			t.Errorf("Unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-token",
		VerifyTLS:     false,
	})
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	tokens, err := client.ListABMTokens(context.Background())
	if err != nil {
		t.Fatalf("ListABMTokens failed: %v", err)
	}
	if len(tokens) != 1 || tokens[0].OrganizationName != "Legacy Corp" {
		t.Fatalf("Expected 1 token for 'Legacy Corp', got %+v", tokens)
	}
	want := []string{"/api/v1/fleet/ab_tokens", "/api/v1/fleet/abm_tokens"}
	if len(requests) != 2 || requests[0] != want[0] || requests[1] != want[1] {
		t.Errorf("Expected request order %v, got %v", want, requests)
	}
}

func TestListABMTokensBothPathsNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{"message": "Resource Not Found"})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-token",
		VerifyTLS:     false,
	})
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	if _, err := client.ListABMTokens(context.Background()); err == nil {
		t.Fatal("Expected error when both endpoints return 404, got nil")
	}
}

func TestListVPPTokens(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/vpp_tokens" {
			t.Errorf("Expected path /api/v1/fleet/vpp_tokens, got %s", r.URL.Path)
		}
		if r.Method != "GET" {
			t.Errorf("Expected GET method, got %s", r.Method)
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"vpp_tokens": []map[string]interface{}{
				{
					"id":       1,
					"org_name": "VPP Corp",
					"location": "US",
				},
				{
					"id":       2,
					"org_name": "VPP Corp EU",
					"location": "EU",
				},
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-token",
		VerifyTLS:     false,
	})
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	tokens, err := client.ListVPPTokens(context.Background())
	if err != nil {
		t.Fatalf("ListVPPTokens failed: %v", err)
	}

	if len(tokens) != 2 {
		t.Fatalf("Expected 2 VPP tokens, got %d", len(tokens))
	}

	if tokens[0].OrganizationName != "VPP Corp" {
		t.Errorf("Expected org_name 'VPP Corp', got '%s'", tokens[0].OrganizationName)
	}

	if tokens[1].Location != "EU" {
		t.Errorf("Expected location 'EU', got '%s'", tokens[1].Location)
	}
}

// TestListVPPTokens_495Shape decodes Fleet's VPPTokenDB as 4.95 serializes it:
// team tuples keyed `team_id`, plus `country_code` and `created_at`.
func TestListVPPTokens_495Shape(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"vpp_tokens":[
			{"id":3,"org_name":"Example Org","location":"Example Unit","renew_date":"2030-01-01T00:00:00Z",
			 "country_code":"us","created_at":"2026-01-01T00:00:00Z",
			 "teams":[{"team_id":0,"name":"No team"},{"team_id":7,"name":"Workstations"}],
			 "fleets":[{"fleet_id":0,"name":"No team"},{"fleet_id":7,"name":"Workstations"}]},
			{"id":4,"org_name":"Example Org","location":"Other Unit","renew_date":"2030-01-01T00:00:00Z","teams":[]},
			{"id":5,"org_name":"Example Org","location":"Unassigned","renew_date":"2030-01-01T00:00:00Z","teams":null}
		]}`))
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-token"})
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	tokens, err := client.ListVPPTokens(context.Background())
	if err != nil {
		t.Fatalf("ListVPPTokens failed: %v", err)
	}
	if len(tokens) != 3 {
		t.Fatalf("expected 3 tokens, got %d", len(tokens))
	}
	got := tokens[0]
	if got.CountryCode != "us" || got.CreatedAt != "2026-01-01T00:00:00Z" {
		t.Errorf("country_code/created_at not decoded: %+v", got)
	}
	if len(got.Teams) != 2 || got.Teams[1].ID != 7 || got.Teams[1].Name != "Workstations" || got.Teams[0].ID != 0 {
		t.Errorf("teams not decoded from team_id: %+v", got.Teams)
	}
	if tokens[1].Teams == nil || len(tokens[1].Teams) != 0 {
		t.Errorf("all-teams token must decode as an empty, non-nil list: %#v", tokens[1].Teams)
	}
	if tokens[2].Teams != nil {
		t.Errorf("unassigned token must decode as nil teams: %#v", tokens[2].Teams)
	}
}

func TestABMToken_decodesDefaultFleets(t *testing.T) {
	// Fleet 0 is "Unassigned" on Fleet 5 and "No team" before; the name is kept as sent.
	cases := map[string]struct{ body, unassigned string }{
		// Fleet 5 sends only the fleet objects.
		"fleet5": {`{"id":1,"macos_fleet":{"name":"Workstations","fleet_id":7},"ios_fleet":{"name":"Unassigned","fleet_id":0},"ipados_fleet":{"name":"Tablets","fleet_id":9}}`, "Unassigned"},
		// Fleet 4 sends the team objects (and, from 4.90, a fleet copy).
		"fleet4": {`{"id":1,"macos_team":{"name":"Workstations","team_id":7},"ios_team":{"name":"No team","team_id":0},"ipados_team":{"name":"Tablets","team_id":9}}`, "No team"},
	}
	for name, c := range cases {
		body := c.body
		var tok ABMToken
		if err := json.Unmarshal([]byte(body), &tok); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if tok.ID != 1 || tok.MacOSTeamID == nil || *tok.MacOSTeamID != 7 || tok.MacOSTeamName != "Workstations" ||
			tok.IOSTeamID == nil || *tok.IOSTeamID != 0 || tok.IOSTeamName != c.unassigned ||
			tok.IPadOSTeamID == nil || *tok.IPadOSTeamID != 9 || tok.IPadOSTeamName != "Tablets" {
			t.Errorf("%s: decoded %+v", name, tok)
		}
	}

	var none ABMToken
	if err := json.Unmarshal([]byte(`{"id":2}`), &none); err != nil {
		t.Fatal(err)
	}
	if none.MacOSTeamID != nil || none.MacOSTeamName != "" {
		t.Errorf("a token without default fleets must decode them as unset, got %+v", none)
	}
}

func TestVPPToken_decodesFleets(t *testing.T) {
	var toks []VPPToken
	body := `[
		{"id":1,"fleets":[{"fleet_id":0,"name":"Unassigned"},{"fleet_id":7,"name":"Workstations"}]},
		{"id":2,"teams":[{"team_id":0,"name":"No team"},{"team_id":7,"name":"Workstations"}]},
		{"id":3,"fleets":[]},
		{"id":4,"fleets":null},
		{"id":5}
	]`
	if err := json.Unmarshal([]byte(body), &toks); err != nil {
		t.Fatal(err)
	}
	if got := toks[0].Teams; len(got) != 2 || got[0].ID != 0 || got[0].Name != "Unassigned" || got[1].ID != 7 {
		t.Errorf("Fleet 5 fleets: %+v", got)
	}
	if got := toks[1].Teams; len(got) != 2 || got[0].ID != 0 || got[0].Name != "No team" || got[1].ID != 7 {
		t.Errorf("Fleet 4 teams: %+v", got)
	}
	if toks[2].Teams == nil || len(toks[2].Teams) != 0 {
		t.Errorf("[] (all fleets) must stay an empty, non-nil list: %#v", toks[2].Teams)
	}
	if toks[3].Teams != nil || toks[4].Teams != nil {
		t.Errorf("null or absent (no fleet) must stay nil: %#v %#v", toks[3].Teams, toks[4].Teams)
	}
}
