package fleetdm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestClient_ServerVersion_retriesTransientFailures(t *testing.T) {
	status, calls := http.StatusInternalServerError, 0
	client := versionServer(t, &status, "5.0.0", &calls)
	ctx := context.Background()

	if _, err := client.ServerVersion(ctx); err == nil {
		t.Fatal("expected an error on 500")
	}
	// Within versionRetryAfter the failure is reused, not looked up again.
	status = http.StatusOK
	if _, err := client.ServerVersion(ctx); err == nil || calls != 1 {
		t.Fatalf("a recent failure should be reused (err %v, calls %d)", err, calls)
	}
	client.versionRetryAfter = 0
	for range 3 {
		v, err := client.ServerVersion(ctx)
		if err != nil || v != "5.0.0" {
			t.Fatalf("ServerVersion = %q, %v", v, err)
		}
	}
	if calls != 2 {
		t.Errorf("expected the 500 to be retried and the success cached (2 calls), got %d", calls)
	}
}

func TestClient_ServerVersion_cachesRefusals(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound} {
		status, calls := code, 0
		client := versionServer(t, &status, "5.0.0", &calls)
		for range 3 {
			if _, err := client.ServerVersion(context.Background()); err == nil {
				t.Fatalf("%d: expected an error", code)
			}
		}
		if calls != 1 {
			t.Errorf("%d: a refusal should be looked up once, got %d calls", code, calls)
		}
	}
}

// The server's version wins over the override, so a wrong override can't
// send Fleet 5 requests to a Fleet 4 server (or the reverse).
func TestClient_ServerVersion_serverWinsOverOverride(t *testing.T) {
	status, calls := http.StatusOK, 0
	client := versionServer(t, &status, "4.95.0", &calls)
	client.serverVersionOverride = "5.0.0"
	if client.isFleet5(context.Background()) {
		t.Fatal("isFleet5 = true; the server reports 4.95.0")
	}
}

func TestClient_ServerVersion_overrideIsFallback(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusInternalServerError} {
		status, calls := code, 0
		client := versionServer(t, &status, "", &calls)
		client.serverVersionOverride = "5.0.0"
		if !client.isFleet5(context.Background()) {
			t.Errorf("%d: isFleet5 = false; want the 5.0.0 override", code)
		}
		if client.versionUnknown.Load() {
			t.Errorf("%d: the override makes the version known", code)
		}
	}
	// A reported version that says nothing about the major is unusable too.
	status, calls := http.StatusOK, 0
	client := versionServer(t, &status, "0.0.0", &calls)
	client.serverVersionOverride = "5.0.0"
	for range 2 {
		if !client.isFleet5(context.Background()) {
			t.Error("isFleet5 = false for a dev build with a 5.0.0 override")
		}
	}
	if calls != 1 {
		t.Errorf("an unusable version should be looked up once, got %d calls", calls)
	}
}

func TestClient_isFleet5(t *testing.T) {
	cases := []struct {
		version     string
		want        bool
		wantUnknown bool
	}{
		{"4.95.0", false, false},
		{"5.0.0", true, false},
		{"v5.1.0-rc1", true, false},
		{"6.0.0", true, false},
		{"0.0.0", false, true}, // dev build: assumed Fleet 4
		{"dev", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.version, func(t *testing.T) {
			status, calls := http.StatusOK, 0
			client := versionServer(t, &status, tc.version, &calls)
			if got := client.isFleet5(context.Background()); got != tc.want {
				t.Errorf("isFleet5 = %v, want %v", got, tc.want)
			}
			if client.versionUnknown.Load() != tc.wantUnknown {
				t.Errorf("versionUnknown = %v, want %v", client.versionUnknown.Load(), tc.wantUnknown)
			}
		})
	}
}

// An unreadable version keeps the Fleet 4 behaviour, so a token that can't
// read /version works against Fleet 4 as it did before Fleet 5 support.
func TestClient_isFleet5_unreadableVersionAssumesFleet4(t *testing.T) {
	status, calls := http.StatusForbidden, 0
	client := versionServer(t, &status, "", &calls)
	if client.isFleet5(context.Background()) {
		t.Fatal("isFleet5 = true for an unreadable version; want false")
	}
	if !client.versionUnknown.Load() {
		t.Error("versionUnknown should record the assumption")
	}
}

func TestClient_upgradeHint(t *testing.T) {
	body := []byte(`{"message":"Gone","errors":[{"name":"base","reason":"see https://fleetdm.com/learn-more-about/fleet-5-upgrade"}]}`)
	cases := []struct {
		name     string
		unknown  bool
		status   int
		body     []byte
		wantHint bool
	}{
		{"unknown version, Fleet 5 rejection", true, http.StatusGone, body, true},
		{"unknown version, 422", true, http.StatusUnprocessableEntity, body, true},
		{"known version", false, http.StatusGone, body, false},
		{"unrelated 422", true, http.StatusUnprocessableEntity, []byte(`{"message":"Validation Failed"}`), false},
		{"other status", true, http.StatusBadRequest, body, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &Client{}
			client.versionUnknown.Store(tc.unknown)
			e := client.apiError(tc.status, tc.body)
			if got := strings.Contains(e.Error(), "server_version"); got != tc.wantHint {
				t.Errorf("hint present = %v, want %v: %s", got, tc.wantHint, e.Error())
			}
		})
	}
}

func TestClient_fleetIDKey(t *testing.T) {
	for version, want := range map[string]string{"4.95.0": "team_id", "5.0.0": "fleet_id"} {
		client, err := NewClient(ClientConfig{ServerAddress: "https://fleet.invalid", APIKey: "k", pinVersion: version})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		if got := client.fleetIDKey(context.Background()); got != want {
			t.Errorf("%s: fleetIDKey = %q; want %q", version, got, want)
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

// A 410 or 422 from /version must not deadlock: building that error reads the
// version state the lookup is holding.
func TestClient_isFleet5_versionRejectedDoesNotHang(t *testing.T) {
	for _, code := range []int{http.StatusGone, http.StatusUnprocessableEntity} {
		status, calls := code, 0
		client := versionServer(t, &status, "", &calls)
		done := make(chan bool, 1)
		go func() { done <- client.isFleet5(context.Background()) }()
		select {
		case got := <-done:
			if got {
				t.Errorf("%d: isFleet5 = true; want the Fleet 4 assumption", code)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%d: isFleet5 hung on a rejected version lookup", code)
		}
	}
}

// A later successful lookup clears the Fleet 4 assumption a transient failure
// made, so the upgrade hint isn't added to errors from then on.
func TestClient_isFleet5_unknownClearsOnSuccess(t *testing.T) {
	status, calls := http.StatusInternalServerError, 0
	client := versionServer(t, &status, "5.0.0", &calls)
	if client.isFleet5(context.Background()) || !client.versionUnknown.Load() {
		t.Fatal("a failed lookup should assume Fleet 4 and record it")
	}
	client.versionRetryAfter = 0
	status = http.StatusOK
	if !client.isFleet5(context.Background()) {
		t.Fatal("isFleet5 = false after the lookup succeeded")
	}
	if client.versionUnknown.Load() {
		t.Error("versionUnknown should clear once the version is known")
	}
}

// Only a Fleet 5 version the server itself reported counts, not any cached
// version and not the override.
func TestClient_fleet5FromServer(t *testing.T) {
	for version, want := range map[string]bool{"": false, "4.95.0": false, "5.0.0": true, "6.1.0": true} {
		client := &Client{cachedVersion: version, serverVersionOverride: "5.0.0"}
		if got := client.fleet5FromServer(); got != want {
			t.Errorf("fleet5FromServer with cached %q = %v, want %v", version, got, want)
		}
	}
}
