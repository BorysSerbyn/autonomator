// Package winproc is what the core's Windows files share about processes:
// starting one detached, finding the ones running, opening things through
// the shell, ending a process tree. Its calls are Windows' (the _windows.go
// files; other OSes' per-OS files do these their own way); tree.go is the
// plain rules about a snapshot's tree.
package winproc
