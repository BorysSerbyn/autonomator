package userfiles

type Writer struct {
	Write  func(dir, name, from string, raw []byte, replace bool) (string, error)
	Delete func(dir, name string) (string, error)
}

type Writers struct{ Hooks, Streams, Apps Writer }
