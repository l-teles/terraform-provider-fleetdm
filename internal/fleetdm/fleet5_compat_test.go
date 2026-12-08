package fleetdm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func mustJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("bad JSON %q: %v", s, err)
	}
	return v
}

func assertJSONEqual(t *testing.T, got []byte, want string) {
	t.Helper()
	if !reflect.DeepEqual(mustJSON(t, string(got)), mustJSON(t, want)) {
		t.Errorf("JSON mismatch\n got: %s\nwant: %s", got, want)
	}
}

func TestToFleet5Request_renamesAndDrops(t *testing.T) {
	in := `{
		"org_info": {"org_name": "o", "org_logo_url": "d", "org_logo_url_dark_mode": "d",
			"org_logo_url_light_background": "l", "org_logo_url_light_mode": "l"},
		"server_settings": {"live_query_disabled": true, "query_reports_disabled": false,
			"scripts_disabled": false, "ai_features_disabled": true},
		"webhook_settings": {"failing_policies_webhook": {"enable_failing_policies_webhook": true, "policy_ids": []}},
		"mdm": {"enable_recovery_lock_password": true, "windows_migration_enabled": false,
			"macos_settings": {"enable_disk_encryption": true},
			"windows_settings": {"enable_managed_local_account": true}},
		"agent_options": {"mdm": {"enable_recovery_lock_password": "<kept>"}}
	}`
	out, err := toFleet5Request([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, out, `{
		"org_info": {"org_name": "o", "org_logo_url_dark_mode": "d", "org_logo_url_light_mode": "l"},
		"server_settings": {"live_reporting_disabled": true, "discard_reports_data": false, "ai_features_disabled": true},
		"webhook_settings": {"failing_policies_webhook": {"enable_failing_policies_webhook": true}},
		"mdm": {"macos_recovery_lock_password_enabled": true, "windows_mdm_migration_enabled": false,
			"apple_settings": {"enable_disk_encryption": true},
			"setup_experience": {"windows_managed_local_account_enabled": true}},
		"agent_options": {"mdm": {"enable_recovery_lock_password": "<kept>"}}
	}`)
	if !strings.Contains(string(out), `"<kept>"`) {
		t.Errorf("agent options were re-escaped: %s", out)
	}
}

func TestToFleet5Request_setupExperienceRoot(t *testing.T) {
	out, err := toFleet5Request([]byte(`{"team_id": 3, "enable_release_device_manually": true,
		"require_all_software_macos": true, "require_all_software_windows": false, "manual_agent_install": true,
		"enable_managed_local_account": true, "end_user_local_account_type": "admin", "lock_end_user_info": true}`))
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, out, `{"fleet_id": 3, "apple_enable_release_device_manually": true,
		"macos_require_all_software": true, "windows_require_all_software": false, "macos_manual_agent_install": true,
		"macos_managed_local_account_enabled": true, "macos_end_user_local_account_type": "admin", "lock_end_user_info": true}`)
}

func TestToFleet5Request_removedKeyWithSettingIsAnError(t *testing.T) {
	for name, body := range map[string]string{
		"scripts_disabled": `{"server_settings": {"scripts_disabled": true}}`,
		"policy_ids":       `{"webhook_settings": {"failing_policies_webhook": {"policy_ids": [1, 2]}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := toFleet5Request([]byte(body))
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("expected an error naming %s, got %v", name, err)
			}
		})
	}
}

func TestToFleet5Request_windowsMLAKeepsOtherWindowsSettings(t *testing.T) {
	out, err := toFleet5Request([]byte(`{"mdm": {"windows_settings": {"enable_managed_local_account": false,
		"enable_disk_encryption": true}, "setup_experience": {"lock_end_user_info": true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, out, `{"mdm": {"windows_settings": {"enable_disk_encryption": true},
		"setup_experience": {"lock_end_user_info": true, "windows_managed_local_account_enabled": false}}}`)
}

func TestFromFleet5Response_addsFleet4Names(t *testing.T) {
	in := `{"server_settings": {"live_reporting_disabled": true, "discard_reports_data": true, "report_cap": 5},
		"org_info": {"org_logo_url_dark_mode": "d", "org_logo_url_light_mode": "l"},
		"mdm": {"macos_recovery_lock_password_enabled": true, "apple_settings": {"enable_disk_encryption": true},
			"windows_mdm_migration_enabled": true, "apple_business_enabled_and_configured": true,
			"windows_settings": {"enable_disk_encryption": false},
			"setup_experience": {"macos_require_all_software": true, "windows_managed_local_account_enabled": true,
				"macos_managed_local_account_enabled": false, "macos_end_user_local_account_type": "admin"}}}`
	out, err := fromFleet5Response([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	var cfg AppConfig
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.ServerSettings.LiveQueryDisabled || !cfg.ServerSettings.QueryReportsDisabled {
		t.Errorf("server settings not mapped: %+v", cfg.ServerSettings)
	}
	if cfg.OrgInfo.OrgLogoURL != "d" || cfg.OrgInfo.OrgLogoURLLightBackground != "l" {
		t.Errorf("logo aliases not mapped: %+v", cfg.OrgInfo)
	}
	m := cfg.MDM
	if m.EnableRecoveryLockPassword == nil || !*m.EnableRecoveryLockPassword ||
		m.MacOSSettings == nil || m.MacOSSettings.EnableDiskEncryption == nil ||
		m.WindowsMigrationEnabled == nil || !*m.WindowsMigrationEnabled || !m.AppleBMEnabledAndConfigured {
		t.Errorf("mdm not mapped: %+v", m)
	}
	if ws := m.WindowsSettings; ws == nil || ws.EnableManagedLocalAccount == nil || !*ws.EnableManagedLocalAccount ||
		ws.EnableDiskEncryption == nil {
		t.Errorf("windows managed local account not mapped: %+v", ws)
	}

	var holder setupExperienceMDMHolder
	if err := json.Unmarshal(out, &holder); err != nil {
		t.Fatal(err)
	}
	se := holder.settings()
	if se == nil || se.RequireAllSoftwareMacOS == nil || !*se.RequireAllSoftwareMacOS ||
		se.EnableManagedLocalAccount == nil || *se.EnableManagedLocalAccount ||
		se.EndUserLocalAccountType == nil || *se.EndUserLocalAccountType != "admin" {
		t.Errorf("setup experience not mapped: %+v", se)
	}
}

func TestFromFleet5Response_fleet4ResponseUnchanged(t *testing.T) {
	in := `{"server_settings":{"live_query_disabled":false,"live_reporting_disabled":true},"agent_options":{"x":"<a>"}}`
	out, err := fromFleet5Response([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, out, in)
}

// compatServer records request bodies and serves version and canned responses.
func compatServer(t *testing.T, version string, respond map[string]string) (*Client, *[]string) {
	t.Helper()
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/fleet/version" {
			_, _ = w.Write([]byte(`{"version":"` + version + `"}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, r.Method+" "+r.URL.RequestURI()+" "+string(b))
		_, _ = w.Write([]byte(respond[r.URL.Path]))
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(ClientConfig{ServerAddress: server.URL, APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	return client, &bodies
}

func TestUpdateAppConfig_bodyPerVersion(t *testing.T) {
	req := &UpdateAppConfigRequest{
		ServerSettings: &ServerSettingsUpdate{LiveQueryDisabled: true},
		MDM:            &MDMSettingsUpdate{EnableRecoveryLockPassword: boolPtr(true)},
	}
	fleet4, _ := json.Marshal(req)
	for version, want := range map[string]string{
		"4.95.0": string(fleet4),
		"5.0.0": `{"server_settings":{"live_reporting_disabled":true,"enable_analytics":false,"discard_reports_data":false,
			"ai_features_disabled":false},"mdm":{"macos_recovery_lock_password_enabled":true}}`,
	} {
		t.Run(version, func(t *testing.T) {
			client, bodies := compatServer(t, version, map[string]string{"/api/v1/fleet/config": `{}`})
			if _, err := client.UpdateAppConfig(context.Background(), req); err != nil {
				t.Fatal(err)
			}
			got := strings.TrimPrefix((*bodies)[0], "PATCH /api/v1/fleet/config ")
			if version == "4.95.0" {
				if got != want {
					t.Errorf("Fleet 4 body changed\n got: %s\nwant: %s", got, want)
				}
				return
			}
			assertJSONEqual(t, []byte(got), want)
		})
	}
}

func TestUpdateTeam_fleet5Body(t *testing.T) {
	client, bodies := compatServer(t, "5.0.0", map[string]string{"/api/v1/fleet/fleets/7": `{"fleet":{"id":7,"mdm":{
		"macos_recovery_lock_password_enabled":true,"apple_settings":{"enable_disk_encryption":true},
		"setup_experience":{"windows_managed_local_account_enabled":true}}}}`})
	team, err := client.UpdateTeam(context.Background(), 7, UpdateTeamRequest{Name: "n", MDM: &TeamMDMSettings{
		EnableRecoveryLockPassword: boolPtr(true),
		MacOSSettings:              &MacOSMDMSettings{EnableDiskEncryption: boolPtr(true)},
		WindowsSettings:            &WindowsMDMSettings{EnableManagedLocalAccount: boolPtr(true)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.TrimPrefix((*bodies)[0], "PATCH /api/v1/fleet/fleets/7 ")
	assertJSONEqual(t, []byte(got), `{"name":"n","description":"","mdm":{"macos_recovery_lock_password_enabled":true,
		"apple_settings":{"enable_disk_encryption":true},"setup_experience":{"windows_managed_local_account_enabled":true}}}`)
	m := team.MDM
	if m.EnableRecoveryLockPassword == nil || !*m.EnableRecoveryLockPassword || m.MacOS() == nil ||
		m.WindowsSettings == nil || m.WindowsSettings.EnableManagedLocalAccount == nil {
		t.Errorf("response not mapped: %+v", m)
	}
}

func TestSetupExperienceSoftware_fleetParamPerVersion(t *testing.T) {
	for version, key := range map[string]string{"4.95.0": "team_id=3", "5.0.0": "fleet_id=3"} {
		client, bodies := compatServer(t, version, map[string]string{"/api/v1/fleet/setup_experience/software": `{"software_titles":[]}`})
		three := 3
		if _, err := client.GetSetupExperienceSoftware(context.Background(), &three, "darwin"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains((*bodies)[0], key) {
			t.Errorf("%s: expected %s in %s", version, key, (*bodies)[0])
		}
	}
}

func TestUpdateSetupExperience_fleet5Body(t *testing.T) {
	client, bodies := compatServer(t, "5.0.0", nil)
	err := client.UpdateSetupExperience(context.Background(), &UpdateSetupExperienceRequest{
		TeamID: 2, RequireAllSoftwareMacOS: boolPtr(true), EnableManagedLocalAccount: boolPtr(true)})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.TrimPrefix((*bodies)[0], "PATCH /api/v1/fleet/setup_experience ")
	assertJSONEqual(t, []byte(got), `{"fleet_id":2,"macos_require_all_software":true,"macos_managed_local_account_enabled":true}`)
}

// A setup_experience that names the macOS managed account flag the Fleet 4.9x
// way keeps it when the response is given a macos_setup object.
func TestFromFleet5Response_renamedManagedAccountFlag(t *testing.T) {
	out, err := fromFleet5Response([]byte(`{"mdm":{"setup_experience":{"enable_create_local_admin_account":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	var h setupExperienceMDMHolder
	if err := json.Unmarshal(out, &h); err != nil {
		t.Fatal(err)
	}
	if got := h.settings(); got == nil || got.EnableManagedLocalAccount == nil || !*got.EnableManagedLocalAccount {
		t.Errorf("EnableManagedLocalAccount = %+v, want true from %s", got, out)
	}
}
