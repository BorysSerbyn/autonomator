package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func programDependencies(name string, p programs.Program) Dependencies {
	var ds Dependencies
	for _, d := range p.Dependencies {
		switch {
		case d.Permission != "":
			ds.Add(permissionKey+d.Permission, false)
		case d.Dataset != "":
			ds.Add(datasetKey+d.Dataset, false)
		default:
			ds.Add(appKey+d.App, d.TurnedOff)
		}
	}
	if len(p.Secrets) > 0 {
		ds.Add(signInKey+name, false)
	}
	return ds
}

func programView(needs []dependsOn, s Store, name string, p programs.Program) *ProgramFacts {
	var stored map[string]bool
	for _, n := range needs {
		if n.is.SignIn != nil {
			stored = n.is.SignIn.stored
		}
	}
	info := &ProgramFacts{Executable: p.Executable, Checksum: p.Checksum, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecretFacts{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	for _, sec := range p.Secrets {
		info.Secrets = append(info.Secrets, ProgramSecretFacts{Name: sec.Name, Env: sec.Env, Stored: stored[secretOf(s, name, sec).Key]})
	}
	return info
}
