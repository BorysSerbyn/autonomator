package runstatus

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
	if t.Action == "show-setup" {
		t.Action = "show-remotes"
	}
	t.Hook, t.Run, t.Stream = qualified(remote, t.Hook), qualified(remote, t.Run), qualified(remote, t.Stream)
	return t
}

func doneOn(remote, fix string) string {
	if fix == "" {
		return ""
	}
	return "on " + remote + ": " + fix
}

func qualified(remote, name string) string {
	if name == "" {
		return ""
	}
	return remote + ":" + name
}
