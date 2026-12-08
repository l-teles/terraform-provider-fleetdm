package fleetdm

import "encoding/json"

// Fleet 5 answers with fleet names only (fleet_id, fleet_name), where Fleet 4
// sent the team names and, from 4.90, a fleet copy. These decoders take the
// fleet name first and fall back to the team name.

// fleetIDFallback is the fleet_id/fleet_name pair of a response object.
type fleetIDFallback struct {
	FleetID   *int    `json:"fleet_id"`
	FleetName *string `json:"fleet_name"`
}

// UnmarshalJSON reads TeamID/TeamName from fleet_id/fleet_name when present.
func (h *Host) UnmarshalJSON(data []byte) error {
	type plain Host
	var wire struct {
		plain
		fleetIDFallback
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*h = Host(wire.plain)
	if wire.FleetID != nil {
		h.TeamID = wire.FleetID
	}
	if wire.FleetName != nil {
		h.TeamName = *wire.FleetName
	}
	return nil
}

// UnmarshalJSON reads MacOSSettings from apple_settings (Fleet 5) when present.
func (m *HostMDM) UnmarshalJSON(data []byte) error {
	type plain HostMDM
	var wire struct {
		plain
		AppleSettings *HostMacOSSettings `json:"apple_settings"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*m = HostMDM(wire.plain)
	if wire.AppleSettings != nil {
		m.MacOSSettings = wire.AppleSettings
	}
	return nil
}

// UnmarshalJSON reads TeamID from fleet_id when present.
func (p *MDMConfigProfile) UnmarshalJSON(data []byte) error {
	type plain MDMConfigProfile
	var wire struct {
		plain
		FleetID *int `json:"fleet_id"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*p = MDMConfigProfile(wire.plain)
	if wire.FleetID != nil {
		p.TeamID = wire.FleetID
	}
	return nil
}

// UnmarshalJSON reads TeamID from fleet_id when present.
func (b *BootstrapPackage) UnmarshalJSON(data []byte) error {
	type plain BootstrapPackage
	var wire struct {
		plain
		FleetID *int `json:"fleet_id"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*b = BootstrapPackage(wire.plain)
	if wire.FleetID != nil {
		b.TeamID = *wire.FleetID
	}
	return nil
}

// UnmarshalJSON reads TeamID from fleet_id when present.
func (s *Script) UnmarshalJSON(data []byte) error {
	type plain Script
	var wire struct {
		plain
		FleetID *int `json:"fleet_id"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*s = Script(wire.plain)
	if wire.FleetID != nil {
		s.TeamID = wire.FleetID
	}
	return nil
}
