package views

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

type TemplateInfo struct {
	templates.Template
	RunsHere         bool           `json:"runsHere" desc:"RunsHere is false for templates for another OS (listed with --all)."`
	NeedsProvider    bool           `json:"needsProvider,omitempty" desc:"NeedsProvider is true for a template that runs on a model while no provider is enabled (listed with --all): installing it is refused."`
	Installed        bool           `json:"installed" desc:"Installed is true when one of its kind with the template's name exists."`
	InstalledVersion string         `json:"installedVersion,omitempty" desc:"InstalledVersion is the version the one installed under its name came\nfrom, when it was installed from it and the template says one."`
	ComesWith        string         `json:"comesWith,omitempty" desc:"ComesWith says, for one of With, that it comes with the template\n(\"Comes with the stream cal (cal-watch), installed with it\")."`
	With             []TemplateInfo `json:"with,omitempty" desc:"With are the templates it brings (its stream, the apps it needs), each\nas its own row: installing it installs those not installed too\n(untrusted, as add would). A required one (a stream) is one choice with\nit: it isn't listed on its own, its parameters are among this one's\n(params) while it isn't installed, and it's for the OSes they both run\non. An optional one (an app) is listed on its own too, and brought only\nwhere it runs."`
}

func (t TemplateInfo) Installable() bool { return t.RunsHere && !t.NeedsProvider && !t.Installed }

func Template(f engine.TemplateFacts) TemplateInfo {
	out := TemplateInfo{Template: f.Template, RunsHere: f.RunsHere, NeedsProvider: f.NeedsProvider, Installed: f.Installed,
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
