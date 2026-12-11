package apps

import "time"

type Processes struct {
	Running   func(process string) bool
	StartWait time.Duration
}

var System = Processes{Running: Running, StartWait: 20 * time.Second}
