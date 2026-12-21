package runstatus

func OnRemote(remote string, why Reason) Reason {
	why.Text, why.Fix, why.Setup, why.Target = remote+": "+why.Text, doneOn(remote, why.Fix), false, why.onRemote(remote)
	return why
}

func OnRemoteAll(remote string, whys []Reason) []Reason {
	out := make([]Reason, len(whys))
	for i, why := range whys {
		out[i] = OnRemote(remote, why)
	}
	return out
}

func (r Entry) OnRemote(remote string, connected bool) Entry {
	r.Remote, r.Name, r.Target, r.Running = remote, remote+":"+r.Name, r.Target.onRemote(remote), r.Running && connected
	r.Problems = OnRemoteAll(remote, r.Problems)
	if r.LastRun != nil {
		run := *r.LastRun
		run.ID, run.Hook = qualified(remote, run.ID), qualified(remote, run.Hook)
		r.LastRun = &run
	}
	return r
}

func (t Target) OnRemote(remote string) Target { return t.onRemote(remote) }

func (t Target) onRemote(remote string) Target {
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
