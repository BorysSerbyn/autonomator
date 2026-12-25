package sysenv

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestEveryDoesItAtOnceThenOnTheWallClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(29 * time.Second)
		var at []string
		enough := errors.New("enough")
		if err := Every(t.Context(), 30*time.Second, func(now time.Time) error {
			if at = append(at, now.UTC().Format("04:05")); len(at) == 4 {
				return enough
			}
			return nil
		}); !errors.Is(err, enough) || !slices.Equal(at, []string{"00:29", "00:30", "01:00", "01:30"}) {
			t.Fatalf("%v: %v", at, err)
		}
	})
}
