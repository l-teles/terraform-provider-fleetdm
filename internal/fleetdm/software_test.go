package fleetdm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// assertFormNames applies Fleet's own three-way decode rule to a multipart
// key, so these mocks check the shape the server actually reads rather than
// whatever the client happens to send:
//
//   - want nil        → key must be absent  ("no change")
//   - want empty      → exactly one empty occurrence ("clear")
//   - want names      → one occurrence per name, in order
//
// Fleet takes r.MultipartForm.Value[key] verbatim as the name list, so
// asserting with r.FormValue (first occurrence only) would hide both a
// JSON-encoded array and a dropped name.
func assertFormNames(t *testing.T, r *http.Request, key string, want []string) {
	t.Helper()
	got, ok := r.MultipartForm.Value[key]
	switch {
	case want == nil:
		if ok {
			t.Errorf("%s: expected absent, got %q", key, got)
		}
	case !ok:
		t.Errorf("%s: expected present, got absent", key)
	case len(want) == 0:
		if len(got) != 1 || got[0] != "" {
			t.Errorf("%s: expected exactly one empty occurrence (Fleet's clear form), got %q", key, got)
		}
	case !slices.Equal(got, want):
		t.Errorf("%s: got %q, want one field per name %q", key, got, want)
	}
}

func TestClient_ListSoftwareTitles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/software/titles" {
			t.Errorf("expected path '/api/v1/fleet/software/titles', got: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("expected method GET, got: %s", r.Method)
		}

		resp := listSoftwareTitlesResponse{
			SoftwareTitles: []SoftwareTitle{
				{ID: 1, Name: "Google Chrome", Source: "programs", HostsCount: 100, VersionsCount: 5},
				{ID: 2, Name: "Firefox", Source: "programs", HostsCount: 50, VersionsCount: 3},
			},
			Count: 2,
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

	titles, count, err := client.ListSoftwareTitles(context.Background(), SoftwareTitleListOptions{})
	if err != nil {
		t.Fatalf("failed to list software titles: %v", err)
	}

	if count != 2 {
		t.Errorf("expected count 2, got: %d", count)
	}
	if len(titles) != 2 {
		t.Errorf("expected 2 software titles, got: %d", len(titles))
	}
	if titles[0].Name != "Google Chrome" {
		t.Errorf("expected first title 'Google Chrome', got: %s", titles[0].Name)
	}
}

func TestClient_GetSoftwareTitle(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/software/titles/1" {
			t.Errorf("expected path '/api/v1/fleet/software/titles/1', got: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("expected method GET, got: %s", r.Method)
		}

		resp := getSoftwareTitleResponse{
			SoftwareTitle: &SoftwareTitle{
				ID:            1,
				Name:          "Google Chrome",
				Source:        "programs",
				HostsCount:    100,
				VersionsCount: 5,
				Versions: []SoftwareTitleVersion{
					{ID: 1, Version: "120.0.0", HostsCount: 80},
					{ID: 2, Version: "119.0.0", HostsCount: 20},
				},
			},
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

	title, err := client.GetSoftwareTitle(context.Background(), 1, nil)
	if err != nil {
		t.Fatalf("failed to get software title: %v", err)
	}

	if title.ID != 1 {
		t.Errorf("expected ID 1, got: %d", title.ID)
	}
	if title.Name != "Google Chrome" {
		t.Errorf("expected name 'Google Chrome', got: %s", title.Name)
	}
	if len(title.Versions) != 2 {
		t.Errorf("expected 2 versions, got: %d", len(title.Versions))
	}
}

func TestClient_ListSoftwareVersions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/software/versions" {
			t.Errorf("expected path '/api/v1/fleet/software/versions', got: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("expected method GET, got: %s", r.Method)
		}

		resp := listSoftwareVersionsResponse{
			Software: []SoftwareVersion{
				{ID: 1, Name: "Google Chrome", Version: "120.0.0", Source: "programs", HostsCount: 80},
				{ID: 2, Name: "Google Chrome", Version: "119.0.0", Source: "programs", HostsCount: 20},
			},
			Count: 2,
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

	versions, count, err := client.ListSoftwareVersions(context.Background(), SoftwareVersionListOptions{})
	if err != nil {
		t.Fatalf("failed to list software versions: %v", err)
	}

	if count != 2 {
		t.Errorf("expected count 2, got: %d", count)
	}
	if len(versions) != 2 {
		t.Errorf("expected 2 software versions, got: %d", len(versions))
	}
	if versions[0].Version != "120.0.0" {
		t.Errorf("expected first version '120.0.0', got: %s", versions[0].Version)
	}
}

// TestClient_ListSoftwareVersionsPaginates covers Fleet 4.93+, which caps an
// unpaginated list at 10,000 rows: the client must page explicitly and keep
// going while Fleet reports more results.
func TestClient_ListSoftwareVersionsPaginates(t *testing.T) {
	var pages []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if got := q.Get("per_page"); got != "1000" {
			t.Errorf("expected per_page=1000, got %q", got)
		}
		if got := q.Get("query"); got != "chrome" {
			t.Errorf("expected the query filter on every page, got %q", got)
		}
		pages = append(pages, q.Get("page"))

		resp := listSoftwareVersionsResponse{Count: 3, Meta: &PaginationMeta{}}
		switch q.Get("page") {
		case "":
			resp.Software = []SoftwareVersion{{ID: 1}, {ID: 2}}
			resp.Meta.HasNextResults = true
		case "1":
			resp.Software = []SoftwareVersion{{ID: 3}}
			resp.Count = 99 // only the first page's count is reported
		default:
			t.Errorf("unexpected page %q", q.Get("page"))
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key"})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	versions, count, err := client.ListSoftwareVersions(context.Background(), SoftwareVersionListOptions{Query: "chrome"})
	if err != nil {
		t.Fatalf("failed to list software versions: %v", err)
	}
	if len(pages) != 2 || pages[0] != "" || pages[1] != "1" {
		t.Errorf("expected pages [\"\" \"1\"], got %q", pages)
	}
	if count != 3 {
		t.Errorf("expected count 3, got %d", count)
	}
	if len(versions) != 3 || versions[2].ID != 3 {
		t.Errorf("expected 3 versions ending with id 3, got %+v", versions)
	}
}

// TestClient_ListSoftwareVersionsRejectsRepeatedPage guards against a server
// that ignores page and keeps reporting has_next_results.
func TestClient_ListSoftwareVersionsRejectsRepeatedPage(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		json.NewEncoder(w).Encode(listSoftwareVersionsResponse{
			Software: []SoftwareVersion{{ID: 1}, {ID: 2}},
			Count:    2,
			Meta:     &PaginationMeta{HasNextResults: true},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key"})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}
	if _, _, err := client.ListSoftwareVersions(context.Background(), SoftwareVersionListOptions{}); err == nil {
		t.Fatal("expected an error for a repeated page")
	}
	if requests != 2 {
		t.Errorf("expected to stop after 2 requests, got %d", requests)
	}
}

// TestClient_ListSoftwareVersionsIgnoresLowCount keeps walking past the
// reported count, which Fleet computes with a separate query and which can
// lag the list.
func TestClient_ListSoftwareVersionsIgnoresLowCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := listSoftwareVersionsResponse{Count: 1, Meta: &PaginationMeta{}}
		if r.URL.Query().Get("page") == "" {
			resp.Software = []SoftwareVersion{{ID: 1}}
			resp.Meta.HasNextResults = true
		} else {
			resp.Software = []SoftwareVersion{{ID: 2}}
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key"})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}
	versions, _, err := client.ListSoftwareVersions(context.Background(), SoftwareVersionListOptions{})
	if err != nil {
		t.Fatalf("failed to list software versions: %v", err)
	}
	if len(versions) != 2 {
		t.Errorf("expected 2 versions, got %d", len(versions))
	}
}

func TestClient_GetSoftwareVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/software/versions/1" {
			t.Errorf("expected path '/api/v1/fleet/software/versions/1', got: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("expected method GET, got: %s", r.Method)
		}

		resp := getSoftwareVersionResponse{
			Software: &SoftwareVersion{
				ID:         1,
				Name:       "Google Chrome",
				Version:    "120.0.0",
				Source:     "programs",
				HostsCount: 80,
				Vulnerabilities: []SoftwareVulnerability{
					{CVE: "CVE-2024-1234", CISAKnownExploit: true},
				},
			},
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

	version, err := client.GetSoftwareVersion(context.Background(), 1, nil)
	if err != nil {
		t.Fatalf("failed to get software version: %v", err)
	}

	if version.ID != 1 {
		t.Errorf("expected ID 1, got: %d", version.ID)
	}
	if version.Version != "120.0.0" {
		t.Errorf("expected version '120.0.0', got: %s", version.Version)
	}
	if len(version.Vulnerabilities) != 1 {
		t.Errorf("expected 1 vulnerability, got: %d", len(version.Vulnerabilities))
	}
	if version.Vulnerabilities[0].CVE != "CVE-2024-1234" {
		t.Errorf("expected CVE 'CVE-2024-1234', got: %s", version.Vulnerabilities[0].CVE)
	}
}

func TestClient_ListSoftwareTitlesWithFilters(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("team_id") != "5" {
			t.Errorf("expected team_id=5, got: %s", query.Get("team_id"))
		}
		if query.Get("query") != "Chrome" {
			t.Errorf("expected query=Chrome, got: %s", query.Get("query"))
		}
		if query.Get("vulnerable") != "true" {
			t.Errorf("expected vulnerable=true, got: %s", query.Get("vulnerable"))
		}

		resp := listSoftwareTitlesResponse{
			SoftwareTitles: []SoftwareTitle{
				{ID: 1, Name: "Google Chrome", Source: "programs", HostsCount: 100},
			},
			Count: 1,
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{ServerVersion: "4.95.0",
		ServerAddress: server.URL,
		APIKey:        "test-api-key",
		VerifyTLS:     false,
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	teamID := 5
	titles, count, err := client.ListSoftwareTitles(context.Background(), SoftwareTitleListOptions{
		TeamID:         &teamID,
		Query:          "Chrome",
		VulnerableOnly: true,
	})
	if err != nil {
		t.Fatalf("failed to list software titles: %v", err)
	}

	if count != 1 {
		t.Errorf("expected count 1, got: %d", count)
	}
	if len(titles) != 1 {
		t.Errorf("expected 1 software title, got: %d", len(titles))
	}
}

func TestClient_DeleteSoftwarePackage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("expected DELETE request, got: %s", r.Method)
		}
		expectedPath := "/api/v1/fleet/software/titles/42/available_for_install"
		if r.URL.Path != expectedPath {
			t.Errorf("expected path %s, got: %s", expectedPath, r.URL.Path)
		}
		if r.URL.Query().Get("team_id") != "5" {
			t.Errorf("expected team_id=5, got: %s", r.URL.Query().Get("team_id"))
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 5
	err := client.DeleteSoftwarePackage(context.Background(), 42, &teamID)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_DeleteSoftwarePackage_NoTeam pins that a nil team still puts
// team_id=0 on the wire. Fleet 4.90 rejects a delete without the param
// ("Param team_id is required"), and 0 is Fleet's "No team" value —
// discovered live when the .py installer acceptance test first exercised a
// real delete of a team-less package.
func TestClient_DeleteSoftwarePackage_NoTeam(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("team_id") != "0" {
			t.Errorf("expected team_id=0 for a team-less delete, got: %q", r.URL.Query().Get("team_id"))
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	err := client.DeleteSoftwarePackage(context.Background(), 42, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestClient_PatchSoftwarePackage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("expected PATCH request, got: %s", r.Method)
		}
		if r.URL.Path != "/api/v1/fleet/software/titles/42/package" {
			t.Errorf("expected path /api/v1/fleet/software/titles/42/package, got: %s", r.URL.Path)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("expected the fleet scope in the form body, not the query string, got: %q", r.URL.RawQuery)
		}

		// Fleet's PATCH /software/titles/{id}/package endpoint rejects
		// application/json; the provider must send multipart/form-data.
		ct := r.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "multipart/form-data;") {
			t.Errorf("expected Content-Type to start with multipart/form-data;, got: %s", ct)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("failed to parse multipart form: %v", err)
		}
		// The target fleet travels in the multipart body as fleet_id, not as a
		// query parameter — Fleet's decoder for this endpoint reads it only from
		// the parsed form.
		if got := r.FormValue("fleet_id"); got != "5" {
			t.Errorf("expected fleet_id form field '5', got: %q", got)
		}
		if got := r.FormValue("install_script"); got != "new install script" {
			t.Errorf("expected install_script 'new install script', got: %q", got)
		}
		if got := r.FormValue("self_service"); got != "true" {
			t.Errorf("expected self_service form field 'true', got: %q", got)
		}
		// install_during_setup is no longer sent on the package-PATCH
		// endpoint — that field is the setup-experience flag which Fleet
		// manages via a separate endpoint (PUT /setup_experience/software).
		// The resource layer calls the setup_experience helper directly
		// when install_during_setup changes.
		if _, ok := r.MultipartForm.Value["install_during_setup"]; ok {
			t.Errorf("install_during_setup must not appear on the package PATCH form (use setup_experience endpoint instead), got: %q", r.FormValue("install_during_setup"))
		}
		// When both label pointers are nil, neither field must appear
		// in the multipart form. Fleet's API rejects requests that set
		// both labels_include_any and labels_exclude_any (the original
		// HTTP 400 we're guarding against).
		if _, ok := r.MultipartForm.Value["labels_include_any"]; ok {
			t.Errorf("expected labels_include_any absent for nil pointer, got: %q", r.FormValue("labels_include_any"))
		}
		if _, ok := r.MultipartForm.Value["labels_exclude_any"]; ok {
			t.Errorf("expected labels_exclude_any absent for nil pointer, got: %q", r.FormValue("labels_exclude_any"))
		}

		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 5
	err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{
		TeamID:        &teamID,
		InstallScript: strPtr("new install script"),
		SelfService:   true,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_PatchSoftwarePackage_EncodesLabels verifies that a populated
// label slice goes on the wire as one form field per name. Note: in
// real provider usage the schema validator rejects HCL that sets both
// labels_include_any and labels_exclude_any. This test exercises the
// API client layer directly to pin the encoding shape.
func TestClient_PatchSoftwarePackage_EncodesLabels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("parse multipart: %v", err)
		}
		assertFormNames(t, r, "labels_include_any", []string{"Macs on Sonoma", "Engineering"})
		assertFormNames(t, r, "labels_exclude_any", []string{"Exempt"})
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	include := []string{"Macs on Sonoma", "Engineering"}
	exclude := []string{"Exempt"}
	err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{
		LabelsIncludeAny: &include,
		LabelsExcludeAny: &exclude,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_PatchSoftwarePackage_ClearsLabelsViaEmpty verifies that a
// pointer to an empty slice serializes as a single empty occurrence — the
// only shape Fleet decodes as an explicit clear, and the path used when the
// user sets labels_include_any = [] in HCL. Writing zero occurrences instead
// would read server-side as "no change".
func TestClient_PatchSoftwarePackage_ClearsLabelsViaEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("parse multipart: %v", err)
		}
		assertFormNames(t, r, "labels_include_any", []string{})
		// labels_exclude_any was never set on the request → must be absent.
		assertFormNames(t, r, "labels_exclude_any", nil)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	empty := []string{}
	err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{
		LabelsIncludeAny: &empty,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_PatchSoftwarePackage_SurfacesError confirms the multipart helper
// surfaces an HTTP 400 from Fleet correctly (this regression test guards
// against ever re-introducing the application/json shape: the error message
// would change to mention multipart parsing). It also pins the structured
// errors[] array decode so the sendMultipart refactor cannot silently drop
// it.
func TestClient_PatchSoftwarePackage_SurfacesError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"validation failed","errors":[{"name":"install_script","reason":"too long"}]}`))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "validation failed") {
		t.Errorf("expected error to surface Fleet message, got: %v", err)
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected error chain to contain *APIError, got: %T (%v)", err, err)
	}
	if apiErr.StatusCode != http.StatusBadRequest {
		t.Errorf("expected APIError.StatusCode 400, got %d", apiErr.StatusCode)
	}
	if len(apiErr.Errors) != 1 {
		t.Fatalf("expected APIError.Errors to carry 1 entry, got %d", len(apiErr.Errors))
	}
	if apiErr.Errors[0].Name != "install_script" || apiErr.Errors[0].Reason != "too long" {
		t.Errorf("expected APIError.Errors[0] = {install_script, too long}, got %+v", apiErr.Errors[0])
	}
}

// TestClient_PatchSoftwarePackage_WithBinary verifies the binary-replacement
// mode of the PATCH endpoint: when req.Software is non-nil, the helper sends
// a multipart/form-data request with a "software" file part whose content
// and filename match the request, alongside ALL metadata fields supplied on
// the request. The title_id stays in the URL path — there's no DELETE and
// no policy detach.
//
// This shape replaces the legacy DELETE + UPLOAD + detach/reattach dance
// that fell over against Fleet's patch-policy guard. The metadata pin
// matters because the new resource-level replace flow passes the binary
// and metadata together in one request; a regression that drops a
// metadata field on the binary path would silently revert the user's
// configuration without a plan-time signal.
func TestClient_PatchSoftwarePackage_WithBinary(t *testing.T) {
	// Use bytes that exercise null + non-printable + non-UTF-8 ranges so a
	// regression that mishandles binary content (UTF-8 sanitization, null
	// truncation) would fail here, not just on a real-world installer.
	wantBinary := []byte("PK\x03\x04 fake installer \x00\x01\x02\xff\xfe")
	wantFilename := "firefox-installer.msi"
	wantCategories := []string{"Browsers", "Productivity"}
	wantLabelsIncludeAny := []string{"Workstations", "Engineering"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("expected PATCH, got %s", r.Method)
		}
		if r.URL.Path != "/api/v1/fleet/software/titles/42/package" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("expected the fleet scope in the form body, not the query string, got: %q", r.URL.RawQuery)
		}
		ct := r.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "multipart/form-data;") {
			t.Errorf("expected multipart/form-data, got %q", ct)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("parse multipart: %v", err)
		}
		// File part assertions.
		files := r.MultipartForm.File["software"]
		if len(files) != 1 {
			t.Fatalf("expected exactly one 'software' file part, got %d", len(files))
		}
		if files[0].Filename != wantFilename {
			t.Errorf("expected filename %q, got %q", wantFilename, files[0].Filename)
		}
		f, err := files[0].Open()
		if err != nil {
			t.Fatalf("open uploaded file: %v", err)
		}
		gotBytes, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			t.Fatalf("read uploaded file: %v", err)
		}
		if !bytes.Equal(gotBytes, wantBinary) {
			t.Errorf("uploaded bytes mismatch: got %q want %q", gotBytes, wantBinary)
		}
		// Every metadata field travels alongside the file. The check is
		// exhaustive on purpose — see the test comment.
		if got := r.FormValue("install_script"); got != "msiexec /i install.msi /quiet" {
			t.Errorf("install_script: got %q", got)
		}
		if got := r.FormValue("uninstall_script"); got != "msiexec /x {GUID}" {
			t.Errorf("uninstall_script: got %q", got)
		}
		if got := r.FormValue("pre_install_query"); got != "SELECT 1 FROM os_version" {
			t.Errorf("pre_install_query: got %q", got)
		}
		if got := r.FormValue("post_install_script"); got != "echo done" {
			t.Errorf("post_install_script: got %q", got)
		}
		if got := r.FormValue("self_service"); got != "true" {
			t.Errorf("self_service: got %q", got)
		}
		// The binary-replacement path shares the endpoint, so it must carry the
		// same mandatory scope as a metadata-only PATCH.
		if got := r.FormValue("fleet_id"); got != "5" {
			t.Errorf("expected fleet_id form field '5', got: %q", got)
		}
		if got := r.FormValue("display_name"); got != "Mozilla Firefox" {
			t.Errorf("display_name: got %q", got)
		}
		assertFormNames(t, r, "categories", []string{"Browsers", "Productivity"})
		assertFormNames(t, r, "labels_include_any", []string{"Workstations", "Engineering"})
		// labels_exclude_any / labels_include_all were not set on the request → must be absent.
		assertFormNames(t, r, "labels_exclude_any", nil)
		assertFormNames(t, r, "labels_include_all", nil)
		w.WriteHeader(http.StatusOK)
		// Response shape mirrors what the docs document for this endpoint;
		// the helper does not unmarshal it, but returning something realistic
		// guards against future changes that start to.
		_, _ = w.Write([]byte(`{"software_installer":{"name":"firefox-installer.msi","version":"125.0"}}`))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 5
	err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{
		TeamID:            &teamID,
		Software:          wantBinary,
		Filename:          wantFilename,
		DisplayName:       "Mozilla Firefox",
		InstallScript:     strPtr("msiexec /i install.msi /quiet"),
		UninstallScript:   strPtr("msiexec /x {GUID}"),
		PreInstallQuery:   strPtr("SELECT 1 FROM os_version"),
		PostInstallScript: "echo done",
		SelfService:       true,
		Categories:        &wantCategories,
		LabelsIncludeAny:  &wantLabelsIncludeAny,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_PatchSoftwarePackage_WithBinaryClearsCategoriesViaEmpty verifies
// the categories "clear" path (pointer-to-empty) works on the binary
// replacement endpoint too — not just on metadata-only PATCH. This pins the
// extractOptionalLabels swap in the resource-level replace flow.
func TestClient_PatchSoftwarePackage_WithBinaryClearsCategoriesViaEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("parse multipart: %v", err)
		}
		assertFormNames(t, r, "categories", []string{})
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	empty := []string{}
	err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{
		Software:   []byte("bytes"),
		Filename:   "x.msi",
		Categories: &empty,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_PatchSoftwarePackage_BinaryRequiresFilename pins the input-guard
// against a misuse where the caller passes Software bytes but forgets the
// Filename — Fleet's multipart parser would otherwise accept a file part
// with an empty filename and either reject it later or persist a nameless
// installer, neither of which is a user-friendly failure.
func TestClient_PatchSoftwarePackage_BinaryRequiresFilename(t *testing.T) {
	client, _ := NewClient(ClientConfig{ServerAddress: "http://unused", APIKey: "test-api-key", VerifyTLS: false})
	err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{
		Software: []byte("bytes"),
		// Filename intentionally omitted.
	})
	if err == nil {
		t.Fatal("expected error when Filename is missing with Software set, got nil")
	}
	if !strings.Contains(err.Error(), "Filename is required") {
		t.Errorf("expected error to mention Filename requirement, got: %v", err)
	}
}

func TestClient_UploadSoftwarePackage(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "application/json")

		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/fleet/software/package" {
			// Verify multipart form
			if ct := r.Header.Get("Content-Type"); !strings.Contains(ct, "multipart/form-data") {
				t.Errorf("expected multipart/form-data content type, got: %s", ct)
			}

			err := r.ParseMultipartForm(10 << 20)
			if err != nil {
				t.Fatalf("failed to parse multipart form: %v", err)
			}

			if r.FormValue("team_id") != "5" {
				t.Errorf("expected team_id=5, got: %s", r.FormValue("team_id"))
			}
			if r.FormValue("install_script") != "installer -pkg /tmp/test.pkg -target /" {
				t.Errorf("unexpected install_script: %s", r.FormValue("install_script"))
			}
			if r.FormValue("self_service") != "true" {
				t.Errorf("expected self_service=true, got: %s", r.FormValue("self_service"))
			}

			file, header, err := r.FormFile("software")
			if err != nil {
				t.Fatalf("failed to get form file: %v", err)
			}
			defer file.Close()
			if header.Filename != "test.pkg" {
				t.Errorf("expected filename test.pkg, got: %s", header.Filename)
			}

			json.NewEncoder(w).Encode(map[string]interface{}{
				"software_package": map[string]interface{}{
					"team_id":  5,
					"title_id": 42,
				},
			})
			return
		}

		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/fleet/software/titles/42" {
			json.NewEncoder(w).Encode(getSoftwareTitleResponse{
				SoftwareTitle: &SoftwareTitle{
					ID:   42,
					Name: "test.pkg",
				},
			})
			return
		}

		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 5
	title, err := client.UploadSoftwarePackage(context.Background(), &UploadSoftwarePackageRequest{
		TeamID:        &teamID,
		Software:      []byte("fake-pkg-content"),
		Filename:      "test.pkg",
		InstallScript: "installer -pkg /tmp/test.pkg -target /",
		SelfService:   true,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if title.ID != 42 {
		t.Errorf("expected title ID 42, got: %d", title.ID)
	}
	if callCount != 2 {
		t.Errorf("expected 2 API calls (upload + get title), got: %d", callCount)
	}
}

// TestClient_UploadSoftwarePackage_OmitsUnsetLabels verifies that nil
// label pointers stay out of the multipart body. Mirrors the
// PatchSoftwarePackage guarantee at the Create-path layer.
func TestClient_UploadSoftwarePackage_OmitsUnsetLabels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/fleet/software/package" {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatalf("parse multipart: %v", err)
			}
			if _, ok := r.MultipartForm.Value["labels_include_any"]; ok {
				t.Errorf("expected labels_include_any absent for nil pointer, got: %q", r.FormValue("labels_include_any"))
			}
			if _, ok := r.MultipartForm.Value["labels_exclude_any"]; ok {
				t.Errorf("expected labels_exclude_any absent for nil pointer, got: %q", r.FormValue("labels_exclude_any"))
			}
			json.NewEncoder(w).Encode(map[string]interface{}{
				"software_package": map[string]interface{}{"team_id": 1, "title_id": 7},
			})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/fleet/software/titles/7" {
			json.NewEncoder(w).Encode(getSoftwareTitleResponse{SoftwareTitle: &SoftwareTitle{ID: 7, Name: "test.pkg"}})
			return
		}
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 1
	if _, err := client.UploadSoftwarePackage(context.Background(), &UploadSoftwarePackageRequest{
		TeamID:   &teamID,
		Software: []byte("x"),
		Filename: "test.pkg",
	}); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_UploadSoftwarePackage_ClearsLabelsViaEmpty verifies that a
// pointer to an empty slice serializes as a single empty occurrence, the
// shape Fleet decodes as an explicit "no labels".
func TestClient_UploadSoftwarePackage_ClearsLabelsViaEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/fleet/software/package" {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatalf("parse multipart: %v", err)
			}
			assertFormNames(t, r, "labels_include_any", []string{})
			assertFormNames(t, r, "labels_exclude_any", nil)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"software_package": map[string]interface{}{"team_id": 1, "title_id": 8},
			})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/fleet/software/titles/8" {
			json.NewEncoder(w).Encode(getSoftwareTitleResponse{SoftwareTitle: &SoftwareTitle{ID: 8, Name: "test.pkg"}})
			return
		}
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 1
	empty := []string{}
	if _, err := client.UploadSoftwarePackage(context.Background(), &UploadSoftwarePackageRequest{
		TeamID:           &teamID,
		Software:         []byte("x"),
		Filename:         "test.pkg",
		LabelsIncludeAny: &empty,
	}); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestClient_AddAppStoreApp(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "application/json")

		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/fleet/software/app_store_apps" {
			var req AddAppStoreAppRequest
			json.NewDecoder(r.Body).Decode(&req)

			if req.AppStoreID != "361309726" {
				t.Errorf("expected app_store_id '361309726', got: %s", req.AppStoreID)
			}
			if req.TeamID != 5 {
				t.Errorf("expected team_id 5, got: %d", req.TeamID)
			}
			if req.Platform != "darwin" {
				t.Errorf("expected platform 'darwin', got: %s", req.Platform)
			}
			if !req.SelfService {
				t.Error("expected self_service to be true")
			}

			json.NewEncoder(w).Encode(map[string]interface{}{
				"software_title_id": 100,
			})
			return
		}

		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/fleet/software/titles/100" {
			json.NewEncoder(w).Encode(getSoftwareTitleResponse{
				SoftwareTitle: &SoftwareTitle{
					ID:     100,
					Name:   "TestFlight",
					Source: "apps",
					AppStoreApp: &AppStoreAppInfo{
						AdamID:        "361309726",
						Platform:      "darwin",
						Name:          "TestFlight",
						LatestVersion: "3.2.0",
						SelfService:   true,
					},
				},
			})
			return
		}

		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	title, err := client.AddAppStoreApp(context.Background(), &AddAppStoreAppRequest{
		AppStoreID:  "361309726",
		TeamID:      5,
		Platform:    "darwin",
		SelfService: true,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if title.ID != 100 {
		t.Errorf("expected title ID 100, got: %d", title.ID)
	}
	if title.Name != "TestFlight" {
		t.Errorf("expected name 'TestFlight', got: %s", title.Name)
	}
	if callCount != 2 {
		t.Errorf("expected 2 API calls (post + get title), got: %d", callCount)
	}
}

func TestClient_UpdateAppStoreApp(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("expected PATCH request, got: %s", r.Method)
		}
		if r.URL.Path != "/api/v1/fleet/software/titles/100/app_store_app" {
			t.Errorf("expected path /api/v1/fleet/software/titles/100/app_store_app, got: %s", r.URL.Path)
		}

		var req UpdateAppStoreAppRequest
		json.NewDecoder(r.Body).Decode(&req)

		if req.TeamID != 5 {
			t.Errorf("expected team_id 5, got: %d", req.TeamID)
		}
		if !req.SelfService {
			t.Error("expected self_service to be true")
		}
		if len(req.LabelsIncludeAny) != 2 || req.LabelsIncludeAny[0] != "MacOS" || req.LabelsIncludeAny[1] != "Developers" {
			t.Errorf("unexpected labels_include_any: %v", req.LabelsIncludeAny)
		}

		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	err := client.UpdateAppStoreApp(context.Background(), 100, &UpdateAppStoreAppRequest{
		TeamID:           5,
		SelfService:      true,
		LabelsIncludeAny: []string{"MacOS", "Developers"},
		LabelsExcludeAny: []string{},
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestClient_ListFleetMaintainedApps(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/software/fleet_maintained_apps" {
			t.Errorf("expected path '/api/v1/fleet/software/fleet_maintained_apps', got: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("expected method GET, got: %s", r.Method)
		}
		if r.URL.Query().Get("team_id") != "5" {
			t.Errorf("expected team_id=5, got: %s", r.URL.Query().Get("team_id"))
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(listFleetMaintainedAppsResponse{
			FleetMaintainedApps: []FleetMaintainedApp{
				{ID: 1, Name: "Firefox", Slug: "firefox", Platform: "darwin", Version: "125.0"},
				{ID: 2, Name: "Slack", Slug: "slack", Platform: "darwin", Version: "4.38.0"},
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 5
	apps, err := client.ListFleetMaintainedApps(context.Background(), &teamID)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(apps) != 2 {
		t.Fatalf("expected 2 apps, got: %d", len(apps))
	}
	if apps[0].Name != "Firefox" {
		t.Errorf("expected first app 'Firefox', got: %s", apps[0].Name)
	}
	if apps[1].Name != "Slack" {
		t.Errorf("expected second app 'Slack', got: %s", apps[1].Name)
	}
}

func TestClient_GetFleetMaintainedApp(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/software/fleet_maintained_apps/1" {
			t.Errorf("expected path '/api/v1/fleet/software/fleet_maintained_apps/1', got: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("expected method GET, got: %s", r.Method)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(getFleetMaintainedAppResponse{
			FleetMaintainedApp: &FleetMaintainedApp{
				ID:              1,
				Name:            "Firefox",
				Slug:            "firefox",
				Platform:        "darwin",
				Version:         "125.0",
				Filename:        "firefox-125.0.dmg",
				URL:             "https://download.mozilla.org/firefox-125.0.dmg",
				InstallScript:   "installer -pkg /tmp/firefox.pkg -target /",
				UninstallScript: "rm -rf /Applications/Firefox.app",
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	app, err := client.GetFleetMaintainedApp(context.Background(), 1, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if app.ID != 1 {
		t.Errorf("expected ID 1, got: %d", app.ID)
	}
	if app.Name != "Firefox" {
		t.Errorf("expected name 'Firefox', got: %s", app.Name)
	}
	if app.Slug != "firefox" {
		t.Errorf("expected slug 'firefox', got: %s", app.Slug)
	}
	if app.Platform != "darwin" {
		t.Errorf("expected platform 'darwin', got: %s", app.Platform)
	}
	if app.Filename != "firefox-125.0.dmg" {
		t.Errorf("expected filename 'firefox-125.0.dmg', got: %s", app.Filename)
	}
	if app.InstallScript != "installer -pkg /tmp/firefox.pkg -target /" {
		t.Errorf("unexpected install_script: %s", app.InstallScript)
	}
}

// TestClient_GetFleetMaintainedApp_WithTeamID covers that a non-nil teamID is
// actually sent as a query parameter, not silently dropped — Fleet uses it to
// populate software_title_id for that team.
func TestClient_GetFleetMaintainedApp_WithTeamID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("team_id"); got != "5" {
			t.Errorf("expected team_id query param '5', got: %q", got)
		}

		titleID := 42
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(getFleetMaintainedAppResponse{
			FleetMaintainedApp: &FleetMaintainedApp{
				ID:              1,
				Name:            "Firefox",
				Slug:            "firefox",
				Platform:        "darwin",
				SoftwareTitleID: &titleID,
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 5
	app, err := client.GetFleetMaintainedApp(context.Background(), 1, &teamID)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if app.SoftwareTitleID == nil || *app.SoftwareTitleID != 42 {
		t.Errorf("expected software_title_id 42, got: %v", app.SoftwareTitleID)
	}
}

func TestClient_AddFleetMaintainedApp(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "application/json")

		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/fleet/software/fleet_maintained_apps" {
			var req AddFleetMaintainedAppRequest
			json.NewDecoder(r.Body).Decode(&req)

			if req.FleetMaintainedAppID != 1 {
				t.Errorf("expected fleet_maintained_app_id 1, got: %d", req.FleetMaintainedAppID)
			}
			if req.TeamID != 5 {
				t.Errorf("expected team_id 5, got: %d", req.TeamID)
			}
			if !req.SelfService {
				t.Error("expected self_service to be true")
			}

			json.NewEncoder(w).Encode(map[string]interface{}{
				"software_title_id": 200,
			})
			return
		}

		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/fleet/software/titles/200" {
			if got := r.URL.Query().Get("team_id"); got != "5" {
				t.Errorf("expected team_id=5 on the title read, got %q", got)
			}
			json.NewEncoder(w).Encode(getSoftwareTitleResponse{
				SoftwareTitle: &SoftwareTitle{
					ID:     200,
					Name:   "Firefox",
					Source: "pkg_packages",
					Versions: []SoftwareTitleVersion{
						{ID: 1, Version: "125.0"},
					},
					SoftwarePackage: &SoftwarePackageInfo{
						Name:     "Firefox",
						Version:  "125.0",
						Platform: "darwin",
					},
				},
			})
			return
		}

		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false, ServerVersion: "4.95.0"})
	title, err := client.AddFleetMaintainedApp(context.Background(), &AddFleetMaintainedAppRequest{
		FleetMaintainedAppID: 1,
		TeamID:               5,
		SelfService:          true,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if title.ID != 200 {
		t.Errorf("expected title ID 200, got: %d", title.ID)
	}
	if title.Name != "Firefox" {
		t.Errorf("expected name 'Firefox', got: %s", title.Name)
	}
	if callCount != 2 {
		t.Errorf("expected 2 API calls (post + get title), got: %d", callCount)
	}
}

func TestClient_ListAppStoreApps(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/software/app_store_apps" {
			t.Errorf("expected path '/api/v1/fleet/software/app_store_apps', got: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("expected method GET, got: %s", r.Method)
		}
		if r.URL.Query().Get("team_id") != "5" {
			t.Errorf("expected team_id=5, got: %s", r.URL.Query().Get("team_id"))
		}
		if r.URL.Query().Has("vpp_token_id") {
			t.Errorf("vpp_token_id must be omitted when unset, got: %s", r.URL.RawQuery)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ListAppStoreAppsResponse{
			AppStoreApps: []AppStoreAppListItem{
				{AppStoreID: "361309726", Name: "TestFlight", Platform: "darwin", IconURL: "https://example.com/testflight.png", LatestVersion: "3.2.0"},
				{AppStoreID: "497799835", Name: "Xcode", Platform: "darwin", IconURL: "https://example.com/xcode.png", LatestVersion: "15.2"},
			},
		})
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	apps, err := client.ListAppStoreApps(context.Background(), 5, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(apps) != 2 {
		t.Fatalf("expected 2 apps, got: %d", len(apps))
	}
	if apps[0].AppStoreID != "361309726" {
		t.Errorf("expected first app store ID '361309726', got: %s", apps[0].AppStoreID)
	}
	if apps[0].Name != "TestFlight" {
		t.Errorf("expected first app name 'TestFlight', got: %s", apps[0].Name)
	}
	if apps[1].Name != "Xcode" {
		t.Errorf("expected second app name 'Xcode', got: %s", apps[1].Name)
	}
}

// TestClient_ListAppStoreApps_VPPTokenID checks the Fleet 4.95 vpp_token_id
// query parameter (server/service/vpp.go listAppStoreAppsRequest).
func TestClient_ListAppStoreApps_VPPTokenID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("vpp_token_id"); got != "3" {
			t.Errorf("expected vpp_token_id=3, got: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"app_store_apps":[]}`))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
	tokenID := int64(3)
	if _, err := client.ListAppStoreApps(context.Background(), 5, &tokenID); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_AddAppStoreApp_VPPTokenWire asserts the exact add body with and
// without vpp_token_id, and that the title's vpp_token echo is decoded.
func TestClient_AddAppStoreApp_VPPTokenWire(t *testing.T) {
	for _, tc := range []struct {
		name     string
		tokenID  *int64
		wantBody string
	}{
		{"unset", nil, `{"app_store_id":"1","team_id":5,"platform":"ios"}`},
		{"set", new(int64(3)), `{"app_store_id":"1","team_id":5,"platform":"ios","vpp_token_id":3}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost {
					body, _ := io.ReadAll(r.Body)
					if string(body) != tc.wantBody {
						t.Errorf("body mismatch:\n got: %s\nwant: %s", body, tc.wantBody)
					}
					_, _ = w.Write([]byte(`{"software_title_id":100}`))
					return
				}
				_, _ = w.Write([]byte(`{"software_title":{"id":100,"name":"App","app_store_app":{"app_store_id":"1","platform":"ios",
					"vpp_token":{"id":3,"org_name":"Example Org","location":"Example Unit","country_code":"us"}}}}`))
			}))
			defer server.Close()

			client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
			title, err := client.AddAppStoreApp(context.Background(), &AddAppStoreAppRequest{
				AppStoreID: "1", TeamID: 5, Platform: "ios", VPPTokenID: tc.tokenID,
			})
			if err != nil {
				t.Fatalf("expected no error, got: %v", err)
			}
			want := VPPTokenSummary{ID: 3, OrgName: "Example Org", Location: "Example Unit", CountryCode: "us"}
			if title.AppStoreApp == nil || title.AppStoreApp.VPPToken == nil || *title.AppStoreApp.VPPToken != want {
				t.Errorf("vpp_token echo not decoded: %+v", title.AppStoreApp)
			}
		})
	}
}

func TestClient_ListSoftwareVersionsWithFilters(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("team_id") != "3" {
			t.Errorf("expected team_id=3, got: %s", query.Get("team_id"))
		}
		if query.Get("query") != "Chrome" {
			t.Errorf("expected query=Chrome, got: %s", query.Get("query"))
		}
		if query.Get("vulnerable") != "true" {
			t.Errorf("expected vulnerable=true, got: %s", query.Get("vulnerable"))
		}
		// The walk sets its own page size; a caller's PerPage is ignored.
		if query.Get("per_page") != "1000" {
			t.Errorf("expected per_page=1000, got: %s", query.Get("per_page"))
		}

		resp := listSoftwareVersionsResponse{
			Software: []SoftwareVersion{
				{ID: 1, Name: "Chrome", Version: "120.0", Source: "programs"},
			},
			Count: 1,
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 3
	versions, count, err := client.ListSoftwareVersions(context.Background(), SoftwareVersionListOptions{
		TeamID:         &teamID,
		Query:          "Chrome",
		VulnerableOnly: true,
		ListOptions:    ListOptions{PerPage: 10},
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if count != 1 {
		t.Errorf("expected count 1, got: %d", count)
	}
	if len(versions) != 1 {
		t.Errorf("expected 1 version, got: %d", len(versions))
	}
}

// --- Fleet 4.90: Fleet-maintained app version pinning -----------------------

// TestClient_PatchSoftwarePackagePinnedVersion is the load-bearing assertion
// for the version pin: Fleet rejects `version` combined with any other content
// field ("Couldn't update. \"version\" can't be changed at the same time as
// other fields.", verified against a live Fleet v4.90.0), so this method must
// send version plus the mandatory fleet_id scope and nothing else — nothing
// borrowed from PatchSoftwarePackage's always-send-everything shape.
//
// fleet_id does not count as one of those "other fields": a form carrying both
// is accepted and pins the title (verified against a live Fleet v4.90.0).
func TestClient_PatchSoftwarePackagePinnedVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("expected PATCH request, got: %s", r.Method)
		}
		if r.URL.Path != "/api/v1/fleet/software/titles/42/package" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("expected the fleet scope in the form body, not the query string, got: %q", r.URL.RawQuery)
		}
		if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "multipart/form-data;") {
			t.Errorf("expected multipart/form-data Content-Type, got: %s", ct)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("failed to parse multipart form: %v", err)
		}

		if got := r.FormValue("version"); got != "2.5.1" {
			t.Errorf("expected version '2.5.1', got: %q", got)
		}
		if got := r.FormValue("fleet_id"); got != "7" {
			t.Errorf("expected fleet_id form field '7', got: %q", got)
		}
		// The whole point of the dedicated method: version + fleet_id only, and
		// no file part.
		if len(r.MultipartForm.Value) != 2 {
			t.Errorf("expected exactly 2 form values (version, fleet_id), got %d: %v", len(r.MultipartForm.Value), r.MultipartForm.Value)
		}
		if len(r.MultipartForm.File) != 0 {
			t.Errorf("expected no file parts, got: %v", r.MultipartForm.File)
		}
		// Spot-check the fields PatchSoftwarePackage would have sent, so a
		// future refactor that routes the pin through the shared helper fails
		// here with a readable message instead of only tripping the count.
		for _, forbidden := range []string{
			"install_script", "uninstall_script", "pre_install_query",
			"post_install_script", "self_service", "display_name",
			"categories", "labels_include_any", "labels_exclude_any", "labels_include_all",
		} {
			if _, present := r.MultipartForm.Value[forbidden]; present {
				t.Errorf("field %q must not be sent alongside version — Fleet rejects the request", forbidden)
			}
		}

		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 7
	if err := client.PatchSoftwarePackagePinnedVersion(context.Background(), 42, &teamID, "2.5.1"); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_PatchSoftwarePackagePinnedVersion_Unpin covers the documented
// "back to latest" path: an empty version is a meaningful request, so the field
// must still be present in the form (present-and-empty), not dropped.
func TestClient_PatchSoftwarePackagePinnedVersion_Unpin(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("failed to parse multipart form: %v", err)
		}
		values, present := r.MultipartForm.Value["version"]
		if !present {
			t.Fatal("expected the version field to be present even when empty (empty = unpin)")
		}
		if len(values) != 1 || values[0] != "" {
			t.Errorf("expected a single empty version value, got: %v", values)
		}
		if len(r.MultipartForm.Value) != 2 {
			t.Errorf("expected exactly 2 form values (version, fleet_id), got %d: %v", len(r.MultipartForm.Value), r.MultipartForm.Value)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	if err := client.PatchSoftwarePackagePinnedVersion(context.Background(), 42, nil, ""); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_PatchSoftwarePackagePinnedVersion_NoTeam pins the "No team" case:
// Fleet requires the scope on this endpoint and answers HTTP 400 ("fleet_id is
// required; enter 0 for unassigned") when it is missing, so a nil team must be
// sent as fleet_id=0 rather than omitted. Reproduced against a live Fleet
// v4.90.0, where omitting it failed every update of a team-less package.
func TestClient_PatchSoftwarePackagePinnedVersion_NoTeam(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("expected no query string, the scope belongs in the form: %q", r.URL.RawQuery)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("failed to parse multipart form: %v", err)
		}
		if got := r.FormValue("fleet_id"); got != "0" {
			t.Errorf("expected fleet_id form field '0' for a nil team, got: %q", got)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	if err := client.PatchSoftwarePackagePinnedVersion(context.Background(), 42, nil, "^147"); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_PatchSoftwarePackagePinnedVersion_SurfacesError replays Fleet's
// real rejection message so the wrapped error stays actionable for users.
func TestClient_PatchSoftwarePackagePinnedVersion_SurfacesError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"Bad request","errors":[{"name":"base","reason":"Couldn't update. \"version\" can't be changed at the same time as other fields."}]}`))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	err := client.PatchSoftwarePackagePinnedVersion(context.Background(), 42, nil, "2.5.1")
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if !strings.Contains(err.Error(), "pinned version") {
		t.Errorf("expected the error to name the operation, got: %v", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected the wrapped error to be an *APIError, got: %T", err)
	}
	if apiErr.StatusCode != http.StatusBadRequest {
		t.Errorf("expected status 400, got: %d", apiErr.StatusCode)
	}
}

// TestClient_GetSoftwareTitle_DecodesPinnedVersion pins the read-side mapping.
// Fleet echoes the active pin as software_package.pinned_version and omits the
// key entirely when the title tracks latest, so the decoded pointer is what
// tells the resource layer "pinned" from "not pinned".
func TestClient_GetSoftwareTitle_DecodesPinnedVersion(t *testing.T) {
	tests := []struct {
		name string
		body string
		want *string
	}{
		{
			name: "pinned",
			body: `{"software_title":{"id":1,"name":"App","source":"apps","software_package":{"name":"app.pkg","version":"2.5.1","pinned_version":"2.5.1"}}}`,
			want: strPtr("2.5.1"),
		},
		{
			name: "pinned to a major version",
			body: `{"software_title":{"id":1,"name":"App","source":"apps","software_package":{"name":"app.pkg","version":"147.2","pinned_version":"^147"}}}`,
			want: strPtr("^147"),
		},
		{
			name: "key absent means not pinned",
			body: `{"software_title":{"id":1,"name":"App","source":"apps","software_package":{"name":"app.pkg","version":"2.5.1"}}}`,
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
			title, err := client.GetSoftwareTitle(context.Background(), 1, nil)
			if err != nil {
				t.Fatalf("expected no error, got: %v", err)
			}
			got := title.SoftwarePackage.PinnedVersion
			switch {
			case tt.want == nil && got != nil:
				t.Errorf("expected pinned_version nil, got: %q", *got)
			case tt.want != nil && got == nil:
				t.Errorf("expected pinned_version %q, got nil", *tt.want)
			case tt.want != nil && *got != *tt.want:
				t.Errorf("expected pinned_version %q, got: %q", *tt.want, *got)
			}
		})
	}
}

// --- Fleet 4.90: VPP / App Store app auto-update + managed configuration ----

// TestClient_GetSoftwareTitle_DecodesAutoUpdateConfig pins where the
// automatic-update settings live on the wire: Fleet embeds them at the *title*
// level, not inside app_store_app, and omits them when unset.
func TestClient_GetSoftwareTitle_DecodesAutoUpdateConfig(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"software_title":{"id":1,"name":"App","source":"apps",
			"auto_update_enabled":true,
			"auto_update_window_start":"01:30",
			"auto_update_window_end":"04:00",
			"app_store_app":{"app_store_id":"123","platform":"ios","configuration":"<dict><key>k</key><string>v</string></dict>"}}}`))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	title, err := client.GetSoftwareTitle(context.Background(), 1, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if title.AutoUpdateEnabled == nil || !*title.AutoUpdateEnabled {
		t.Errorf("expected auto_update_enabled true, got: %v", title.AutoUpdateEnabled)
	}
	if title.AutoUpdateWindowStart == nil || *title.AutoUpdateWindowStart != "01:30" {
		t.Errorf("unexpected auto_update_window_start: %v", title.AutoUpdateWindowStart)
	}
	if title.AutoUpdateWindowEnd == nil || *title.AutoUpdateWindowEnd != "04:00" {
		t.Errorf("unexpected auto_update_window_end: %v", title.AutoUpdateWindowEnd)
	}
	if got := DecodeAppConfiguration(title.AppStoreApp.Configuration); got != "<dict><key>k</key><string>v</string></dict>" {
		t.Errorf("unexpected decoded configuration: %q", got)
	}
}

// TestClient_GetSoftwareTitle_OmittedAutoUpdateConfigStaysNil is the other half
// of the opt-in Read convention: a title Fleet has no auto-update settings for
// must decode to nil pointers, not to false/"".
func TestClient_GetSoftwareTitle_OmittedAutoUpdateConfigStaysNil(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"software_title":{"id":1,"name":"App","source":"apps","app_store_app":{"app_store_id":"123","platform":"darwin"}}}`))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	title, err := client.GetSoftwareTitle(context.Background(), 1, nil)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if title.AutoUpdateEnabled != nil || title.AutoUpdateWindowStart != nil || title.AutoUpdateWindowEnd != nil {
		t.Errorf("expected all auto-update fields nil, got: %v %v %v",
			title.AutoUpdateEnabled, title.AutoUpdateWindowStart, title.AutoUpdateWindowEnd)
	}
	if len(title.AppStoreApp.Configuration) != 0 {
		t.Errorf("expected configuration absent, got: %s", title.AppStoreApp.Configuration)
	}
}

// TestClient_UpdateAppStoreApp_AutoUpdateAndConfiguration asserts the EXACT
// request body. VPP needs a real Apple token so this path can't be exercised
// against a live server — byte-level assertions are the only thing standing
// between a typo'd JSON key and a silently ignored setting.
func TestClient_UpdateAppStoreApp_AutoUpdateAndConfiguration(t *testing.T) {
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/fleet/software/titles/100/app_store_app" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		var err error
		body, err = io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("failed to read body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	enabled := true
	start, end := "01:30", "04:00"
	cfg, err := EncodeAppConfiguration(`<dict><key>ServerURL</key><string>https://example.test</string></dict>`)
	if err != nil {
		t.Fatalf("encode configuration: %v", err)
	}
	err = client.UpdateAppStoreApp(context.Background(), 100, &UpdateAppStoreAppRequest{
		TeamID:                5,
		SelfService:           true,
		LabelsIncludeAny:      []string{"iPads"},
		Configuration:         cfg,
		AutoUpdateEnabled:     &enabled,
		AutoUpdateWindowStart: &start,
		AutoUpdateWindowEnd:   &end,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	// The configuration value reaches Fleet as a JSON string containing the
	// XML. encoding/json escapes <, > and & when it writes that string, so the
	// expected fragment is built with the same encoder rather than hand-escaped
	// — the point of the assertion is the key names, ordering and the
	// null-vs-omitted split, not encoding/json's escape table.
	xml := `<dict><key>ServerURL</key><string>https://example.test</string></dict>`
	cfgOnTheWire, err := json.Marshal(xml)
	if err != nil {
		t.Fatalf("marshal expected configuration: %v", err)
	}
	want := `{"team_id":5,"self_service":true,"labels_include_any":["iPads"],"labels_exclude_any":null,"labels_include_all":null,` +
		`"configuration":` + string(cfgOnTheWire) + `,` +
		`"auto_update_enabled":true,"auto_update_window_start":"01:30","auto_update_window_end":"04:00"}`
	if got := strings.TrimSpace(string(body)); got != want {
		t.Errorf("unexpected request body\n got: %s\nwant: %s", got, want)
	}

	// And the escaping must be lossless: what Fleet decodes is the original XML.
	var roundTripped struct {
		Configuration json.RawMessage `json:"configuration"`
	}
	if err := json.Unmarshal(body, &roundTripped); err != nil {
		t.Fatalf("request body is not valid JSON: %v", err)
	}
	if got := DecodeAppConfiguration(roundTripped.Configuration); got != xml {
		t.Errorf("configuration did not survive the round trip\n got: %q\nwant: %q", got, xml)
	}
}

// TestClient_UpdateAppStoreApp_OmitsUnsetFleet490Fields guards backwards
// compatibility: a configuration that doesn't use the 4.90 attributes must
// produce the same body the provider sent before this change, so the resource
// keeps working against older Fleet servers.
func TestClient_UpdateAppStoreApp_OmitsUnsetFleet490Fields(t *testing.T) {
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var err error
		body, err = io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("failed to read body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	err := client.UpdateAppStoreApp(context.Background(), 100, &UpdateAppStoreAppRequest{
		TeamID:           5,
		SelfService:      true,
		LabelsIncludeAny: []string{"Macs"},
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	want := `{"team_id":5,"self_service":true,"labels_include_any":["Macs"],"labels_exclude_any":null,"labels_include_all":null}`
	if got := strings.TrimSpace(string(body)); got != want {
		t.Errorf("unexpected request body\n got: %s\nwant: %s", got, want)
	}
}

// TestClient_AddAppStoreApp_AndroidWithConfiguration covers the Add endpoint's
// half of the feature: `platform: android` is a valid enum value on Fleet 4.90
// ("platform must be one of 'ios', 'ipados', 'darwin', or 'android'", verified
// live), and `configuration` is accepted at create time — unlike the
// auto_update_* fields, which exist only on the Update endpoint.
func TestClient_AddAppStoreApp_AndroidWithConfiguration(t *testing.T) {
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/fleet/software/app_store_apps" {
			var err error
			body, err = io.ReadAll(r.Body)
			if err != nil {
				t.Fatalf("failed to read body: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"software_title_id": 101})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/fleet/software/titles/101" {
			_ = json.NewEncoder(w).Encode(getSoftwareTitleResponse{
				SoftwareTitle: &SoftwareTitle{
					ID:     101,
					Name:   "Zoom",
					Source: "android_apps",
					AppStoreApp: &AppStoreAppInfo{
						AdamID:      "com.zoom.videomeetings",
						Platform:    "android",
						Name:        "Zoom",
						SelfService: true,
					},
				},
			})
			return
		}
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	cfg, err := EncodeAppConfiguration(`{"managedConfiguration":{"enableLogging":true}}`)
	if err != nil {
		t.Fatalf("encode configuration: %v", err)
	}
	title, err := client.AddAppStoreApp(context.Background(), &AddAppStoreAppRequest{
		AppStoreID:    "com.zoom.videomeetings",
		TeamID:        5,
		Platform:      "android",
		SelfService:   true,
		Configuration: cfg,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if title.AppStoreApp.Platform != "android" {
		t.Errorf("expected platform android, got: %s", title.AppStoreApp.Platform)
	}

	// An Android managed configuration must reach Fleet as a JSON *object*,
	// not as a quoted string — Fleet validates it with
	// ValidateAndroidAppConfiguration and would reject a string.
	want := `{"app_store_id":"com.zoom.videomeetings","team_id":5,"platform":"android","self_service":true,` +
		`"configuration":{"managedConfiguration":{"enableLogging":true}}}`
	if got := strings.TrimSpace(string(body)); got != want {
		t.Errorf("unexpected request body\n got: %s\nwant: %s", got, want)
	}
}

// TestEncodeDecodeAppConfiguration covers the dual wire shape Fleet uses for
// managed app configuration: a JSON object for Android, a JSON string
// containing XML for iOS/iPadOS. The provider takes one raw string attribute
// for both, so the encoder has to pick — and the choice must round-trip.
func TestEncodeDecodeAppConfiguration(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		// wantPassthrough is true for input that is already valid JSON (the
		// Android managed-configuration object), which must reach Fleet
		// untouched so it decodes as an object. False means the input is not
		// JSON (the iOS/iPadOS XML), which must be wrapped into a JSON string.
		wantPassthrough bool
	}{
		{
			name: "empty stays nil",
			raw:  "",
		},
		{
			name:            "android json object passes through",
			raw:             `{"managedConfiguration":{"a":1}}`,
			wantPassthrough: true,
		},
		{
			name: "ios xml is wrapped into a json string",
			raw:  `<dict><key>a</key><string>b</string></dict>`,
		},
		{
			name: "xml with quotes and newlines survives",
			raw:  "<dict>\n  <key>URL</key>\n  <string>x?a=\"b\"</string>\n</dict>",
		},
		{
			name: "xml with an ampersand survives",
			raw:  `<dict><key>Name</key><string>Bits &amp; Bytes</string></dict>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded, err := EncodeAppConfiguration(tt.raw)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if tt.raw == "" {
				if encoded != nil {
					t.Errorf("expected nil for empty input so the field is omitted, got: %s", encoded)
				}
				return
			}
			// The encoder must always emit valid JSON — Fleet decodes the field
			// as json.RawMessage inside the request body, so invalid JSON here
			// would break the whole request, not just this field.
			if !json.Valid(encoded) {
				t.Fatalf("encoded value is not valid JSON: %s", encoded)
			}
			if tt.wantPassthrough {
				if string(encoded) != tt.raw {
					t.Errorf("expected valid JSON to pass through untouched\n got: %s\nwant: %s", encoded, tt.raw)
				}
				if encoded[0] != '{' {
					t.Errorf("expected an Android configuration to stay a JSON object, got: %s", encoded)
				}
			} else if encoded[0] != '"' {
				t.Errorf("expected non-JSON input to be wrapped in a JSON string (Fleet: \"expected configuration as a JSON string containing the XML\"), got: %s", encoded)
			}
			// The contract that actually matters: whatever escaping the encoder
			// applies, Fleet gets the original bytes back.
			if got := DecodeAppConfiguration(encoded); got != tt.raw {
				t.Errorf("round trip failed\n got: %q\nwant: %q", got, tt.raw)
			}
		})
	}
}

// TestEncodeAppConfiguration_malformedJSON pins the encoder's rejection of
// input that clearly means to be JSON but doesn't parse. Without this guard
// the encoder would wrap the broken document in a JSON string and Fleet's
// Android path would complain about the configuration not being an object —
// an error pointing at the wrong problem.
func TestEncodeAppConfiguration_malformedJSON(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{name: "trailing comma", raw: `{"a":1,}`},
		{name: "bom prefixed json", raw: "\uFEFF" + `{"a":1}`},
		{name: "unclosed object", raw: `{"managedConfiguration":`},
		{name: "leading whitespace then broken object", raw: "  \n\t" + `{"a":}`},
		{name: "broken array", raw: `[1,2,`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := EncodeAppConfiguration(tt.raw); err == nil {
				t.Errorf("expected an invalid-JSON error for %q, got nil", tt.raw)
			}
		})
	}
}

// TestSameAppConfiguration pins the semantic comparison Read uses to decide
// whether Fleet's echoed configuration differs from what the user wrote. The
// pre-quoted case is the regression that motivated it: Encode passes an
// already-quoted JSON string through, Decode unquotes it, so a byte comparison
// between config and echo would never converge.
func TestSameAppConfiguration(t *testing.T) {
	tests := []struct {
		name string
		a    string
		b    string
		want bool
	}{
		{
			name: "identical xml",
			a:    `<dict><key>a</key><string>b</string></dict>`,
			b:    `<dict><key>a</key><string>b</string></dict>`,
			want: true,
		},
		{
			name: "pre-quoted xml equals its unquoted echo",
			a:    `"<dict><key>a</key><string>b</string></dict>"`,
			b:    `<dict><key>a</key><string>b</string></dict>`,
			want: true,
		},
		{
			name: "json key order is insignificant",
			a:    `{"b":2,"a":1}`,
			b:    `{"a":1,"b":2}`,
			want: true,
		},
		{
			name: "json whitespace is insignificant",
			a:    `{ "a": 1 }`,
			b:    `{"a":1}`,
			want: true,
		},
		{
			name: "different xml payloads differ",
			a:    `<dict><key>a</key><string>b</string></dict>`,
			b:    `<dict><key>a</key><string>c</string></dict>`,
			want: false,
		},
		{
			name: "different json values differ",
			a:    `{"a":1}`,
			b:    `{"a":2}`,
			want: false,
		},
		{
			name: "empty equals empty",
			a:    "",
			b:    "",
			want: true,
		},
		{
			name: "empty differs from non-empty",
			a:    "",
			b:    `{"a":1}`,
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SameAppConfiguration(tt.a, tt.b); got != tt.want {
				t.Errorf("SameAppConfiguration(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

// TestClient_PatchSoftwarePackage_NoTeamSendsFleetIDZero is the regression test
// for the bug this endpoint had: the scope was only sent when TeamID was
// non-nil, so every metadata update of a package with no team failed against a
// live Fleet v4.90.0 with HTTP 400 "fleet_id is required; enter 0 for
// unassigned". Fleet's decoder reads the scope out of the parsed form only, so
// the assertion is on the multipart body — a query parameter does not satisfy
// the server-side check.
func TestClient_PatchSoftwarePackage_NoTeamSendsFleetIDZero(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("expected no query string, the scope belongs in the form: %q", r.URL.RawQuery)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("failed to parse multipart form: %v", err)
		}
		if got := r.FormValue("fleet_id"); got != "0" {
			t.Errorf("expected fleet_id form field '0' for a nil team, got: %q", got)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	if err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{}); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_PatchSoftwarePackage_OmitsNilScripts pins the nil-means-omit
// contract on the script fields. A caller that does not manage a script leaves
// the pointer nil, and the field must then be absent from the form so Fleet
// keeps the script it generated — sending "" would wipe it. This is what lets a
// Fleet Maintained App take an unrelated metadata update without losing the
// install script Fleet maintains upstream.
func TestClient_PatchSoftwarePackage_OmitsNilScripts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("failed to parse multipart form: %v", err)
		}
		// pre_install_query joined the nil-omit group in Fleet 4.91, which
		// introduced the first Fleet-generated pre-install query: a patch
		// policy's patch_when_closed makes Fleet write a managed query onto the
		// installer, and sending "" would wipe it.
		for _, field := range []string{"install_script", "uninstall_script", "pre_install_query"} {
			if _, present := r.MultipartForm.Value[field]; present {
				t.Errorf("expected %s absent for a nil pointer, got: %q", field, r.FormValue(field))
			}
		}
		// post_install_script has no Fleet-generated default, so it keeps its
		// always-send shape and an unrelated update applies it verbatim.
		for _, field := range []string{"post_install_script", "self_service"} {
			if _, present := r.MultipartForm.Value[field]; !present {
				t.Errorf("expected %s to be sent unconditionally", field)
			}
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	teamID := 3
	err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{
		TeamID:      &teamID,
		SelfService: true,
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_PatchSoftwarePackage_SendsEmptyScriptWhenSet is the other half of
// the pointer contract: a pointer to "" is an explicit request to clear the
// script, so the field must be present-and-empty rather than dropped. Without
// this, "omit" and "clear" would be indistinguishable on the wire.
func TestClient_PatchSoftwarePackage_SendsEmptyScriptWhenSet(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("failed to parse multipart form: %v", err)
		}
		values, present := r.MultipartForm.Value["install_script"]
		if !present {
			t.Fatal("expected install_script present for a pointer to empty (explicit clear)")
		}
		if len(values) != 1 || values[0] != "" {
			t.Errorf("expected a single empty install_script value, got: %v", values)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
	err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{
		InstallScript: strPtr(""),
	})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// TestClient_SoftwarePackageNameListsNeverCarryJSON is a guard on the whole
// class of bug rather than one field: Fleet takes every occurrence of these
// keys verbatim as a label or category name, so any value that still looks
// JSON-encoded means the client is handing Fleet a name that cannot exist.
// It covers both multipart endpoints, since each builds its own form.
func TestClient_SoftwarePackageNameListsNeverCarryJSON(t *testing.T) {
	nameListKeys := []string{"labels_include_any", "labels_exclude_any", "labels_include_all", "categories"}

	assertNoJSON := func(t *testing.T, r *http.Request) {
		t.Helper()
		for _, key := range nameListKeys {
			for _, v := range r.MultipartForm.Value[key] {
				if strings.ContainsAny(v, `[]"`) {
					t.Errorf("%s: value %q is JSON-encoded; Fleet would read it as a literal name", key, v)
				}
			}
		}
	}

	include := []string{"Workstations", "Engineering"}
	categories := []string{"Browsers", "Productivity"}

	t.Run("upload", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					t.Fatalf("parse multipart: %v", err)
				}
				assertNoJSON(t, r)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"software_package": map[string]any{"team_id": 1, "title_id": 9},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(getSoftwareTitleResponse{SoftwareTitle: &SoftwareTitle{ID: 9, Name: "test.pkg"}})
		}))
		defer server.Close()

		client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
		if _, err := client.UploadSoftwarePackage(context.Background(), &UploadSoftwarePackageRequest{
			Software:         []byte("bytes"),
			Filename:         "test.pkg",
			Categories:       categories,
			LabelsIncludeAny: &include,
		}); err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
	})

	t.Run("patch", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatalf("parse multipart: %v", err)
			}
			assertNoJSON(t, r)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		client, _ := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
		if err := client.PatchSoftwarePackage(context.Background(), 42, &PatchSoftwarePackageRequest{
			LabelsIncludeAny: &include,
			Categories:       &categories,
		}); err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
	})
}

// TestClient_SoftwarePackageRejectsLoneEmptyName pins the fail-closed guard on
// the one input the repeated-field encoding cannot represent safely: a list
// holding a single empty name is byte-identical on the wire to an explicit
// clear, so accepting it would drop the software's label targeting and make it
// available to every host. The request must not reach Fleet at all.
func TestClient_SoftwarePackageRejectsLoneEmptyName(t *testing.T) {
	for _, key := range []string{"labels_include_any", "labels_exclude_any", "labels_include_all", "categories"} {
		t.Run(key, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("%s: request must not be sent for a lone empty name", key)
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()

			client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
			lone := []string{""}
			req := &PatchSoftwarePackageRequest{}
			switch key {
			case "labels_include_any":
				req.LabelsIncludeAny = &lone
			case "labels_exclude_any":
				req.LabelsExcludeAny = &lone
			case "labels_include_all":
				req.LabelsIncludeAll = &lone
			case "categories":
				req.Categories = &lone
			}
			err := client.PatchSoftwarePackage(context.Background(), 42, req)
			if err == nil {
				t.Fatalf("%s: expected an error for a lone empty name, got nil", key)
			}
			if !strings.Contains(err.Error(), key) {
				t.Errorf("error should name the offending field, got: %v", err)
			}
		})
	}

	t.Run("upload", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("upload must not be sent for a lone empty name")
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key", VerifyTLS: false})
		lone := []string{""}
		if _, err := client.UploadSoftwarePackage(context.Background(), &UploadSoftwarePackageRequest{
			Software: []byte("bytes"), Filename: "a.pkg", LabelsIncludeAny: &lone,
		}); err == nil {
			t.Fatal("expected an error for a lone empty name, got nil")
		}
	})
}

// TestGetSoftwareTitleInFleet pins that an Unassigned (nil) fleet is sent as
// team_id=0: since Fleet 4.95 an unscoped request omits the Unassigned
// installer.
func TestGetSoftwareTitleInFleet(t *testing.T) {
	five := 5
	for name, tc := range map[string]struct {
		teamID *int
		want   string
	}{
		"unassigned": {nil, "0"},
		"fleet":      {&five, "5"},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.URL.Query()["team_id"]
				_ = json.NewEncoder(w).Encode(getSoftwareTitleResponse{SoftwareTitle: &SoftwareTitle{ID: 1}})
			}))
			defer server.Close()
			client, err := NewClient(ClientConfig{ServerVersion: "4.95.0", ServerAddress: server.URL, APIKey: "test-api-key"})
			if err != nil {
				t.Fatalf("failed to create client: %v", err)
			}
			if _, err := client.GetSoftwareTitleInFleet(context.Background(), 1, tc.teamID); err != nil {
				t.Fatalf("GetSoftwareTitleInFleet: %v", err)
			}
			if len(got) != 1 || got[0] != tc.want {
				t.Errorf("team_id = %v, want [%s]", got, tc.want)
			}
		})
	}
}

// TestClient_ListSoftwareTitlesAITool pins Fleet 4.95's ai_tool filter: sent
// as true only when set, and the response flag kept as nil when Fleet omits it
// (Fleet Free) so it is not mistaken for false.
func TestClient_ListSoftwareTitlesAITool(t *testing.T) {
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Has("ai_tool") {
			got = append(got, q.Get("ai_tool"))
		} else {
			got = append(got, "<absent>")
		}
		_, _ = w.Write([]byte(`{"count":3,"software_titles":[{"id":1,"ai_tool":true},{"id":2,"ai_tool":false},{"id":3}]}`))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key"})
	ctx := context.Background()
	if _, _, err := client.ListSoftwareTitles(ctx, SoftwareTitleListOptions{}); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	titles, _, err := client.ListSoftwareTitles(ctx, SoftwareTitleListOptions{AITool: true})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if !slices.Equal(got, []string{"<absent>", "true"}) {
		t.Errorf("expected ai_tool absent then true, got %q", got)
	}
	if len(titles) != 3 {
		t.Fatalf("expected 3 titles, got %d", len(titles))
	}
	if titles[0].AITool == nil || !*titles[0].AITool {
		t.Errorf("expected title 1 ai_tool=true, got %v", titles[0].AITool)
	}
	if titles[1].AITool == nil || *titles[1].AITool {
		t.Errorf("expected title 2 ai_tool=false, got %v", titles[1].AITool)
	}
	if titles[2].AITool != nil {
		t.Errorf("expected title 3 ai_tool=nil when omitted, got %v", *titles[2].AITool)
	}
}

// TestClient_ListSoftwareVersionsAITool checks the ai_tool filter reaches every
// page of the versions walk and is left out when not set.
func TestClient_ListSoftwareVersionsAITool(t *testing.T) {
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Has("ai_tool") {
			got = append(got, q.Get("page")+":"+q.Get("ai_tool"))
		} else {
			got = append(got, q.Get("page")+":<absent>")
		}
		if q.Get("page") == "" {
			_, _ = w.Write([]byte(`{"count":2,"software":[{"id":1,"ai_tool":true}],"meta":{"has_next_results":true}}`))
			return
		}
		_, _ = w.Write([]byte(`{"count":2,"software":[{"id":2}],"meta":{"has_next_results":false}}`))
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "test-api-key"})
	ctx := context.Background()
	versions, _, err := client.ListSoftwareVersions(ctx, SoftwareVersionListOptions{AITool: true})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if _, _, err := client.ListSoftwareVersions(ctx, SoftwareVersionListOptions{}); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	want := []string{":true", "1:true", ":<absent>", "1:<absent>"}
	if !slices.Equal(got, want) {
		t.Errorf("expected ai_tool per page %q, got %q", want, got)
	}
	if len(versions) != 2 || versions[0].AITool == nil || !*versions[0].AITool || versions[1].AITool != nil {
		t.Errorf("expected ai_tool true then nil, got %+v", versions)
	}
}

func TestClient_AddFleetMaintainedApp_fleet5(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/fleet/version":
			_, _ = w.Write([]byte(`{"version":"5.0.0"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/fleet/software/fleet_maintained_apps":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if _, ok := body["team_id"]; ok || body["fleet_id"] != float64(5) {
				t.Errorf("expected fleet_id 5 and no team_id, got %v", body)
			}
			_, _ = w.Write([]byte(`{"software_title_id":200}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/fleet/software/titles/200":
			if q := r.URL.Query(); q.Has("team_id") || q.Get("fleet_id") != "5" {
				t.Errorf("expected fleet_id=5 and no team_id, got %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"software_title":{"id":200,"name":"Firefox"}}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	client, _ := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "k"})
	title, err := client.AddFleetMaintainedApp(context.Background(), &AddFleetMaintainedAppRequest{FleetMaintainedAppID: 1, TeamID: 5})
	if err != nil || title.ID != 200 {
		t.Fatalf("AddFleetMaintainedApp = %+v, %v", title, err)
	}
}
