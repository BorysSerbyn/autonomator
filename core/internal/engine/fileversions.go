package engine

import (
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type fileVersions struct {
	seen, held atomic.Pointer[string]
	taker      *Hook
}

type takesItsFile interface {
	statustree.Node
	versions() *fileVersions
}

func (v *fileVersions) versions() *fileVersions { return v }

func (v *fileVersions) hasSeen(version string) bool { return version == versionAt(v.seen.Load()) }
func (v *fileVersions) behind() bool                { return !v.hasSeen(versionAt(v.held.Load())) }

func versionAt(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (v *fileVersions) took(version string) {
	v.seen.Store(&version)
	v.held.Store(&version)
}
