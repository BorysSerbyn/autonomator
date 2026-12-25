package tenths

import (
	"math"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func Of(v float64) float64 { return math.Round(v*10) / 10 }

func Point(x, y float64) runstatus.Point { return runstatus.Point{X: Of(x), Y: Of(y)} }
