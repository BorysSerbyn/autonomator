package loopertest

import (
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/inside"
)

func Inside(l *looper.Loop) looper.Inside { return l.Inside(inside.Key{}) }
