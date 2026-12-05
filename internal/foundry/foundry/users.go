package foundry

import (
	"context"
	"net/http"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

// CurrentUser describes the identity and capabilities resolved by Foundry.
type CurrentUser struct {
	ID                           string `json:"id"`
	Kind                         string `json:"kind"`
	TenantID                     string `json:"tenantId"`
	TenantAdmin                  bool   `json:"tenantAdmin"`
	CanListTenants               bool   `json:"canListTenants"`
	CanCreateTenants             bool   `json:"canCreateTenants"`
	CanAddTenantUsers            bool   `json:"canAddTenantUsers"`
	CanChangeTenantMembership    bool   `json:"canChangeTenantMembership"`
	CanManageWorkspaceMembership bool   `json:"canManageWorkspaceMembership"`
	CanManageFoundryAdmins       bool   `json:"canManageFoundryAdmins"`
	CanManageTenantAdmins        bool   `json:"canManageTenantAdmins"`
	CanManageAPIKeys             bool   `json:"canManageApiKeys"`
	CanManageSecrets             bool   `json:"canManageSecrets"`
	CanManageProfiles            bool   `json:"canManageProfiles"`
	CanManageWorkspaces          bool   `json:"canManageWorkspaces"`
}

func (c *Client) CurrentUser(ctx context.Context) (CurrentUser, error) {
	var result CurrentUser
	if err := c.do(ctx, http.MethodGet, foundryurl.Paths().CurrentUser(), nil, nil, &result); err != nil {
		return result, err
	}
	if result.ID == "" || (result.Kind != "USER" && result.Kind != "API_KEY") {
		return result, fault.New(1, "Foundry returned an invalid identity")
	}
	return result, nil
}
