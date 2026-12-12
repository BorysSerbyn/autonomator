package cli

import "strings"

type PermissionRequest struct {
	Permission  string `json:"permission"`
	Label       string `json:"label"`
	State       string `json:"state"`
	Asked       bool   `json:"asked"`
	Why         string `json:"why,omitempty"`
	Where       string `json:"where,omitempty"`
	SettingsURL string `json:"settingsUrl,omitempty"`
}

func (c CLI) RequestPermission(permission string) (PermissionRequest, error) {
	var out PermissionRequest
	return out, c.call(&out, "permissions", "request", permission)
}

func (p PermissionDependency) Blocking() bool {
	return p.State == "missing" || p.State == "not-checked"
}

func (p PermissionDependency) Shown() bool { return p.State != "unknown" && p.State != "unsupported" }

func (p PermissionDependency) Reason() string {
	var parts []string
	for _, s := range p.By {
		switch s.Kind {
		case "stream":
			parts = append(parts, "its stream "+s.Name)
		case "plugin":
			parts = append(parts, "the "+s.Name+" plugin")
		default:
			parts = append(parts, "its program")
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "for " + strings.Join(parts, " and ")
}

func (p PermissionDependency) StateText() string {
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

func BlockingPermissions(list []PermissionDependency) []PermissionDependency {
	var out []PermissionDependency
	for _, p := range list {
		if p.Blocking() {
			out = append(out, p)
		}
	}
	return out
}

func WontRunText(list []PermissionDependency) string {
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

func (r PermissionRequest) Instructions(app string) string {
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
