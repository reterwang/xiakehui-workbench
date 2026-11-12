package operations

import (
	"net/http"
	"strings"
)

// Mirror the platform configuration guards. Workspace role alone never grants
// configuration access, including when workspace RBAC is disabled.
func platformInfrastructureOperation(method, route string) bool {
	rest := strings.TrimPrefix(route, "/api/v1/")
	switch {
	case rest == "skills/catalog/:id/install":
		return true
	case strings.HasPrefix(rest, "sandbox-configs/"):
		return true
	case strings.HasPrefix(rest, "web-search-providers/"):
		return rest != "web-search-providers/types"
	case strings.HasPrefix(rest, "models/"):
		return method != http.MethodGet
	default:
		return false
	}
}
