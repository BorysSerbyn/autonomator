package loginitems

import (
	"os"
	"testing"
	"time"
)

const sleeperEnv = "AUTONO_TEST_SLEEPER"

var asDaemon func()

func TestMain(m *testing.M) {
	if asDaemon != nil {
		asDaemon()
	}
	if os.Getenv(sleeperEnv) == "1" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}
