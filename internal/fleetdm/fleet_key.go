package fleetdm

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"strings"
)

// Fleet 5 rejects the team names of request keys (query parameters, JSON
// keys and multipart form fields) in favour of fleet names, which Fleet 4
// doesn't accept everywhere. The client keeps building requests with the team
// names and renames them here, at the request boundary, for Fleet 5. The
// server version is only looked up when a request carries one of the names,
// and a fleet name the request already carries wins.
//
// JSON keys are renamed at the top level only: nested values can hold
// free-form user content (agent options, app configuration) that must be sent
// as written.
var (
	teamQueryParams = map[string]string{"team_id": "fleet_id", "team_name": "fleet_name"}
	teamJSONKeys    = map[string]string{
		"team_id": "fleet_id", "team_ids": "fleet_ids", "teams": "fleets",
		"team": "fleet", "team_name": "fleet_name",
	}
	teamFormFields = map[string]string{"team_id": "fleet_id"}
	// teamOrderKeys are sort keys Fleet 5 renamed, sent as order_key values.
	teamOrderKeys = map[string]string{"team_id": "fleet_id", "team_name": "fleet_name"}
)

// hasAnyKey reports whether m has any key of renames.
func hasAnyKey[V any](m map[string]V, renames map[string]string) bool {
	for old := range renames {
		if _, ok := m[old]; ok {
			return true
		}
	}
	return false
}

// renameKeys moves each old key of renames in m to its new name, unless m
// already has the new one.
func renameKeys[V any](m map[string]V, renames map[string]string) {
	for old, renamed := range renames {
		v, ok := m[old]
		if !ok {
			continue
		}
		delete(m, old)
		if _, exists := m[renamed]; !exists {
			m[renamed] = v
		}
	}
}

// fleetEndpoint renames team query parameters, and team sort keys in
// order_key, in endpoint.
func (c *Client) fleetEndpoint(ctx context.Context, endpoint string) (string, error) {
	path, rawQuery, ok := strings.Cut(endpoint, "?")
	if !ok {
		return endpoint, nil
	}
	query, err := url.ParseQuery(rawQuery)
	_, teamOrderKey := teamOrderKeys[query.Get("order_key")]
	if err != nil || (!hasAnyKey(query, teamQueryParams) && !teamOrderKey) {
		return endpoint, nil
	}
	if !c.isFleet5(ctx) {
		return endpoint, nil
	}
	renameKeys(query, teamQueryParams)
	if teamOrderKey {
		query.Set("order_key", teamOrderKeys[query.Get("order_key")])
	}
	return path + "?" + query.Encode(), nil
}

// fleetJSONBody returns body with its top-level team keys renamed. Bodies
// that aren't JSON objects, or carry no team key, are returned as is.
func (c *Client) fleetJSONBody(ctx context.Context, body any) (any, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request body: %w", err)
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || !hasAnyKey(m, teamJSONKeys) {
		return body, nil
	}
	five := c.isFleet5(ctx)
	if !five {
		return body, nil
	}
	renameKeys(m, teamJSONKeys)
	return m, nil
}

// fleetFormFields returns fields with the team field renamed, leaving the
// caller's map untouched.
func (c *Client) fleetFormFields(ctx context.Context, fields map[string][]string) (map[string][]string, error) {
	if !hasAnyKey(fields, teamFormFields) {
		return fields, nil
	}
	five := c.isFleet5(ctx)
	if !five {
		return fields, nil
	}
	renamed := maps.Clone(fields)
	renameKeys(renamed, teamFormFields)
	return renamed, nil
}
