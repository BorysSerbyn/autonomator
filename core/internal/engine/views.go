package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type ProgramInfo struct {
	Executable string          `json:"executable" desc:"Executable is the app's copy, the one that runs."`
	Checksum   string          `json:"checksum,omitempty" desc:"Checksum is the executable's SHA-256 (trust is keyed to it)."`
	Args       []string        `json:"args"`
	Writes     bool            `json:"writes" desc:"Writes is whether it can change anything: a dry run passes it\n--dry-run; one that doesn't write runs as it is."`
	Secrets    []ProgramSecret `json:"secrets"`
}

type ProgramSecret struct {
	Name   string `json:"name"`
	Env    string `json:"env" desc:"Env is the environment variable it's passed as."`
	Stored bool   `json:"stored"`
}

func (a *App) ProgramInfo(p programs.Program) *ProgramInfo {
	info := &ProgramInfo{Executable: p.Executable, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecret{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	info.Checksum, _ = programs.Checksum(p.Executable)
	for _, s := range p.Secrets {
		stored, _ := a.signInSet().IsStored(installationSecret(p.Kind, p.Name, s))
		info.Secrets = append(info.Secrets, ProgramSecret{Name: s.Name, Env: s.Env, Stored: stored})
	}
	return info
}
