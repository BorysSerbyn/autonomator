//go:build darwin && !cgo

package sysenv

import "github.com/BorysSerbyn/autonomator/core/internal/permissions"

func CheckPermission(name string) permissions.Status {
	if permissions.Known(name) {
		return permissions.Unknown
	}
	return permissions.Unsupported
}

func CanRequestPermission(string) (ok bool, why string) {
	return false, "this build can't ask macOS (it was built without cgo)"
}

func RequestPermission(string) {}
