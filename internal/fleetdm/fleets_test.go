package fleetdm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient_ListTeams(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets" {
			t.Errorf("Expected path '/api/v1/fleet/fleets', got '%s'", r.URL.Path)
		}
		if r.Method != "GET" {
			t.Errorf("Expected method 'GET', got '%s'", r.Method)
		}

		response := ListTeamsResponse{
			Teams: []Team{
				{ID: 1, Name: "Team 1", Description: "First team", UserCount: 5, HostCount: 10},
				{ID: 2, Name: "Team 2", Description: "Second team", UserCount: 3, HostCount: 5},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-key",
	})

	teams, err := client.ListTeams(context.Background(), 0, 100)
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if len(teams) != 2 {
		t.Errorf("Expected 2 teams, got: %d", len(teams))
	}

	if teams[0].Name != "Team 1" {
		t.Errorf("Expected team name 'Team 1', got: %s", teams[0].Name)
	}
}

func TestClient_GetTeam(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/1" {
			t.Errorf("Expected path '/api/v1/fleet/fleets/1', got '%s'", r.URL.Path)
		}
		if r.Method != "GET" {
			t.Errorf("Expected method 'GET', got '%s'", r.Method)
		}

		response := GetTeamResponse{
			Team: Team{ID: 1, Name: "Team 1", Description: "First team", UserCount: 5, HostCount: 10},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-key",
	})

	team, err := client.GetTeam(context.Background(), 1)
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if team.ID != 1 {
		t.Errorf("Expected team ID 1, got: %d", team.ID)
	}

	if team.Name != "Team 1" {
		t.Errorf("Expected team name 'Team 1', got: %s", team.Name)
	}
}

func TestClient_CreateTeam(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets" {
			t.Errorf("Expected path '/api/v1/fleet/fleets', got '%s'", r.URL.Path)
		}
		if r.Method != "POST" {
			t.Errorf("Expected method 'POST', got '%s'", r.Method)
		}

		var req CreateTeamRequest
		json.NewDecoder(r.Body).Decode(&req)

		response := struct {
			Team Team `json:"fleet"`
		}{
			Team: Team{ID: 1, Name: req.Name, Description: req.Description},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-key",
	})

	team, err := client.CreateTeam(context.Background(), CreateTeamRequest{
		Name:        "New Team",
		Description: "A new team",
	})
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if team.Name != "New Team" {
		t.Errorf("Expected team name 'New Team', got: %s", team.Name)
	}
}

func TestClient_UpdateTeam(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/1" {
			t.Errorf("Expected path '/api/v1/fleet/fleets/1', got '%s'", r.URL.Path)
		}
		if r.Method != "PATCH" {
			t.Errorf("Expected method 'PATCH', got '%s'", r.Method)
		}

		var req UpdateTeamRequest
		json.NewDecoder(r.Body).Decode(&req)

		response := struct {
			Team Team `json:"fleet"`
		}{
			Team: Team{ID: 1, Name: req.Name, Description: req.Description},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0",
		ServerAddress: server.URL,
		APIKey:        "test-key",
	})

	team, err := client.UpdateTeam(context.Background(), 1, UpdateTeamRequest{
		Name:        "Updated Team",
		Description: "Updated description",
	})
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if team.Name != "Updated Team" {
		t.Errorf("Expected team name 'Updated Team', got: %s", team.Name)
	}
}

func TestClient_DeleteTeam(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/1" {
			t.Errorf("Expected path '/api/v1/fleet/fleets/1', got '%s'", r.URL.Path)
		}
		if r.Method != "DELETE" {
			t.Errorf("Expected method 'DELETE', got '%s'", r.Method)
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]interface{}{})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-key",
	})

	err := client.DeleteTeam(context.Background(), 1)
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
}

func TestClient_GetTeamEnrollSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/1/secrets" {
			t.Errorf("Expected path '/api/v1/fleet/fleets/1/secrets', got '%s'", r.URL.Path)
		}
		if r.Method != "GET" {
			t.Errorf("Expected method 'GET', got '%s'", r.Method)
		}

		response := struct {
			Secrets []EnrollSecret `json:"secrets"`
		}{
			Secrets: []EnrollSecret{
				{Secret: "secret1", CreatedAt: "2024-01-01T00:00:00Z"},
				{Secret: "secret2", CreatedAt: "2024-01-02T00:00:00Z"},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-key",
	})

	secrets, err := client.GetTeamEnrollSecrets(context.Background(), 1)
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if len(secrets) != 2 {
		t.Errorf("Expected 2 secrets, got: %d", len(secrets))
	}

	if secrets[0].Secret != "secret1" {
		t.Errorf("Expected secret 'secret1', got: %s", secrets[0].Secret)
	}
}

func TestClient_ModifyTeamEnrollSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/1/secrets" {
			t.Errorf("Expected path '/api/v1/fleet/fleets/1/secrets', got '%s'", r.URL.Path)
		}
		if r.Method != "PATCH" {
			t.Errorf("Expected method 'PATCH', got '%s'", r.Method)
		}

		response := struct {
			Secrets []EnrollSecret `json:"secrets"`
		}{
			Secrets: []EnrollSecret{
				{Secret: "new-secret", CreatedAt: "2024-01-15T00:00:00Z"},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-key",
	})

	secrets, err := client.ModifyTeamEnrollSecrets(context.Background(), 1, []EnrollSecret{
		{Secret: "new-secret"},
	})
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if len(secrets) != 1 {
		t.Errorf("Expected 1 secret, got: %d", len(secrets))
	}

	if secrets[0].Secret != "new-secret" {
		t.Errorf("Expected secret 'new-secret', got: %s", secrets[0].Secret)
	}
}

func TestClient_ModifyTeamAgentOptions(t *testing.T) {
	// Key order and the top-level script_execution_timeout are both part of
	// what must reach Fleet unchanged.
	const options = `{"script_execution_timeout":600,"config":{"options":{"distributed_interval":10}}}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/fleets/1/agent_options" {
			t.Errorf("Expected path '/api/v1/fleet/fleets/1/agent_options', got '%s'", r.URL.Path)
		}
		if r.Method != "POST" {
			t.Errorf("Expected method 'POST', got '%s'", r.Method)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("failed to read request body: %v", err)
		}
		if string(body) != options {
			t.Errorf("Expected body %s, got %s", options, body)
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"fleet":{"id":1,"name":"engineering","agent_options":{"config":{"options":{"distributed_interval":10}},"script_execution_timeout":600}}}`))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-key",
	})

	team, err := client.ModifyTeamAgentOptions(context.Background(), 1, json.RawMessage(options))
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if team.AgentOptions == nil {
		t.Fatal("Expected agent options in the response, got nil")
	}
	var got map[string]interface{}
	if err := json.Unmarshal(*team.AgentOptions, &got); err != nil {
		t.Fatalf("failed to decode agent options: %v", err)
	}
	if got["script_execution_timeout"] != float64(600) {
		t.Errorf("Expected script_execution_timeout 600 to survive the round trip, got: %v", got["script_execution_timeout"])
	}
}
