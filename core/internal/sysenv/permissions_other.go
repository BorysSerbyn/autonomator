//go:build !darwin && !linux

package sysenv

import "github.com/BorysSerbyn/autonomator/core/internal/permissions"

// CheckPermission is Unsupported: permissions aren't checked on this OS.
func CheckPermission(string) permissions.Status { return permissions.Unsupported }

// CanRequestPermission is false: there is nothing to ask on this OS.
func CanRequestPermission(string) (ok bool, why string) {
	return false, "permissions aren't checked on this OS"
}

// RequestPermission does nothing: there is nothing to ask on this OS.
func RequestPermission(string) {}

// PermissionPane is empty: there's none on this OS.
func PermissionPane(string) (where, url string) { return "", "" }
