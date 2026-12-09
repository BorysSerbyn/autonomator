package sysenv

import (
	"path/filepath"
	"syscall"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
)

var inputDevices = "/dev/input/event*"

func CheckPermission(name string) permissions.Status {
	if name != "input-monitoring" {
		return permissions.Unsupported
	}
	devs, _ := filepath.Glob(inputDevices)
	if len(devs) == 0 {
		return permissions.Unknown
	}
	const readable = 4
	for _, d := range devs {
		if syscall.Access(d, readable) == nil {
			return permissions.Granted
		}
	}
	return permissions.Missing
}

func CanRequestPermission(string) (ok bool, why string) {
	return false, "Linux has no prompt for it"
}

func RequestPermission(string) {}

func PermissionPane(name string) (where, url string) {
	if name == "input-monitoring" {
		return "by giving it read access to /dev/input/event* (usually: add me to the input group, then log in again)", ""
	}
	return "", ""
}
