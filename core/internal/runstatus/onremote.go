package runstatus

import "slices"

var thisAppsOwnPages = []string{"show-app", "show-setup", "show-updates", "show-page"}

func OnRemote(remote string, why Reason) Reason {
	why.Text, why.Fix, why.Setup, why.Target = remote+": "+why.Text, doneOn(remote, why.Fix), false, why.OnRemote(remote)
	return why
}

func OnRemoteAll(remote string, whys []Reason) []Reason {
	out := make([]Reason, len(whys))
	for i, why := range whys {
		out[i] = OnRemote(remote, why)
	}
	return out
}

func (t Target) OnRemote(remote string) Target {
	t.Remote = remote
	if slices.Contains(thisAppsOwnPages, t.Action) {
		t.Action = "show-remotes"
	}
	t.Hook, t.Run, t.Stream = Qualified(remote, t.Hook), Qualified(remote, t.Run), Qualified(remote, t.Stream)
	return t
}

func doneOn(remote, fix string) string {
	if fix == "" {
		return ""
	}
	return "on " + remote + ": " + fix
}

func Qualified(remote, name string) string {
	if name == "" {
		return ""
	}
	return remote + ":" + name
}
