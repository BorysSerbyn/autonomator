package former

import (
	"bytes"
	"encoding/json"
	"strings"
)

const Stream = "watcher"

var keys = map[string]string{
	"watcher":        "stream",
	"watcherProblem": "streamProblem",
	"withWatcher":    "withStream",
	"watchers":       "streams",
}

var values = map[string]map[string]string{
	"kind":   {"watcher": "stream"},
	"action": {"show-watcher": "show-stream"},
}

var modes = map[string]string{"stream": "live"}

func Kind(kind string) string {
	if now, ok := values["kind"][kind]; ok {
		return now
	}
	return kind
}

func Kinds() map[string]string { return values["kind"] }

func Mode(mode string) string {
	if now, ok := modes[mode]; ok {
		return now
	}
	return mode
}

func Key(key string) string {
	if name, ok := strings.CutPrefix(key, Stream+":"); ok {
		return "stream:" + name
	}
	return key
}

func Unmarshal(b []byte, v any) error {
	if !bytes.Contains(b, []byte("atcher")) {
		return json.Unmarshal(b, v)
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return json.Unmarshal(b, v)
	}
	Rename(m)
	for key, renamed := range values {
		var s string
		if raw, ok := m[key]; ok && json.Unmarshal(raw, &s) == nil {
			if now, ok := renamed[s]; ok {
				m[key], _ = json.Marshal(now)
			}
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func Rename(m map[string]json.RawMessage) {
	for from, to := range keys {
		raw, ok := m[from]
		if !ok {
			continue
		}
		if _, has := m[to]; !has || string(m[to]) == `""` || string(m[to]) == "null" {
			m[to] = raw
		}
		delete(m, from)
	}
}

type StreamMode string

func (m *StreamMode) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*m = StreamMode(Mode(s))
	return nil
}
