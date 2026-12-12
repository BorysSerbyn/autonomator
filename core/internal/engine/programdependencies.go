package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func programDependencies(p programs.Program) Dependencies {
	ds := declared(p.Dependencies, func([]string) bool { return true })
	if len(p.Secrets) > 0 {
		ds.Add(SignIn{p.Name}, false)
	}
	return ds
}

func programView(a *App, owner Store, p programs.Program) *ProgramView {
	info := &ProgramView{Executable: p.Executable, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecretView{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	info.Checksum, _ = programs.Checksum(p.Executable)
	info.WritesText = "Doesn't write: it runs as it is in a dry run"
	if p.Writes {
		info.WritesText = "Writes: a dry run passes it --dry-run"
	}
	for _, s := range p.Secrets {
		stored, _ := a.signInSet().IsStored(secretOf(owner, p.Name, s))
		info.Secrets = append(info.Secrets, ProgramSecretView{Name: s.Name, Env: s.Env, Stored: stored})
	}
	return info
}
