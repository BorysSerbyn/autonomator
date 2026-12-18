package loginitems

import (
	"errors"
)

type LoginItem struct {
	Name      string `json:"name" desc:"Name is ui (macOS's menu bar app, autonomator-ui; Linux's tray) or daemon."`
	Label     string `json:"label"`
	Installed bool   `json:"installed" desc:"Installed is whether it's set up to start at login at all (the\ninstall puts it there)."`
	Enabled   bool   `json:"enabled" desc:"Enabled is whether it starts at login."`
}

type Status struct {
	Installed bool        `json:"installed" desc:"Installed is whether any item is set up to start at login (none before\nthe app is installed)."`
	Enabled   bool        `json:"enabled" desc:"Enabled is true when something is installed and every installed item\nstarts at login."`
	Items     []LoginItem `json:"items"`
}

type RunningOutput struct {
	Daemon    string `json:"daemon" jsonschema:"enum=running,enum=stopped" desc:"Daemon is running or stopped, as the command left it."`
	Changed   bool   `json:"changed" desc:"Changed is whether the command started or stopped it (false: it\nalready was)."`
	UIStopped bool   `json:"uiStopped,omitempty" desc:"UIStopped is whether stop stopped a running menu bar app or tray\n(besides the one that ran it, if one did)."`
}

const (
	daemonRunning = "running"
	daemonStopped = "stopped"
)

func Start(labels map[string]string) (RunningOutput, error) {
	label := labels["daemon"]
	running, err := isDaemonRunning(label)
	if err != nil {
		return RunningOutput{}, err
	}
	if running {
		return RunningOutput{Daemon: daemonRunning}, nil
	}
	if err := startDaemon(label); err != nil {
		return RunningOutput{}, err
	}
	return RunningOutput{Daemon: daemonRunning, Changed: true}, nil
}

func Stop(labels map[string]string, dir string, spare []int) (RunningOutput, error) {
	out := RunningOutput{Daemon: daemonStopped}
	var errs []error
	label := labels["daemon"]
	running, err := isDaemonRunning(label)
	switch {
	case err != nil:
		errs = append(errs, err)
	case running:
		if err := stopDaemon(label); err != nil {
			out.Daemon = daemonRunning
			errs = append(errs, err)
		} else {
			out.Changed = true
		}
	}
	stopped, err := stopFrontends(labels["ui"], dir, spare)
	out.UIStopped = stopped
	if err != nil {
		errs = append(errs, err)
	}
	return out, errors.Join(errs...)
}

func spared(pid int, spare []int) bool {
	for _, p := range spare {
		if p == pid {
			return true
		}
	}
	return false
}

func Summarize(items []LoginItem) Status {
	out := Status{Enabled: true, Items: items}
	for _, it := range items {
		out.Installed = out.Installed || it.Installed
		if it.Installed && !it.Enabled {
			out.Enabled = false
		}
	}
	out.Enabled = out.Enabled && out.Installed
	return out
}
