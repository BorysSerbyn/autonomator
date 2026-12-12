package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func programDependencies(p programs.Program) Dependencies {
	ds := declared(p.Dependencies, func([]string) bool { return true })
	if len(p.Secrets) > 0 {
		ds.Add(SignIn{p.Name}, false)
	}
	return ds
}

func declared(list []pluginapi.Dependency, needed func(tools []string) bool) Dependencies {
	var ds Dependencies
	for _, d := range list {
		if !needed(d.Tools) {
			continue
		}
		if d.Permission != "" {
			ds.Add(Permission{d.Permission}, d.TurnedOff)
		} else {
			ds.Add(ExternalApp{d.App}, d.TurnedOff)
		}
	}
	return ds
}

type ProgramView struct {
	Executable string              `json:"executable" desc:"Executable is the app's copy, the one that runs."`
	Checksum   string              `json:"checksum,omitempty" desc:"Checksum is the executable's SHA-256 (trust is keyed to it)."`
	Args       []string            `json:"args"`
	Writes     bool                `json:"writes" desc:"Writes is whether it can change anything: a dry run passes it\n--dry-run; one that doesn't write runs as it is."`
	Secrets    []ProgramSecretView `json:"secrets"`
}

type ProgramSecretView struct {
	Name   string `json:"name"`
	Env    string `json:"env" desc:"Env is the environment variable it's passed as."`
	Stored bool   `json:"stored"`
}

func (a *App) ProgramView(owner Store, p programs.Program) *ProgramView {
	info := &ProgramView{Executable: p.Executable, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecretView{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	info.Checksum, _ = programs.Checksum(p.Executable)
	for _, s := range p.Secrets {
		stored, _ := a.signInSet().IsStored(secretOf(owner, p.Name, s))
		info.Secrets = append(info.Secrets, ProgramSecretView{Name: s.Name, Env: s.Env, Stored: stored})
	}
	return info
}
