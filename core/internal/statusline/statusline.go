package statusline

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

const (
	Marker    = "usage statusline"
	WrapsFlag = "wraps"
)

type Format struct {
	SettingsPath string
	Key          string
	Type         string
	TypeField    string
	CommandField string
}

func (f Format) CommandOf(entry json.RawMessage) string {
	var v map[string]any
	_ = json.Unmarshal(entry, &v)
	c, _ := v[f.CommandField].(string)
	return c
}

var ours = regexp.MustCompile(Marker + `(?: ` + wraps + ` (\S+))?$`)

const wraps = "--" + WrapsFlag

func (f Format) isOurs(entry json.RawMessage) (carried string, is bool) {
	m := ours.FindStringSubmatch(strings.TrimSpace(f.CommandOf(entry)))
	if m == nil {
		return "", false
	}
	return m[1], true
}

func carrying(mine json.RawMessage) string {
	var short bytes.Buffer
	if json.Compact(&short, mine) != nil || short.String() == "null" {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(short.Bytes())
}

func carriedBy(text string) json.RawMessage {
	mine, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil || !json.Valid(mine) {
		return nil
	}
	return mine
}

func (f Format) Wrapped(carried string) string { return f.CommandOf(carriedBy(carried)) }

func (f Format) WrappedNow() (command string) {
	if entry, err := statusLineOf(f); err == nil {
		if carried, is := f.isOurs(entry); is {
			command = f.Wrapped(carried)
		}
	}
	return command
}

func Installed(f Format) (bool, error) {
	entry, err := statusLineOf(f)
	if err != nil {
		return false, err
	}
	_, is := f.isOurs(entry)
	return is, nil
}

func Install(f Format, command string) error {
	return f.changed(func(now json.RawMessage) (json.RawMessage, error) {
		carried, is := f.isOurs(now)
		if !is {
			carried = carrying(now)
		}
		return f.with(now, command+" "+Marker, carried)
	})
}

func Carry(f Format, mine json.RawMessage) (is bool, err error) {
	return is, f.changed(func(now json.RawMessage) (json.RawMessage, error) {
		var carried string
		if carried, is = f.isOurs(now); !is || carried != "" {
			return now, nil
		}
		return f.with(now, strings.TrimSpace(f.CommandOf(now)), carrying(mine))
	})
}

func Uninstall(f Format) error {
	return f.changed(func(now json.RawMessage) (json.RawMessage, error) {
		if carried, is := f.isOurs(now); is {
			return carriedBy(carried), nil
		}
		return now, nil
	})
}

func (f Format) with(entry json.RawMessage, command, carried string) (json.RawMessage, error) {
	if carried != "" {
		command += " " + wraps + " " + carried
	}
	fields := map[string]any{}
	if entry != nil {
		_ = json.Unmarshal(entry, &fields)
	}
	fields[f.TypeField], fields[f.CommandField] = f.Type, command
	return json.Marshal(fields)
}

func (f Format) changed(to func(now json.RawMessage) (json.RawMessage, error)) error {
	return atomicfile.Locked(f.SettingsPath, func() error {
		b, err := readSettings(f.SettingsPath)
		if err != nil {
			return err
		}
		settings, err := parseObject(b)
		if err != nil {
			return fmt.Errorf("%s: %w", f.SettingsPath, err)
		}
		now := settings.get(f.Key)
		is, err := to(now)
		if err != nil || bytes.Equal(is, now) {
			return err
		}
		settings.set(f.Key, is)
		return atomicfile.Write(f.SettingsPath, settings.encode())
	})
}

func statusLineOf(f Format) (json.RawMessage, error) {
	b, err := readSettings(f.SettingsPath)
	if err != nil {
		return nil, err
	}
	obj, err := parseObject(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.SettingsPath, err)
	}
	return obj.get(f.Key), nil
}

func readSettings(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []byte("{}"), nil
	}
	return b, err
}

type object struct {
	keys   []string
	values map[string]json.RawMessage
}

func parseObject(b []byte) (*object, error) {
	if len(bytes.TrimSpace(b)) == 0 {
		b = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("not a JSON object")
	}
	obj := &object{values: map[string]json.RawMessage{}}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		if _, dup := obj.values[key]; !dup {
			obj.keys = append(obj.keys, key)
		}
		obj.values[key] = v
	}
	return obj, nil
}

func (o *object) get(key string) json.RawMessage { return o.values[key] }

func (o *object) set(key string, v json.RawMessage) {
	if v == nil {
		delete(o.values, key)
		for i, k := range o.keys {
			if k == key {
				o.keys = append(o.keys[:i], o.keys[i+1:]...)
				break
			}
		}
		return
	}
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = v
}

func (o *object) encode() []byte {
	var buf bytes.Buffer
	buf.WriteString("{")
	for i, k := range o.keys {
		if i > 0 {
			buf.WriteString(",")
		}
		key, _ := json.Marshal(k)
		var v bytes.Buffer
		if err := json.Indent(&v, o.values[k], "  ", "  "); err != nil {
			v.Write(o.values[k])
		}
		fmt.Fprintf(&buf, "\n  %s: %s", key, v.Bytes())
	}
	if len(o.keys) > 0 {
		buf.WriteString("\n")
	}
	buf.WriteString("}\n")
	return buf.Bytes()
}
