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
