package fleetdm

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Fleet 5 policy automation types. A policy has at most one.
const (
	PolicyAutomationTypeSoftware             = "software"
	PolicyAutomationTypeScript               = "script"
	PolicyAutomationTypeConfigurationProfile = "configuration_profile"
	PolicyAutomationTypeCalendar             = "calendar"
	PolicyAutomationTypeConditionalAccess    = "conditional_access"
	PolicyAutomationTypeWebhookOrTicket      = "webhook_or_ticket"
)

// policyAutomationAttr names the request field behind each automation type,
// for error messages.
var policyAutomationAttr = map[string]string{
	PolicyAutomationTypeSoftware:             "software_title_id",
	PolicyAutomationTypeScript:               "script_id",
	PolicyAutomationTypeConfigurationProfile: "profile_uuid",
	PolicyAutomationTypeCalendar:             "calendar_events_enabled",
	PolicyAutomationTypeConditionalAccess:    "conditional_access_enabled",
}

// oneAutomation returns the single automation type of a Fleet 5 request, or
// an error naming the fields when more than one is set.
func oneAutomation(wanted []string) (string, error) {
	switch len(wanted) {
	case 0:
		return "", nil
	case 1:
		return wanted[0], nil
	}
	attrs := make([]string, len(wanted))
	for i, a := range wanted {
		attrs[i] = policyAutomationAttr[a]
	}
	return "", fmt.Errorf("a policy can have only one automation on Fleet 5, but this one sets %s", strings.Join(attrs, ", "))
}

// toJSONMap renders v as a JSON object map, so a Fleet 5 body can be derived
// from the Fleet 4 one without restating every field.
func toJSONMap(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// fleet5Body renders the create request for Fleet 5's POST /policies: the
// scope moves into fleet_id, the automation into automation_type, and a patch
// policy names its app with software_title_id.
func (r CreatePolicyRequest) fleet5Body(teamID *int) (map[string]any, error) {
	var wanted []string
	if r.SoftwareTitleID != nil && *r.SoftwareTitleID != 0 {
		wanted = append(wanted, PolicyAutomationTypeSoftware)
	}
	if r.ScriptID != nil && *r.ScriptID != 0 {
		wanted = append(wanted, PolicyAutomationTypeScript)
	}
	if r.ProfileUUID != nil && *r.ProfileUUID != "" {
		wanted = append(wanted, PolicyAutomationTypeConfigurationProfile)
	}
	if r.CalendarEventsEnabled {
		wanted = append(wanted, PolicyAutomationTypeCalendar)
	}
	if r.ConditionalAccessEnabled {
		wanted = append(wanted, PolicyAutomationTypeConditionalAccess)
	}
	automation, err := oneAutomation(wanted)
	if err != nil {
		return nil, err
	}

	body, err := toJSONMap(r)
	if err != nil {
		return nil, err
	}
	delete(body, "patch_software_title_id")
	if r.Type == "patch" && r.PatchSoftwareTitleID != nil {
		if r.SoftwareTitleID != nil && *r.SoftwareTitleID != *r.PatchSoftwareTitleID {
			return nil, fmt.Errorf("on Fleet 5 a patch policy's software_title_id must be its patch_software_title_id")
		}
		// software_title_id names the patched app; automation_type "software"
		// additionally installs it, as an explicit software_title_id did before.
		body["software_title_id"] = *r.PatchSoftwareTitleID
	}
	if automation != "" {
		body["automation_type"] = automation
	}
	if hasFleet5Scope(teamID) {
		body["fleet_id"] = *teamID
	}
	return body, nil
}

// fleet5Body renders the update request for Fleet 5's PATCH /policies/{id}.
// The automation fields become one automation_type: sent with its item when
// the policy should have that automation, null when the update clears the
// one it had, and left out otherwise, so an automation Terraform doesn't
// manage (such as webhook_or_ticket) is kept.
func (r UpdatePolicyRequest) fleet5Body() (map[string]any, error) {
	var wanted []string
	cleared := false

	titleID, hasTitle := r.SoftwareTitleID.Get()
	if hasTitle {
		wanted = append(wanted, PolicyAutomationTypeSoftware)
	} else if !r.SoftwareTitleID.IsZero() {
		cleared = true
	}
	scriptID, hasScript := r.ScriptID.Get()
	if hasScript {
		wanted = append(wanted, PolicyAutomationTypeScript)
	} else if !r.ScriptID.IsZero() {
		cleared = true
	}
	if r.ProfileUUID != nil {
		if *r.ProfileUUID != "" {
			wanted = append(wanted, PolicyAutomationTypeConfigurationProfile)
		} else {
			cleared = true
		}
	}
	for _, f := range []struct {
		flag       *bool
		automation string
	}{
		{r.CalendarEventsEnabled, PolicyAutomationTypeCalendar},
		{r.ConditionalAccessEnabled, PolicyAutomationTypeConditionalAccess},
	} {
		switch {
		case f.flag == nil:
		case *f.flag:
			wanted = append(wanted, f.automation)
		default:
			cleared = true
		}
	}
	automation, err := oneAutomation(wanted)
	if err != nil {
		return nil, err
	}

	body, err := toJSONMap(r)
	if err != nil {
		return nil, err
	}
	for _, k := range []string{"calendar_events_enabled", "conditional_access_enabled",
		"software_title_id", "software_package_id", "script_id", "profile_uuid"} {
		delete(body, k)
	}
	switch automation {
	case "":
		if cleared {
			body["automation_type"] = nil
		}
		return body, nil
	case PolicyAutomationTypeSoftware:
		body["software_title_id"] = titleID
		if r.SoftwarePackageID != nil {
			body["software_package_id"] = *r.SoftwarePackageID
		}
	case PolicyAutomationTypeScript:
		body["script_id"] = scriptID
	case PolicyAutomationTypeConfigurationProfile:
		body["profile_uuid"] = *r.ProfileUUID
	}
	body["automation_type"] = automation
	return body, nil
}

// UnmarshalJSON reads both response shapes: Fleet 5 names the scope fleet_id
// and reports the automation as automation_type instead of the calendar and
// conditional access booleans.
func (p *Policy) UnmarshalJSON(b []byte) error {
	type plain Policy
	var aux struct {
		plain
		FleetID                  *int  `json:"fleet_id"`
		CalendarEventsEnabled    *bool `json:"calendar_events_enabled"`
		ConditionalAccessEnabled *bool `json:"conditional_access_enabled"`
	}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	*p = Policy(aux.plain)
	if p.TeamID == nil {
		p.TeamID = aux.FleetID
	}
	automation := ""
	if p.AutomationType != nil {
		automation = *p.AutomationType
	}
	p.CalendarEventsEnabled = automation == PolicyAutomationTypeCalendar
	if aux.CalendarEventsEnabled != nil {
		p.CalendarEventsEnabled = *aux.CalendarEventsEnabled
	}
	p.ConditionalAccessEnabled = automation == PolicyAutomationTypeConditionalAccess
	if aux.ConditionalAccessEnabled != nil {
		p.ConditionalAccessEnabled = *aux.ConditionalAccessEnabled
	}
	return nil
}
