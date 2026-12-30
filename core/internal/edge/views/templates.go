package views

import (
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

type TemplateInfo struct {
	templates.Template
	RunsHere         bool           `json:"runsHere" desc:"RunsHere is false for templates for another OS (listed with --all)."`
	SupportsBackend  bool           `json:"supportsBackend" desc:"SupportsBackend is false for a template that doesn't work with the\nselected backend (llm.backend): installing it is refused."`
	Installed        bool           `json:"installed" desc:"Installed is true when one of its kind with the template's name exists."`
	InstalledVersion string         `json:"installedVersion,omitempty" desc:"InstalledVersion is the version the one installed under its name came\nfrom, when it was installed from it and the template says one."`
	ComesWith        string         `json:"comesWith,omitempty" desc:"ComesWith says, for one of With, that it comes with the template\n(\"Comes with the stream cal (cal-watch), installed with it\")."`
	With             []TemplateInfo `json:"with,omitempty" desc:"With are the templates it brings, each as its own row: everything it\nneeds, itself or through another (the automations it relies on, its\nplugins, datasets, stream and apps). Installing it installs those not\ninstalled too, off and untrusted, and their parameters are among this\none's (params). A stream or a dataset isn't listed on its own. It's for\nthe OSes that it and the streams, datasets and automations it brings\nall run on; an app or a plugin is brought only where it runs."`
}

func (t TemplateInfo) Installable() bool { return t.RunsHere && t.SupportsBackend && !t.Installed }

func Template(f engine.TemplateFacts) TemplateInfo {
	out := TemplateInfo{Template: f.Template, RunsHere: f.RunsHere, SupportsBackend: f.SupportsBackend, Installed: f.Installed,
		InstalledVersion: f.InstalledVersion}
	for _, w := range f.With {
		wi := Template(w)
		if !wi.Installed {
			wi.ComesWith = "Comes with the " + w.Kind + " " + w.Name + " (" + w.ID + "), installed with it"
		}
		out.With = append(out.With, wi)
	}
	return out
}

func Templates(fs []engine.TemplateFacts) []TemplateInfo { return each(fs, Template) }

type TemplateUpdate struct {
	engine.TemplateUpdate
	WithText string `json:"withText,omitempty" desc:"WithText says what overriding it changes beside it: what's overridden\nwith it, whether that replaces edits of mine, and what's installed\nbecause it needs it now."`
}

func TemplateUpdates(ups []engine.TemplateUpdate) []TemplateUpdate {
	return each(ups, func(u engine.TemplateUpdate) TemplateUpdate { return TemplateUpdate{u, updatedWith(u)} })
}

func updatedWith(u engine.TemplateUpdate) string {
	var out []string
	if len(u.With) > 0 {
		out = append(out, "Also updates "+Installs(u.With)+".")
	}
	if len(u.WithEdited) > 0 {
		out = append(out, "Your edits to "+Installs(u.WithEdited)+" are replaced.")
	}
	if len(u.Adds) > 0 {
		out = append(out, "Also installs "+Installs(u.Adds)+", which it needs now.")
	}
	return strings.Join(out, " ")
}

func Installs(ids []string) string {
	return strings.Join(each(ids, func(id string) string { return "the " + strings.Replace(id, ":", " ", 1) }), ", ")
}
