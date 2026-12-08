package fleetdm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClient_GetVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/version" {
			t.Errorf("expected path '/api/v1/fleet/version', got: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("expected method GET, got: %s", r.Method)
		}

		resp := VersionInfo{
			Version:   "4.50.0",
			Branch:    "main",
			Revision:  "abc123",
			GoVersion: "go1.21.0",
			BuildDate: "2024-01-15T10:00:00Z",
			BuildUser: "builder",
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{
		ServerAddress: server.URL,
		APIKey:        "test-api-key",
		VerifyTLS:     false,
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	version, err := client.GetVersion(context.Background())
	if err != nil {
		t.Fatalf("failed to get version: %v", err)
	}

	if version.Version != "4.50.0" {
		t.Errorf("expected version '4.50.0', got: %s", version.Version)
	}
	if version.Branch != "main" {
		t.Errorf("expected branch 'main', got: %s", version.Branch)
	}
	if version.Revision != "abc123" {
		t.Errorf("expected revision 'abc123', got: %s", version.Revision)
	}
	if version.GoVersion != "go1.21.0" {
		t.Errorf("expected go_version 'go1.21.0', got: %s", version.GoVersion)
	}
	if version.BuildDate != "2024-01-15T10:00:00Z" {
		t.Errorf("expected build_date '2024-01-15T10:00:00Z', got: %s", version.BuildDate)
	}
	if version.BuildUser != "builder" {
		t.Errorf("expected build_user 'builder', got: %s", version.BuildUser)
	}
}

// versionServer serves /version with the given status and version, counting calls.
func versionServer(t *testing.T, status *int, version string, calls *int) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/version" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			return
		}
		*calls++
		if *status != http.StatusOK {
			w.WriteHeader(*status)
			_, _ = w.Write([]byte(`{"message":"forbidden"}`))
			return
		}
		json.NewEncoder(w).Encode(VersionInfo{Version: version})
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "k"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client
}

func TestClient_ServerVersion_cachesSuccessOnly(t *testing.T) {
	status, calls := http.StatusForbidden, 0
	client := versionServer(t, &status, "5.0.0", &calls)
	ctx := context.Background()

	if _, err := client.ServerVersion(ctx); err == nil {
		t.Fatal("expected an error on 403")
	}
	status = http.StatusOK
	for range 3 {
		v, err := client.ServerVersion(ctx)
		if err != nil || v != "5.0.0" {
			t.Fatalf("ServerVersion = %q, %v", v, err)
		}
	}
	if calls != 2 {
		t.Errorf("expected the failed lookup to be retried and the success cached (2 calls), got %d", calls)
	}
}

func TestClient_ServerVersion_overrideSkipsLookup(t *testing.T) {
	status, calls := http.StatusOK, 0
	client := versionServer(t, &status, "5.0.0", &calls)
	client.serverVersionOverride = "4.95.0"

	five, err := client.isFleet5(context.Background())
	if err != nil || five {
		t.Fatalf("isFleet5 = %v, %v; want false from the override", five, err)
	}
	if calls != 0 {
		t.Errorf("override should skip the lookup, got %d calls", calls)
	}
}

func TestClient_isFleet5(t *testing.T) {
	cases := []struct {
		version string
		want    bool
		wantErr bool
	}{
		{"4.95.0", false, false},
		{"5.0.0", true, false},
		{"v5.1.0-rc1", true, false},
		{"6.0.0", true, false},
		{"0.0.0", false, true}, // dev build: not known
		{"dev", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.version, func(t *testing.T) {
			status, calls := http.StatusOK, 0
			client := versionServer(t, &status, tc.version, &calls)
			got, err := client.isFleet5(context.Background())
			if (err != nil) != tc.wantErr {
				t.Fatalf("isFleet5 error = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("isFleet5 = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestClient_isFleet5_unreadableVersionIsAnError(t *testing.T) {
	status, calls := http.StatusForbidden, 0
	client := versionServer(t, &status, "", &calls)
	_, err := client.isFleet5(context.Background())
	if err == nil || !strings.Contains(err.Error(), "server_version") {
		t.Fatalf("expected an error pointing at server_version, got %v", err)
	}
}

func TestClient_fleetIDKey(t *testing.T) {
	for version, want := range map[string]string{"4.95.0": "team_id", "5.0.0": "fleet_id"} {
		client, err := NewClient(ClientConfig{ServerAddress: "https://fleet.invalid", APIKey: "k", ServerVersion: version})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		got, err := client.fleetIDKey(context.Background())
		if err != nil || got != want {
			t.Errorf("%s: fleetIDKey = %q, %v; want %q", version, got, err, want)
		}
	}
}

func TestNewClient_rejectsInvalidServerVersion(t *testing.T) {
	for _, v := range []string{"five", "5", "0.1.0"} {
		if _, err := NewClient(ClientConfig{ServerAddress: "https://fleet.invalid", APIKey: "k", ServerVersion: v}); err == nil {
			t.Errorf("expected %q to be rejected", v)
		}
	}
}
