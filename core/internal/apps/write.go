package apps

import "github.com/BorysSerbyn/autonomator/core/internal/programs"

var Fields = []programs.Field{
	{Name: "running", Type: "path", Description: "Required. The script that says whether it's running: exit 0 when it is, 1 when it isn't; any other exit is an error, not an answer. Relative to this file's folder (or absolute); it's copied when the app is added."},
	{Name: "start", Type: "path", Description: "Required. The script that opens it, likewise."},
	{Name: "stop", Type: "path", Description: "Required. The script that quits it, likewise."},
	{Name: "description", Type: "string", Description: "What it is, in a line."},
	{Name: "name", Type: "string", Description: "Its name; when given, it must be the name it's added as."},
}

func Stage(dir string, d Definition) (string, error) {
	return programs.Stage(dir, d.Name(), []string{programs.Beside(d.Path(), d.Running), programs.Beside(d.Path(), d.Start), programs.Beside(d.Path(), d.Stop)})
}

func Write(dir string, d Definition, staged string) error {
	return programs.Place(staged, dir, d.Name(), File, []byte(d.Source()))
}

func Delete(dir, name string) error { return programs.Remove(dir, name) }
