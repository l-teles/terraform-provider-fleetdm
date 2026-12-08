package fleetdm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
)

// fleet5KeyRule maps a Fleet 4 key to its Fleet 5 name inside the objects
// named in scopes ("" is the request or response root). An empty newKey marks
// a key Fleet 5 removed without a replacement. These mirror the `removedkey`
// tags in Fleet 5's server/fleet structs.
type fleet5KeyRule struct {
	scopes []string
	oldKey string
	newKey string
	// replacement names what to use instead of a removed key, for the error.
	replacement string
}

// setupExperienceScopes holds the setup experience keys: the object in app
// config and fleet responses, and the root of PATCH /setup_experience.
var setupExperienceScopes = []string{"setup_experience", "macos_setup", ""}

var fleet5KeyRules = []fleet5KeyRule{
	{scopes: []string{"server_settings"}, oldKey: "live_query_disabled", newKey: "live_reporting_disabled"},
	{scopes: []string{"server_settings"}, oldKey: "query_reports_disabled", newKey: "discard_reports_data"},
	{scopes: []string{"server_settings"}, oldKey: "query_report_cap", newKey: "report_cap"},
	{scopes: []string{"server_settings"}, oldKey: "scripts_disabled",
		replacement: "Fleet 5 has no setting to disable scripts; remove scripts_disabled or set it to false"},

	{scopes: []string{"org_info"}, oldKey: "org_logo_url", newKey: "org_logo_url_dark_mode"},
	{scopes: []string{"org_info"}, oldKey: "org_logo_url_light_background", newKey: "org_logo_url_light_mode"},

	{scopes: []string{"mdm"}, oldKey: "enable_recovery_lock_password", newKey: "macos_recovery_lock_password_enabled"},
	{scopes: []string{"mdm"}, oldKey: "macos_settings", newKey: "apple_settings"},
	{scopes: []string{"mdm"}, oldKey: "macos_setup", newKey: "setup_experience"},
	{scopes: []string{"mdm"}, oldKey: "windows_migration_enabled", newKey: "windows_mdm_migration_enabled"},
	{scopes: []string{"mdm"}, oldKey: "windows_enabled_and_configured", newKey: "windows_mdm_enabled"},
	{scopes: []string{"mdm"}, oldKey: "apple_business_manager", newKey: "apple_business"},
	{scopes: []string{"mdm"}, oldKey: "apple_bm_enabled_and_configured", newKey: "apple_business_enabled_and_configured"},
	{scopes: []string{"mdm"}, oldKey: "apple_bm_terms_expired", newKey: "apple_business_terms_expired"},

	{scopes: setupExperienceScopes, oldKey: "enable_release_device_manually", newKey: "apple_enable_release_device_manually"},
	{scopes: setupExperienceScopes, oldKey: "manual_agent_install", newKey: "macos_manual_agent_install"},
	{scopes: setupExperienceScopes, oldKey: "require_all_software_macos", newKey: "macos_require_all_software"},
	{scopes: setupExperienceScopes, oldKey: "require_all_software_windows", newKey: "windows_require_all_software"},
	{scopes: setupExperienceScopes, oldKey: "enable_managed_local_account", newKey: "macos_managed_local_account_enabled"},
	{scopes: setupExperienceScopes, oldKey: "end_user_local_account_type", newKey: "macos_end_user_local_account_type"},
	{scopes: []string{""}, oldKey: "team_id", newKey: "fleet_id"},

	{scopes: []string{"failing_policies_webhook"}, oldKey: "policy_ids",
		replacement: "Fleet 5 sends a policy to the failing policies webhook when the policy's automation is webhook_or_ticket; remove policy_ids"},
}

// Managed local account keys. Fleet 5 moved the Windows setting out of
// mdm.windows_settings into mdm.setup_experience.
const (
	// legacyMLAKey is the Fleet 4 name of both the macOS and Windows flags.
	legacyMLAKey  = "enable_managed_local_account"
	windowsMLAKey = "windows_managed_local_account_enabled"
	// renamedMLAKey is Fleet 4.9x's setup_experience name for the macOS flag.
	renamedMLAKey = "enable_create_local_admin_account"
)

// walkedKeys are the only keys walkJSON descends into: the scopes the rules
// act on and the response wrappers around them. Everything else, including
// agent options (the user's own JSON), stays byte-for-byte as sent or received.
var walkedKeys = []string{
	"config", "fleet", "fleets", "team", "teams", "settings",
	"mdm", "server_settings", "org_info", "webhook_settings", "failing_policies_webhook",
	"setup_experience", "macos_setup", "windows_settings",
}

// maxWalkDepth bounds the walk: each level re-encodes its subtree, so an
// unbounded walk over a deeply nested response would use memory quadratic in
// its depth. Fleet's own bodies are at most a few levels deep.
const maxWalkDepth = 8

func ruleMatches(r fleet5KeyRule, scope string) bool {
	return slices.Contains(r.scopes, scope)
}

// jsonObject is a decoded JSON object whose values stay raw, so anything the
// rules don't touch is passed through unchanged.
type jsonObject map[string]json.RawMessage

func encodeJSON(v any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// isZeroJSON reports whether raw carries no setting: null, false, 0, "" or an
// empty list or object.
func isZeroJSON(raw json.RawMessage) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return false
	}
	switch t := v.(type) {
	case nil:
		return true
	case bool:
		return !t
	case json.Number:
		return t.String() == "0"
	case string:
		return t == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

// objectFn rewrites one JSON object found under the key scope.
type objectFn func(obj jsonObject, scope string) error

// walkJSON applies fn to every object in raw, innermost first, and returns
// the re-encoded document. Values that aren't objects or arrays are kept as is.
func walkJSON(raw json.RawMessage, scope string, fn objectFn) (json.RawMessage, error) {
	return walkJSONDepth(raw, scope, 0, fn)
}

func walkJSONDepth(raw json.RawMessage, scope string, depth int, fn objectFn) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || depth > maxWalkDepth {
		return raw, nil
	}
	switch trimmed[0] {
	case '{':
		var obj jsonObject
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil, err
		}
		for k, v := range obj {
			if !slices.Contains(walkedKeys, k) {
				continue
			}
			out, err := walkJSONDepth(v, k, depth+1, fn)
			if err != nil {
				return nil, err
			}
			obj[k] = out
		}
		if err := fn(obj, scope); err != nil {
			return nil, err
		}
		return encodeJSON(obj)
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return nil, err
		}
		for i, v := range arr {
			out, err := walkJSONDepth(v, scope, depth+1, fn)
			if err != nil {
				return nil, err
			}
			arr[i] = out
		}
		return encodeJSON(arr)
	}
	return raw, nil
}

// toFleet5Request rewrites a Fleet 4 request body for Fleet 5: renamed keys
// take their new names and removed keys are left out. A removed key that
// still carries a setting is an error, so a configured value isn't dropped.
func toFleet5Request(body []byte) ([]byte, error) {
	out, err := walkJSON(body, "", toFleet5Object)
	if err != nil {
		return nil, fmt.Errorf("failed to build the Fleet 5 request: %w", err)
	}
	return out, nil
}

func toFleet5Object(obj jsonObject, scope string) error {
	if scope == "mdm" {
		if err := moveWindowsMLAToSetupExperience(obj); err != nil {
			return err
		}
	}
	for _, r := range fleet5KeyRules {
		if !ruleMatches(r, scope) {
			continue
		}
		old, ok := obj[r.oldKey]
		if !ok {
			continue
		}
		delete(obj, r.oldKey)
		if r.newKey == "" {
			if !isZeroJSON(old) {
				return fmt.Errorf("fleet 5 removed %q: %s", r.oldKey, r.replacement)
			}
			continue
		}
		if _, exists := obj[r.newKey]; !exists {
			obj[r.newKey] = old
		}
	}
	return nil
}

// moveWindowsMLAToSetupExperience moves windows_settings.enable_managed_local_account
// to setup_experience.windows_managed_local_account_enabled within an mdm object.
func moveWindowsMLAToSetupExperience(mdm jsonObject) error {
	ws, ok, err := childObject(mdm, "windows_settings")
	if err != nil || !ok {
		return err
	}
	val, ok := ws[legacyMLAKey]
	if !ok {
		return nil
	}
	delete(ws, legacyMLAKey)
	if len(ws) == 0 {
		delete(mdm, "windows_settings")
	} else if err := setChild(mdm, "windows_settings", ws); err != nil {
		return err
	}
	seKey := "setup_experience"
	if _, has := mdm[seKey]; !has {
		if _, legacy := mdm["macos_setup"]; legacy {
			seKey = "macos_setup"
		}
	}
	se, _, err := childObject(mdm, seKey)
	if err != nil {
		return err
	}
	if se == nil {
		se = jsonObject{}
	}
	se[windowsMLAKey] = val
	return setChild(mdm, seKey, se)
}

// fromFleet5Response adds the Fleet 4 name of every renamed key a response
// carries only under its Fleet 5 name, so the same structs read either server.
func fromFleet5Response(body []byte) ([]byte, error) {
	out, err := walkJSON(body, "", addFleet4Names)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	return out, nil
}

func addFleet4Names(obj jsonObject, scope string) error {
	if scope == "mdm" {
		if err := copyWindowsMLAToWindowsSettings(obj); err != nil {
			return err
		}
	}
	// Fleet 4.9x names the managed account flag enable_create_local_admin_account
	// in setup_experience; copy it so a macos_setup made from it keeps the flag.
	if v, ok := obj[renamedMLAKey]; ok && scope == "setup_experience" {
		if _, exists := obj[legacyMLAKey]; !exists {
			obj[legacyMLAKey] = v
		}
	}
	for _, r := range fleet5KeyRules {
		if r.newKey == "" || !ruleMatches(r, scope) {
			continue
		}
		val, ok := obj[r.newKey]
		if !ok {
			continue
		}
		if _, exists := obj[r.oldKey]; !exists {
			obj[r.oldKey] = val
		}
	}
	return nil
}

func copyWindowsMLAToWindowsSettings(mdm jsonObject) error {
	se, ok, err := childObject(mdm, "setup_experience")
	if err != nil || !ok {
		return err
	}
	val, ok := se[windowsMLAKey]
	if !ok {
		return nil
	}
	ws, _, err := childObject(mdm, "windows_settings")
	if err != nil {
		return err
	}
	if ws == nil {
		ws = jsonObject{}
	}
	if _, exists := ws[legacyMLAKey]; exists {
		return nil
	}
	ws[legacyMLAKey] = val
	return setChild(mdm, "windows_settings", ws)
}

// childObject decodes obj[key] when it is a JSON object; ok is false when
// the key is absent or holds something else, such as null.
func childObject(obj jsonObject, key string) (jsonObject, bool, error) {
	raw, ok := obj[key]
	if !ok {
		return nil, false, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false, nil
	}
	var child jsonObject
	if err := json.Unmarshal(trimmed, &child); err != nil {
		return nil, false, err
	}
	return child, true, nil
}

func setChild(obj jsonObject, key string, child jsonObject) error {
	raw, err := encodeJSON(child)
	if err != nil {
		return err
	}
	obj[key] = raw
	return nil
}

// getCompat is Get for endpoints whose response keys Fleet 5 renamed.
func (c *Client) getCompat(ctx context.Context, endpoint string, params map[string]string, result any) error {
	var raw json.RawMessage
	if err := c.Get(ctx, endpoint, params, &raw); err != nil {
		return err
	}
	return decodeCompat(raw, result)
}

// sendCompat sends body, rewritten for Fleet 5 when the server runs it, and
// reads the response under either version's key names.
func (c *Client) sendCompat(ctx context.Context, method, endpoint string, body, result any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("failed to marshal request body: %w", err)
	}
	five := c.isFleet5(ctx)
	if five {
		if payload, err = toFleet5Request(payload); err != nil {
			return err
		}
	}
	var raw json.RawMessage
	if err := c.doRequest(ctx, method, endpoint, json.RawMessage(payload), &raw); err != nil {
		return err
	}
	return decodeCompat(raw, result)
}

func decodeCompat(raw json.RawMessage, result any) error {
	if result == nil || len(raw) == 0 {
		return nil
	}
	normalized, err := fromFleet5Response(raw)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(normalized, result); err != nil {
		return fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return nil
}

// postReadCompat is Post for endpoints whose response keys Fleet 5 renamed.
func (c *Client) postReadCompat(ctx context.Context, endpoint string, body, result any) error {
	var raw json.RawMessage
	if err := c.Post(ctx, endpoint, body, &raw); err != nil {
		return err
	}
	return decodeCompat(raw, result)
}

// patchCompat is Patch with the Fleet 5 request and response mapping.
func (c *Client) patchCompat(ctx context.Context, endpoint string, body, result any) error {
	return c.sendCompat(ctx, http.MethodPatch, endpoint, body, result)
}

// fleetQueryParams returns params with the fleet ID under the name the
// server expects, or params unchanged when teamID is nil.
func (c *Client) fleetQueryParams(ctx context.Context, params map[string]string, teamID *int) (map[string]string, error) {
	if teamID == nil {
		return params, nil
	}
	key := c.fleetIDKey(ctx)
	params[key] = fmt.Sprint(*teamID)
	return params, nil
}
