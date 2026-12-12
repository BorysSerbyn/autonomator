package engine

import "github.com/BorysSerbyn/autonomator/core/internal/programs"

func programDependencies(p programs.Program) Dependencies {
	var ds Dependencies
	for _, id := range p.Permissions {
		ds.Add(Permission{id}, false)
	}
	for _, app := range p.Apps {
		ds.Add(ExternalApp{app.Name}, app.Off)
	}
	if len(p.Secrets) > 0 {
		ds.Add(SignIn{p.Name, p.Kind}, false)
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

func (a *App) ProgramView(p programs.Program) *ProgramView {
	info := &ProgramView{Executable: p.Executable, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecretView{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	info.Checksum, _ = programs.Checksum(p.Executable)
	for _, s := range p.Secrets {
		stored, _ := a.signInSet().IsStored(installationSecret(p.Kind, p.Name, s))
		info.Secrets = append(info.Secrets, ProgramSecretView{Name: s.Name, Env: s.Env, Stored: stored})
	}
	return info
}
