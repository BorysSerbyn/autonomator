package remote

var formerCommands = map[string]string{"watchers list": "streams list", "watchers show": "streams show"}

var formerArgs = map[string]string{"watcher": "stream"}

func current(req Request) Request {
	now, ok := formerCommands[req.Command]
	if !ok {
		return req
	}
	req.Command, req.Args = now, renamed(req.Args, formerArgs)
	return req
}

func understood(command string, args map[string]any) (string, map[string]any) {
	for former, now := range formerCommands {
		if now == command {
			return former, renamed(args, inverse(formerArgs))
		}
	}
	return command, args
}

func renamed(args map[string]any, names map[string]string) map[string]any {
	if args == nil {
		return nil
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		if to, ok := names[k]; ok {
			if _, taken := args[to]; !taken {
				k = to
			}
		}
		out[k] = v
	}
	return out
}

func inverse(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[v] = k
	}
	return out
}
