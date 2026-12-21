package automations

import (
	"errors"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func Stage(dir string, d Definition) (string, error) {
	if d.Program == nil {
		return "", nil
	}
	return programs.Stage(Programs(dir), d.Name(), []string{programs.Beside(d.Path(), d.Program.Executable)})
}

func Write(dir string, d Definition, staged string) error {
	prompt := PromptPath(dir, d.Name())
	if d.Program != nil {
		if err := programs.Place(staged, Programs(dir), d.Name(), ProgramFile, []byte(d.Source())); err != nil {
			return err
		}
		return absent(os.Remove(prompt))
	}
	if err := os.MkdirAll(Prompts(dir), 0o700); err != nil {
		return err
	}
	if err := atomicfile.Write(prompt, []byte(d.Source())); err != nil {
		return err
	}
	return programs.Remove(Programs(dir), d.Name())
}

func Delete(dir, name string) error {
	if err := programs.Remove(Programs(dir), name); err != nil {
		return err
	}
	return absent(os.Remove(PromptPath(dir, name)))
}

func absent(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
