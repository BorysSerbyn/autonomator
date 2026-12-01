package loginitems

import (
	"os"
	"testing"
	"time"
)

// asDaemon, where a test file sets it, makes the test binary a stand-in
// daemon when it's started as one (it exits then).
var asDaemon func()

func TestMain(m *testing.M) {
	if asDaemon != nil {
		asDaemon()
	}
	if os.Getenv(sleeperEnv) == "1" {
		time.Sleep(time.Minute) // a process to stop (Stop's tests)
		os.Exit(0)
	}
	os.Exit(m.Run())
}
