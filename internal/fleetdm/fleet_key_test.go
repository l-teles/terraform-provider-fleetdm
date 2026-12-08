package fleetdm

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// recordedRequest is what a recordingServer saw for one non-version request.
type recordedRequest struct {
	Method string
	Path   string
	Query  map[string][]string
	JSON   map[string]json.RawMessage
	Form   map[string][]string
}

// recordingServer serves /version as version (404 when empty), answers every
// other request with respond, and records them.
func recordingServer(t *testing.T, version, respond string) (*Client, *[]recordedRequest, *int) {
	t.Helper()
	var mu sync.Mutex
	var reqs []recordedRequest
	versionCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/api/v1/fleet/version" {
			versionCalls++
			if version == "" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"not found"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(VersionInfo{Version: version})
			return
		}
		rec := recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query()}
		mediaType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType == "multipart/form-data" {
			form, err := multipart.NewReader(r.Body, params["boundary"]).ReadForm(1 << 20)
			if err != nil {
				t.Errorf("reading form: %v", err)
			} else {
				rec.Form = form.Value
			}
		} else if body, _ := io.ReadAll(r.Body); len(body) > 0 {
			_ = json.Unmarshal(body, &rec.JSON)
		}
		reqs = append(reqs, rec)
		_, _ = w.Write([]byte(respond))
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "k"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client, &reqs, &versionCalls
}

func TestFleetKey_queryParam(t *testing.T) {
	for version, want := range map[string]string{"4.95.0": "team_id", "5.0.0": "fleet_id"} {
		client, reqs, _ := recordingServer(t, version, `{"scripts":[]}`)
		if _, err := client.ListScripts(context.Background(), intPtr(3)); err != nil {
			t.Fatalf("%s: ListScripts: %v", version, err)
		}
		q := (*reqs)[0].Query
		if got := q[want]; len(got) != 1 || got[0] != "3" {
			t.Errorf("%s: want %s=3, got query %v", version, want, q)
		}
		if other := map[string]string{"team_id": "fleet_id", "fleet_id": "team_id"}[want]; q[other] != nil {
			t.Errorf("%s: unexpected %s in query %v", version, other, q)
		}
	}
}

func TestFleetKey_queryParamInEndpoint(t *testing.T) {
	for version, want := range map[string]string{"4.95.0": "team_id", "5.0.0": "fleet_id"} {
		client, reqs, _ := recordingServer(t, version, `{}`)
		if err := client.DeleteSoftwarePackage(context.Background(), 9, nil); err != nil {
			t.Fatalf("%s: DeleteSoftwarePackage: %v", version, err)
		}
		r := (*reqs)[0]
		if r.Path != "/api/v1/fleet/software/titles/9/available_for_install" || len(r.Query[want]) != 1 || r.Query[want][0] != "0" {
			t.Errorf("%s: want %s=0 on the available_for_install path, got %s %v", version, want, r.Path, r.Query)
		}
		if len(r.Query) != 1 {
			t.Errorf("%s: unexpected query %v", version, r.Query)
		}
	}
}

func TestFleetKey_jsonBody(t *testing.T) {
	for version, want := range map[string]string{"4.95.0": "team_id", "5.0.0": "fleet_id"} {
		client, reqs, _ := recordingServer(t, version, `{"software_title_id":1}`)
		_, err := client.AddAppStoreApp(context.Background(), &AddAppStoreAppRequest{AppStoreID: "app", TeamID: 0})
		if err != nil {
			t.Fatalf("%s: AddAppStoreApp: %v", version, err)
		}
		body := (*reqs)[0].JSON
		if string(body[want]) != "0" {
			t.Errorf("%s: want %s=0 in body %v", version, want, body)
		}
		if other := map[string]string{"team_id": "fleet_id", "fleet_id": "team_id"}[want]; body[other] != nil {
			t.Errorf("%s: unexpected %s in body", version, other)
		}
		if string(body["app_store_id"]) != `"app"` {
			t.Errorf("%s: other keys must survive the rename, got %v", version, body)
		}
	}
}

func TestFleetKey_multipartField(t *testing.T) {
	for version, want := range map[string]string{"4.95.0": "team_id", "5.0.0": "fleet_id"} {
		client, reqs, _ := recordingServer(t, version, `{}`)
		err := client.UploadBootstrapPackage(context.Background(), &UploadBootstrapPackageRequest{TeamID: 4, Name: "b.pkg", Package: []byte("x")})
		if err != nil {
			t.Fatalf("%s: UploadBootstrapPackage: %v", version, err)
		}
		form := (*reqs)[0].Form
		if got := form[want]; len(got) != 1 || got[0] != "4" {
			t.Errorf("%s: want form %s=4, got %v", version, want, form)
		}
		if other := map[string]string{"team_id": "fleet_id", "fleet_id": "team_id"}[want]; form[other] != nil {
			t.Errorf("%s: unexpected form field %s", version, other)
		}
	}
}

func TestFleetKey_explicitFleetIDWins(t *testing.T) {
	client, reqs, _ := recordingServer(t, "5.0.0", `{}`)
	body := map[string]int{"team_id": 1, "fleet_id": 2}
	if err := client.Post(context.Background(), "/x", body, nil); err != nil {
		t.Fatalf("Post: %v", err)
	}
	got := (*reqs)[0].JSON
	if string(got["fleet_id"]) != "2" || got["team_id"] != nil {
		t.Errorf("want only fleet_id=2, got %v", got)
	}
}

func TestFleetKey_noTeamKeyNeedsNoVersion(t *testing.T) {
	// /version answers 404, which makes the version unknown.
	client, reqs, versionCalls := recordingServer(t, "", `{}`)
	ctx := context.Background()
	if err := client.Get(ctx, "/x", map[string]string{"page": "1"}, nil); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if err := client.Post(ctx, "/x", []int{1, 2}, nil); err != nil {
		t.Fatalf("Post with a non-object body: %v", err)
	}
	if err := client.Post(ctx, "/x", map[string]string{"name": "n"}, nil); err != nil {
		t.Fatalf("Post: %v", err)
	}
	if *versionCalls != 0 || len(*reqs) != 3 {
		t.Errorf("requests without a team key must not look up the version (version calls %d, requests %d)", *versionCalls, len(*reqs))
	}
}

// An unreadable version sends the Fleet 4 request unchanged.
func TestFleetKey_unknownVersionSendsFleet4Request(t *testing.T) {
	client, reqs, _ := recordingServer(t, "", `{"scripts":[]}`)
	if _, err := client.ListScripts(context.Background(), intPtr(1)); err != nil {
		t.Fatalf("ListScripts: %v", err)
	}
	if len(*reqs) != 1 || (*reqs)[0].Query["team_id"][0] != "1" || (*reqs)[0].Query["fleet_id"] != nil {
		t.Errorf("want the Fleet 4 team_id parameter, got %+v", *reqs)
	}
}

// Report delete uses each version's single-report route, and falls back to
// the batch route, which is by ID everywhere, when only the override says
// Fleet 5: on Fleet 4, DELETE /reports/{x} deletes by name.
func TestDeleteQuery_routePerVersion(t *testing.T) {
	cases := []struct {
		name, version, override, method, path string
	}{
		{"Fleet 4", "4.95.0", "", http.MethodDelete, "/api/v1/fleet/reports/id/7"},
		{"Fleet 5", "5.0.0", "", http.MethodDelete, "/api/v1/fleet/reports/7"},
		{"Fleet 4 with a wrong override", "4.95.0", "5.0.0", http.MethodDelete, "/api/v1/fleet/reports/id/7"},
		{"unknown version", "", "", http.MethodDelete, "/api/v1/fleet/reports/id/7"},
		{"unknown version, Fleet 5 override", "", "5.0.0", http.MethodPost, "/api/v1/fleet/reports/delete"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, reqs, _ := recordingServer(t, tc.version, `{"deleted":1}`)
			client.serverVersionOverride = tc.override
			if err := client.DeleteQuery(context.Background(), 7); err != nil {
				t.Fatalf("DeleteQuery: %v", err)
			}
			r := (*reqs)[0]
			if r.Method != tc.method || r.Path != tc.path {
				t.Fatalf("got %s %s, want %s %s", r.Method, r.Path, tc.method, tc.path)
			}
			if tc.method == http.MethodPost && string(r.JSON["ids"]) != "[7]" {
				t.Errorf("batch delete body = %v, want ids [7]", r.JSON)
			}
		})
	}
}

func TestGetHostByIdentifier_pathPerVersion(t *testing.T) {
	for version, want := range map[string]string{
		"4.95.0": "/api/v1/fleet/hosts/identifier/ABC123",
		"5.0.0":  "/api/v1/fleet/hosts/ABC123",
	} {
		client, reqs, _ := recordingServer(t, version, `{"host":{"id":3}}`)
		h, err := client.GetHostByIdentifier(context.Background(), "ABC123")
		if err != nil || h.ID != 3 {
			t.Fatalf("%s: GetHostByIdentifier = %+v, %v", version, h, err)
		}
		if r := (*reqs)[0]; r.Path != want {
			t.Errorf("%s: want GET %s, got %s", version, want, r.Path)
		}
	}
}

func TestUser_decodesFleetRoles(t *testing.T) {
	for name, body := range map[string]string{
		"fleet5": `{"id":1,"fleets":[{"id":7,"name":"Workstations","role":"observer"}]}`,
		"fleet4": `{"id":1,"teams":[{"id":7,"name":"Workstations","role":"observer"}],"fleets":[{"id":7,"name":"Workstations","role":"observer"}]}`,
		"legacy": `{"id":1,"teams":[{"id":7,"name":"Workstations","role":"observer"}]}`,
	} {
		var u User
		if err := json.Unmarshal([]byte(body), &u); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if u.ID != 1 || len(u.Teams) != 1 || u.Teams[0].ID != 7 || u.Teams[0].Role != "observer" {
			t.Errorf("%s: decoded %+v", name, u)
		}
	}
}

func TestFleetKey_userTeamsBody(t *testing.T) {
	for version, want := range map[string]string{"4.95.0": "teams", "5.0.0": "fleets"} {
		client, reqs, _ := recordingServer(t, version, `{"user":{"id":1}}`)
		_, err := client.UpdateUser(context.Background(), 1, UpdateUserRequest{Teams: []UserTeam{{ID: 7, Role: "observer"}}})
		if err != nil {
			t.Fatalf("%s: UpdateUser: %v", version, err)
		}
		body := (*reqs)[0].JSON
		if body[want] == nil || len(body) != 1 {
			t.Errorf("%s: want only %q in body, got %v", version, want, body)
		}
	}
}

func TestFleetKey_teamNameQueryParam(t *testing.T) {
	client, reqs, _ := recordingServer(t, "5.0.0", `{}`)
	if err := client.Get(context.Background(), "/x", map[string]string{"team_name": "a", "per_page": "1"}, nil); err != nil {
		t.Fatal(err)
	}
	q := (*reqs)[0].Query
	if q["fleet_name"] == nil || q["team_name"] != nil || q["per_page"] == nil {
		t.Errorf("want fleet_name and per_page, got %v", q)
	}
}

func TestListHosts_removedFilterNames(t *testing.T) {
	cases := map[string]struct{ software, bootstrap string }{
		"4.95.0": {"software_id", "bootstrap_package"},
		"5.0.0":  {"software_version_id", "macos_bootstrap_package"},
	}
	for version, want := range cases {
		client, reqs, _ := recordingServer(t, version, `{"hosts":[]}`)
		if _, err := client.ListHosts(context.Background(), ListHostsOptions{SoftwareID: 5, BootstrapPackage: "pending"}); err != nil {
			t.Fatalf("%s: ListHosts: %v", version, err)
		}
		q := (*reqs)[0].Query
		if len(q[want.software]) != 1 || q[want.software][0] != "5" || len(q[want.bootstrap]) != 1 || q[want.bootstrap][0] != "pending" {
			t.Errorf("%s: want %s and %s, got %v", version, want.software, want.bootstrap, q)
		}
	}

	// On Fleet 5 both name a software version, so differing values are refused
	// rather than one being dropped; the same value is sent once.
	client, reqs, _ := recordingServer(t, "5.0.0", `{"hosts":[]}`)
	if _, err := client.ListHosts(context.Background(), ListHostsOptions{SoftwareID: 5, SoftwareVersionID: 6}); err == nil {
		t.Error("differing software_id and software_version_id should be refused on Fleet 5")
	}
	if len(*reqs) != 0 {
		t.Errorf("no request should be sent, got %+v", *reqs)
	}
	if _, err := client.ListHosts(context.Background(), ListHostsOptions{SoftwareID: 6, SoftwareVersionID: 6}); err != nil {
		t.Fatal(err)
	}
	if got := (*reqs)[0].Query["software_version_id"]; len(got) != 1 || got[0] != "6" {
		t.Errorf("want software_version_id=6 once, got %v", (*reqs)[0].Query)
	}

	// Filters without a removed name need no version lookup.
	client, _, versionCalls := recordingServer(t, "", `{"hosts":[]}`)
	if _, err := client.ListHosts(context.Background(), ListHostsOptions{Status: "online"}); err != nil {
		t.Fatal(err)
	}
	if *versionCalls != 0 {
		t.Errorf("unexpected version lookups: %d", *versionCalls)
	}
}

func TestCreateConfigProfile_deprecatedLabels(t *testing.T) {
	for version, want := range map[string]string{"4.95.0": "labels", "5.0.0": "labels_include_all"} {
		client, reqs, _ := recordingServer(t, version, `{"profile_uuid":"u"}`)
		_, err := client.CreateConfigProfile(context.Background(), &CreateConfigProfileRequest{
			Filename: "p.mobileconfig", Profile: []byte("x"), Labels: []string{"a", "b"},
		})
		if err != nil {
			t.Fatalf("%s: CreateConfigProfile: %v", version, err)
		}
		form := (*reqs)[0].Form
		if len(form[want]) != 2 || (want == "labels" && form["labels_include_all"] != nil) || (want != "labels" && form["labels"] != nil) {
			t.Errorf("%s: want only %s=[a b], got %v", version, want, form)
		}
	}

	// Labels and LabelsIncludeAll are the same setting, so both is refused.
	for _, version := range []string{"4.95.0", "5.0.0"} {
		client, reqs, _ := recordingServer(t, version, `{"profile_uuid":"u"}`)
		_, err := client.CreateConfigProfile(context.Background(), &CreateConfigProfileRequest{
			Filename: "p.mobileconfig", Profile: []byte("x"), Labels: []string{"a"}, LabelsIncludeAll: []string{"c"},
		})
		if err == nil || len(*reqs) != 0 {
			t.Errorf("%s: want an error and no request, got %v and %d requests", version, err, len(*reqs))
		}
	}
}

// Fleet 5 tries a numeric identifier as a host ID first, so a host found that
// way must also carry the identifier, or it is a different host.
func TestGetHostByIdentifier_fleet5NumericIdentifier(t *testing.T) {
	cases := []struct {
		name    string
		respond string
		wantErr bool
	}{
		{"matched by host ID only", `{"host":{"id":1001,"hardware_serial":"C02XYZ","hostname":"mac-1"}}`, true},
		{"numeric serial", `{"host":{"id":1001,"hardware_serial":"1001"}}`, false},
		{"numeric hostname", `{"host":{"id":1001,"hostname":"1001"}}`, false},
		{"different ID", `{"host":{"id":7,"hardware_serial":"1001"}}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, _, _ := recordingServer(t, "5.0.0", tc.respond)
			_, err := client.GetHostByIdentifier(context.Background(), "1001")
			if (err != nil) != tc.wantErr {
				t.Errorf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestGetHostByIdentifier_fleet4PathEscaped(t *testing.T) {
	client, reqs, _ := recordingServer(t, "4.95.0", `{"host":{"id":3}}`)
	if _, err := client.GetHostByIdentifier(context.Background(), "x?team_id=5"); err != nil {
		t.Fatalf("GetHostByIdentifier: %v", err)
	}
	r := (*reqs)[0]
	if r.Path != "/api/v1/fleet/hosts/identifier/x?team_id=5" || len(r.Query) != 0 {
		t.Errorf("identifier must stay in the path, got path %q query %v", r.Path, r.Query)
	}
}

func TestFleetEndpoint_teamOrderKey(t *testing.T) {
	for version, want := range map[string]string{"4.95.0": "team_name", "5.0.0": "fleet_name"} {
		client, reqs, _ := recordingServer(t, version, `{"hosts":[]}`)
		if err := client.Get(context.Background(), "/hosts?order_key=team_name&per_page=5", nil, nil); err != nil {
			t.Fatalf("%s: Get: %v", version, err)
		}
		if got := (*reqs)[0].Query["order_key"][0]; got != want {
			t.Errorf("%s: order_key = %q, want %q", version, got, want)
		}
	}
}

// Fleet 5 parses the identifier as a number, so leading zeros still match a
// host ID; only a match on the host's own fields counts.
func TestMatchedByHostID(t *testing.T) {
	cases := []struct {
		host       Host
		identifier string
		want       bool
	}{
		{Host{ID: 123}, "123", true},
		{Host{ID: 123}, "0123", true},
		{Host{ID: 123, HardwareSerial: "0123"}, "0123", false},
		{Host{ID: 123, Hostname: "123"}, "123", false},
		{Host{ID: 123}, "124", false},
		{Host{ID: 123}, "abc", false},
		{Host{ID: 123}, "+123", false},
	}
	for _, tc := range cases {
		if got := matchedByHostID(&tc.host, tc.identifier); got != tc.want {
			t.Errorf("matchedByHostID(%+v, %q) = %v, want %v", tc.host, tc.identifier, got, tc.want)
		}
	}
}
