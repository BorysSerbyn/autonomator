package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func programDependencies(p programs.Program) Dependencies {
	ds := declared(p.Dependencies, func([]string) bool { return true })
	if len(p.Secrets) > 0 {
		ds.Add(&SignIn{name: p.Name}, false)
	}
	return ds
}

func programView(a *App, secretPrefix string, p programs.Program) *ProgramFacts {
	info := &ProgramFacts{Executable: p.Executable, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecretFacts{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	info.Checksum, _ = programs.Checksum(p.Executable)
	read := a.graph.signIn(p.Name).state.Load()
	for _, s := range p.Secrets {
		stored := read != nil && read.state.Stored[secretOf(secretPrefix, p.Name, s).Key]
		info.Secrets = append(info.Secrets, ProgramSecretFacts{Name: s.Name, Env: s.Env, Stored: stored})
	}
	return info
}
