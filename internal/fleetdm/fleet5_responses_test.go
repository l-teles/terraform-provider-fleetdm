package fleetdm

import (
	"encoding/json"
	"testing"
)

func TestHost_decodesFleetNames(t *testing.T) {
	cases := map[string]string{
		"fleet5": `{"id":1,"fleet_id":7,"fleet_name":"Workstations","mdm":{"apple_settings":{"disk_encryption":"verified"}}}`,
		"fleet4": `{"id":1,"team_id":7,"team_name":"Workstations","fleet_id":7,"fleet_name":"Workstations","mdm":{"macos_settings":{"disk_encryption":"verified"}}}`,
	}
	for name, body := range cases {
		var h Host
		if err := json.Unmarshal([]byte(body), &h); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if h.ID != 1 || h.TeamID == nil || *h.TeamID != 7 || h.TeamName != "Workstations" {
			t.Errorf("%s: fleet not decoded: %+v", name, h)
		}
		if h.MDM == nil || h.MDM.MacOSSettings == nil || h.MDM.MacOSSettings.DiskEncryption == nil ||
			*h.MDM.MacOSSettings.DiskEncryption != "verified" {
			t.Errorf("%s: apple settings not decoded: %+v", name, h.MDM)
		}
	}

	var unassigned Host
	if err := json.Unmarshal([]byte(`{"id":2,"fleet_id":null,"fleet_name":null}`), &unassigned); err != nil {
		t.Fatal(err)
	}
	if unassigned.TeamID != nil || unassigned.TeamName != "" {
		t.Errorf("a host without a fleet must decode as unassigned, got %+v", unassigned)
	}
}

func TestFleetIDResponses(t *testing.T) {
	for name, body := range map[string]string{"fleet5": `{"fleet_id":7}`, "fleet4": `{"team_id":7}`} {
		var p MDMConfigProfile
		var b BootstrapPackage
		var s Script
		for _, target := range []any{&p, &b, &s} {
			if err := json.Unmarshal([]byte(body), target); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if p.TeamID == nil || *p.TeamID != 7 || b.TeamID != 7 || s.TeamID == nil || *s.TeamID != 7 {
			t.Errorf("%s: profile %+v, bootstrap %+v, script %+v", name, p.TeamID, b.TeamID, s.TeamID)
		}
	}
}

func TestSoftwareTitle_packagesStandInForRemovedObjects(t *testing.T) {
	// Fleet 5 sends only the lists.
	var t5 SoftwareTitle
	// Fleet 5 app_store_apps entries carry the latest version as "version"
	// and the version's display name as "name" (server/fleet/vpp.go at 5.0.0).
	body := `{"id":3,"name":"Example App","packages":[{"name":"first.pkg","version":"1.0","self_service":true},{"name":"second.pkg"}],
		"app_store_apps":[{"app_store_id":"111","platform":"ios","version":"4.2.1","name":"4.2.1 (900)","vpp_token":{"id":4}},{"app_store_id":"222"}]}`
	if err := json.Unmarshal([]byte(body), &t5); err != nil {
		t.Fatal(err)
	}
	if t5.SoftwarePackage == nil || t5.SoftwarePackage.Name != "first.pkg" || !t5.SoftwarePackage.SelfService {
		t.Errorf("the first-added package must stand in for software_package: %+v", t5.SoftwarePackage)
	}
	if t5.AppStoreApp == nil || t5.AppStoreApp.AdamID != "111" || t5.AppStoreApp.VPPToken == nil || t5.AppStoreApp.VPPToken.ID != 4 {
		t.Errorf("the first-added app must stand in for app_store_app: %+v", t5.AppStoreApp)
	}
	if t5.AppStoreApp != nil && (t5.AppStoreApp.LatestVersion != "4.2.1" || t5.AppStoreApp.Name != "Example App") {
		t.Errorf("want latest version 4.2.1 and the title's name, got %q / %q", t5.AppStoreApp.LatestVersion, t5.AppStoreApp.Name)
	}

	// Fleet 4 also sends the objects, which are kept.
	var t4 SoftwareTitle
	body = `{"id":3,"software_package":{"name":"legacy.pkg"},"packages":[{"name":"other.pkg"}],
		"app_store_app":{"app_store_id":"999"},"app_store_apps":[{"app_store_id":"111"}]}`
	if err := json.Unmarshal([]byte(body), &t4); err != nil {
		t.Fatal(err)
	}
	if t4.SoftwarePackage.Name != "legacy.pkg" || t4.AppStoreApp.AdamID != "999" {
		t.Errorf("Fleet 4 objects must win: %+v %+v", t4.SoftwarePackage, t4.AppStoreApp)
	}

	var none SoftwareTitle
	if err := json.Unmarshal([]byte(`{"id":4,"packages":[],"app_store_apps":null}`), &none); err != nil {
		t.Fatal(err)
	}
	if none.SoftwarePackage != nil || none.AppStoreApp != nil {
		t.Errorf("a title without installers must have none: %+v", none)
	}
}
