package cli

import (
	"strings"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func (c CLI) RequestPermission(permission string) (contract.PermissionRequest, error) {
	var out contract.PermissionRequest
	return out, c.call(&out, "permissions", "request", permission)
}

func Blocking(p contract.PermissionView) bool {
	return p.State == "missing" || p.State == "not-checked"
}

func Shown(p contract.PermissionView) bool { return p.State != "unknown" && p.State != "unsupported" }

func Reason(p contract.PermissionView) string {
	if len(p.By) == 0 {
		return ""
	}
	return "for " + strings.Join(p.By, " and ")
}

func StateText(p contract.PermissionView) string {
	switch p.State {
	case "granted":
		return "Allowed"
	case "missing":
		return "Not allowed"
	case "not-checked":
		return "Not checked yet"
	case "unknown":
		return "Can't be checked"
	}
	return "Not on this computer"
}

func BlockingPermissions(list []contract.PermissionView) []contract.PermissionView {
	var out []contract.PermissionView
	for _, p := range list {
		if Blocking(p) {
			out = append(out, p)
		}
	}
	return out
}

func WontRunText(list []contract.PermissionView) string {
	var labels []string
	for _, p := range BlockingPermissions(list) {
		labels = append(labels, p.Label)
	}
	switch len(labels) {
	case 0:
		return ""
	case 1:
		return "It won't run until " + labels[0] + " is allowed."
	}
	return "It won't run until " + strings.Join(labels[:len(labels)-1], ", ") + " and " + labels[len(labels)-1] + " are allowed."
}

func Instructions(r contract.PermissionRequest, app string) string {
	if r.State == "granted" {
		return ""
	}
	verb := "Switch"
	if r.Asked {
		verb = "Answer the prompt, or switch"
	}
	place := ""
	if r.Where != "" {
		place = " " + r.Where
	}
	if app == "" {
		app = "the app"
	}
	return verb + " on " + app + place + "."
}
