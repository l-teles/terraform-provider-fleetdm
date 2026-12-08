package provider

import (
	"encoding/json"
	"net/http"
)

// serveFleetVersion answers GET /version for a mock Fleet, reporting version
// or 4.95.0 when it is empty, and reports whether it handled the request.
func serveFleetVersion(w http.ResponseWriter, r *http.Request, version string) bool {
	if r.URL.Path != "/api/v1/fleet/version" || r.Method != http.MethodGet {
		return false
	}
	if version == "" {
		version = "4.95.0"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"version": version})
	return true
}
