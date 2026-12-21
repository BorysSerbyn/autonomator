package streams

import "github.com/BorysSerbyn/autonomator/core/internal/programs"

func Stage(dir string, d Definition) (string, error) {
	return programs.Stage(dir, d.Name(), []string{programs.Beside(d.Path(), d.Executable)})
}

func Write(dir string, d Definition, staged string) error {
	return programs.Place(staged, dir, d.Name(), File, []byte(d.Source()))
}

func Delete(dir, name string) error { return programs.Remove(dir, name) }
