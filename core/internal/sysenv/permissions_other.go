//go:build !darwin && !linux

package sysenv

import "github.com/BorysSerbyn/autonomator/core/internal/permissions"

func CheckPermission(string) permissions.Status { return permissions.Unsupported }

func CanRequestPermission(string) (ok bool, why string) {
	return false, "permissions aren't checked on this OS"
}

func RequestPermission(string) {}

func PermissionPane(string) (where, url string) { return "", "" }
