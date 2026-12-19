package installation

import "fmt"

type File struct{ name, path, description, source string }

func NewFile(name, path, description, source string) File {
	return File{name: name, path: path, description: description, source: source}
}

func (f File) Name() string        { return f.name }
func (f File) Path() string        { return f.path }
func (f File) Description() string { return f.description }
func (f File) Source() string      { return f.source }

func (f File) At(path string) File {
	f.path = path
	return f
}

type Broken struct {
	Name, Path string
	Err        error
}

func (b Broken) Error() string { return fmt.Sprintf("%s: %v", b.Path, b.Err) }
func (b Broken) Unwrap() error { return b.Err }
