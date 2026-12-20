package engine

import "github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"

type changeStream struct{ kindless }

func (*changeStream) Name() string                { return stateChanges }
func (n *changeStream) Key() string               { return streamKey + n.Name() }
func (*changeStream) Problems() []problem.Problem { return nil }
