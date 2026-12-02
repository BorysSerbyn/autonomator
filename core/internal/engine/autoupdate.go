package engine

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/update"
)

// autoUpdater is the scheduler's part in updates: on each pass it checks
// for a newer release when it's time (every update.CheckEvery), and, while
// automatic updates are on, starts installing it as soon as no routine or
// hook is running (update.Decide). The install runs detached, as one started from the menu
// does, and restarts the scheduler when it's done.
type autoUpdater struct {
	// checking is true while a check runs (in the background: it reaches
	// the network).
	checking atomic.Bool
}

// autoUpdates is whether the scheduler updates the app (tests turn it off:
// they never reach GitHub or install).
var autoUpdates = true

// checkTimeout bounds a check the scheduler starts.
const checkTimeout = 2 * time.Minute

func newAutoUpdater() *autoUpdater { return &autoUpdater{} }

// pass does what automatic updates call for now.
func (u *autoUpdater) pass(ctx context.Context, a *App, now time.Time) {
	if !autoUpdates {
		return
	}
	path := a.Layout.UpdateAuto()
	st, err := update.LoadAuto(path)
	if err != nil {
		logf("update: %v", err)
		return
	}
	plan := a.decideAuto(st, now)
	if plan.Check && u.checking.CompareAndSwap(false, true) {
		go func() {
			defer u.checking.Store(false)
			cctx, cancel := context.WithTimeout(ctx, checkTimeout)
			defer cancel()
			if p, err := a.PlanUpdate(cctx); err != nil {
				logf("update: checking for a newer release: %v", err)
			} else if update.Newer(product.Version, p.Tag) {
				logf("update: %s is available (this is %s)", p.Tag, product.Version)
			}
		}()
	}
	if plan.Waiting != st.Waiting {
		if err := update.RecordWaiting(path, plan.Waiting); err != nil {
			logf("update: %v", err)
		}
	}
	if plan.Install == "" {
		return
	}
	logf("update: installing %s automatically (this is %s)", plan.Install, product.Version)
	if err := update.RecordTry(path, plan.Install, now); err != nil {
		logf("update: %v", err)
		return
	}
	if err := a.StartDetachedUpdate(true); err != nil {
		logf("update: couldn't start installing %s: %v", plan.Install, err)
		a.RecordUpdate("Couldn't update to "+plan.Install, err.Error()+"\n"+product.Name+" "+product.Version+" keeps working.")
	}
}

// decideAuto is update.Decide with what the app knows now: the setting,
// whether this install can be updated, whether one is installing, and
// what's running, from run status.
func (a *App) decideAuto(st update.AutoState, now time.Time) update.AutoPlan {
	f := update.Facts{
		Now: now, Current: product.Version, Blocked: autoBlocked(),
		Installing: update.Installing(a.Layout.UpdateLock()), When: runstatus.When,
	}
	if vals, err := a.Settings(); err == nil {
		f.Enabled = vals.Bool(AutoUpdateSetting)
	}
	if s, err := runstatus.Load(a.Layout.RunStatus()); err == nil {
		f.Busy = running(s, now)
	} else {
		f.Busy = "run status can't be read"
	}
	return update.Decide(st, f)
}

// running is what's running, in words ("" when nothing is): a routine's or
// hook's run in progress. A run stuck past its deadline isn't running any
// more; one waiting its turn hasn't started (it runs once the scheduler is
// back).
func running(s *runstatus.Status, now time.Time) string {
	for _, list := range [][]runstatus.Routine{s.Routines, s.Hooks} {
		for _, r := range list {
			if run := r.LastRun; run != nil && run.Outcome == runstatus.OutcomeRunning && !runstatus.Stuck(*run, now) {
				return r.Name + " is running"
			}
		}
	}
	return ""
}
