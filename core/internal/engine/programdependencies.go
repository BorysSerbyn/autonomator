package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func programDependencies(name string, p programs.Program) Dependencies {
	var ds Dependencies
	for _, d := range p.Dependencies {
		if d.Permission != "" {
			ds.Add(&Permission{id: d.Permission}, false)
		} else {
			ds.Add(newExternalApp(d.App), d.TurnedOff)
		}
	}
	if len(p.Secrets) > 0 {
		ds.Add(&SignIn{name: name}, false)
	}
	return ds
}

func programView(a *App, secretPrefix, name string, p programs.Program) *ProgramFacts {
	info := &ProgramFacts{Executable: p.Executable, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecretFacts{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	info.Checksum, _ = programs.Checksum(p.Executable)
	read := a.graph.signIn(name).state.Load()
	for _, s := range p.Secrets {
		stored := read != nil && read.state.Stored[secretOf(secretPrefix, name, s).Key]
		info.Secrets = append(info.Secrets, ProgramSecretFacts{Name: s.Name, Env: s.Env, Stored: stored})
	}
	return info
}
