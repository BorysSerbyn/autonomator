package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *automation) runsWhatItMissed() looper.Job {
	def, missed := n.whileOn(), n.timesMissed()
	if def == nil || len(missed) == 0 || n.g.Stops() {
		return looper.Job{}
	}
	at, now, hadItsTurn := missed[len(missed)-1], occurrence.ByTheClock(time.Now()), n.g.clock().read().hadItsTurn
	what, waitsItsTurn := occurrence.At(n.name, occurrence.OnEvent, at), at.After(hadItsTurn) && !at.After(now)
	if _, stale := what.Stale(now, def.Config.Staleness); stale || waitsItsTurn || n.newestTimeAJobIsFor().After(at) {
		return looper.Job{}
	}
	if _, went := n.withinTheHour(now); !isWithin(def.Config.Rate, went) {
		return looper.Job{}
	}
	return n.takesIn(what, true, n.canReadItsRunsSince(at))
}
