package engine

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type autoUpdater struct {
	checking atomic.Bool
}

var autoUpdates = true

const checkTimeout = 2 * time.Minute

func newAutoUpdater() *autoUpdater { return &autoUpdater{} }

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
	if plan.Waiting.String() != st.WaitingSays.String() || st.Waiting != "" {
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
		a.recordUpdate(said.So("update-failed", plan.Install, ""), said.So("update-failed-body", "automatic", product.Version).With(said.TextOf(err)))
	}
}

func (a *App) decideAuto(st update.AutoState, now time.Time) update.AutoPlan {
	f := update.Facts{
		Now: now, Current: product.Version, Blocked: autoBlocked(),
		Installing: update.Installing(a.Layout.UpdateLock()),
	}
	if vals, err := a.Settings(); err == nil {
		f.Enabled = vals.Bool(AutoUpdateSetting)
	}
	if s, err := runstatus.Load(a.Layout.RunStatus()); err == nil {
		f.Busy = running(s, now)
	} else {
		f.Busy = said.So("busy-unreadable")
	}
	return update.Decide(st, f)
}

func running(s *runstatus.Status, now time.Time) said.Text {
	for _, r := range s.Entries {
		if run := r.LastRun; run != nil && run.Outcome == runstatus.OutcomeRunning && !runstatus.Stuck(*run, now) {
			return said.So("busy-running", r.Name)
		}
	}
	return said.Text{}
}
