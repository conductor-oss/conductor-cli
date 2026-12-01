package foundry

import (
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

// NormalizeEndpoint accepts a Foundry root or its unversioned API base.
func NormalizeEndpoint(raw string) string {
	endpoints, err := foundryurl.New(raw)
	if err != nil {
		return strings.TrimSpace(raw)
	}
	return endpoints.Root().String()
}
