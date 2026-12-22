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

func programView(a *App, s Store, name string, p programs.Program) *ProgramFacts {
	info := &ProgramFacts{Executable: p.Executable, Checksum: p.Checksum, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecretFacts{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	read := a.graph.signIn(name).state.Load()
	for _, sec := range p.Secrets {
		stored := read != nil && read.state.Stored[secretOf(s, name, sec).Key]
		info.Secrets = append(info.Secrets, ProgramSecretFacts{Name: sec.Name, Env: sec.Env, Stored: stored})
	}
	return info
}
