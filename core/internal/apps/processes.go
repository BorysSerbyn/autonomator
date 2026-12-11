package apps

import "time"

type Processes struct {
	Running func(process string) bool
	Wait    time.Duration
}

var System = Processes{Running: Running, Wait: 20 * time.Second}
