package cli

import "github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"

func (c CLI) RequestPermission(permission string) (contract.PermissionRequest, error) {
	var out contract.PermissionRequest
	return out, c.call(&out, "permissions", "request", permission)
}
