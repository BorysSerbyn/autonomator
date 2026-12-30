package main

import (
	"fmt"
	"os"
	"time"
)

const (
	loadEvents    = 1200
	loadPerSecond = 10
	loadPrinting  = loadEvents / loadPerSecond * time.Second
	loadDraining  = 30 * time.Second
	loadBurst     = 5
	loadJobEvery  = 5
	loadHooks     = 4
	loadPolls     = 3
	loadPollEvery = 5 * time.Second
	loadScheduled = 20
	loadMinutes   = int(loadPrinting / time.Minute)
	loadRuns      = loadEvents/loadJobEvery*loadHooks + loadScheduled*loadMinutes
	loadAdding    = 10 * time.Second
	loadEditEvery = 5 * time.Second
)

const (
	addingThings   = "things added"
	underLoad      = "load"
	withTheAppOpen = "load, app open"
	draining       = "draining"
)

var loadRunsMissed = figure{"load runs missed", fmt.Sprintf("of %d", loadRuns), margin{}, func(d *daemon) float64 {
	return float64(loadRuns - d.loadRunsDone())
}}

const (
	countRun = `cat > /dev/null; echo >> "$HOME/ran"`
	jobRun   = "sleep 0.1; " + countRun
)

var loadStream = executable{"load", fmt.Sprintf(`while [ ! -e "$HOME/loaded" ]; do sleep 0.2; done
i=0
while [ $i -lt %d ]; do
  type=tick; [ $((i %% %d)) -lt %d ] && type=job
  i=$((i+1)); echo "{\"id\":\"e$i\",\"type\":\"$type\"}"
  [ $((i %% %d)) -eq 0 ] && sleep %g
done
exec sleep 1000000`, loadEvents, loadBurst*loadJobEvery, loadBurst, loadBurst, float64(loadBurst)/loadPerSecond), "mode: live\nevents:\n  tick: A tick nobody hears\n  job: A job to do\n"}

func (m *measurement) load() error {
	fmt.Printf("Now %d things added, then the load: %d events in %s, %d at once, %d of them heard by %d hooks, %d routines due every minute and %d streams polled every %s (%d runs), with the app open and followed by another core for the second half\n",
		2*loadPolls+loadScheduled, loadEvents, loadPrinting, loadBurst, loadEvents/loadJobEvery, loadHooks, loadScheduled, loadPolls, loadPollEvery, loadRuns)
	if err := m.part(addingThings, loadAdding, (*daemon).addLoad); err != nil {
		return err
	}
	if err := m.part(underLoad, loadPrinting/2, (*daemon).startLoad); err != nil {
		return err
	}
	if err := m.part(withTheAppOpen, loadPrinting/2, (*daemon).openFrontend); err != nil {
		return err
	}
	if err := m.part(draining, loadDraining, nil); err != nil {
		return err
	}
	if err := each(m.daemons, func(d *daemon) error { return d.frontend.session.leave() }); err != nil {
		return err
	}
	return each(m.daemons, (*daemon).healthy)
}

func (d *daemon) addLoad() error {
	starts := time.Now().Add(loadAdding)
	first, last := starts.Add(time.Minute), starts.Add(2*time.Minute)
	due := fmt.Sprintf("\"%d,%d %d,%d * * *\"", first.Minute(), last.Minute(), first.Hour(), last.Hour())
	for i := range loadPolls {
		name := fmt.Sprintf("poll-%d", i+1)
		poll := fmt.Sprintf(`[ -n "$(find "$HOME/loaded" -newermt "%.0f seconds ago" 2>/dev/null)" ] && echo "{\"id\":\"$(date +%%s%%N)\",\"type\":\"news\"}"
echo '{"cursor":"c"}'`, loadPrinting.Seconds()+20)
		if err := d.addStream(executable{name, poll, fmt.Sprintf("mode: poll\ninterval: %s\nevents:\n  news: Something new\n", loadPollEvery)}); err != nil {
			return err
		}
		if err := d.addProgram(executable{"on-" + name, "true", fmt.Sprintf("on: {stream: %s, type: news}\nrate: 3600\nexpect: {schedule: %s, grace: 15s}\n", name, due)}); err != nil {
			return err
		}
	}
	for i := range loadScheduled {
		if err := d.addProgram(executable{fmt.Sprintf("due-%d", i+1), countRun, "schedule: " + due + "\n"}); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) startLoad() error {
	go func() {
		if err := d.edit("Edited under load", int(loadPrinting/loadEditEvery), loadEditEvery); err != nil {
			fail(err)
		}
	}()
	return os.WriteFile(d.path("loaded"), nil, 0o644)
}

func (d *daemon) loadRunsDone() int {
	info, err := os.Stat(d.path("ran"))
	if err != nil {
		return 0
	}
	return int(info.Size())
}
