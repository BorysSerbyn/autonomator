package statusline

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

const (
	wraps      = "--" + WrapsFlag
	oneWord    = `(?:'[^']*'|"(?:[^"\\]|\\.)*"|\\.|[^'"\\|&;<>()` + "`" + `\s])+`
	oneCommand = oneWord + `(?:\s+` + oneWord + `)*`
)

var (
	ours        = regexp.MustCompile(`^(` + oneCommand + `\s+usage\s+statusline)((?:\s+-` + oneCommand + `)?)$`)
	whatItWraps = regexp.MustCompile(`\s+` + wraps + `[\s=]+["']?([\w-]*)["']?`)
)

func (f Format) isOurs(entry json.RawMessage) (command, carried string, is bool) {
	m := ours.FindStringSubmatch(strings.TrimSpace(f.CommandOf(entry)))
	if m == nil {
		return "", "", false
	}
	if with := whatItWraps.FindStringSubmatch(m[2]); with != nil {
		carried = with[1]
	}
	return m[1] + whatItWraps.ReplaceAllLiteralString(m[2], ""), carried, true
}

func (f Format) mine(entry json.RawMessage) json.RawMessage {
	for {
		_, carried, is := f.isOurs(entry)
		if !is {
			return entry
		}
		entry = carriedBy(carried)
	}
}

func (f Format) MyCommand(entry json.RawMessage) string { return f.CommandOf(f.mine(entry)) }

func (f Format) Carried(text string) (command string) { return f.MyCommand(carriedBy(text)) }

const shownAbove = "AUTONO_STATUS_LINES_SHOWN"

func ShownOnce(command string) (env string, is bool) {
	above, this := strings.Fields(os.Getenv(shownAbove)), fmt.Sprintf("%x", sha256.Sum256([]byte(command)))
	return shownAbove + "=" + strings.Join(append(above, this), " "), len(above) < 5 && !slices.Contains(above, this)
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

func (f Format) WrappedNow() (command string) {
	if entry, err := statusLineOf(f); err == nil {
		if _, carried, is := f.isOurs(entry); is {
			command = f.Carried(carried)
		}
	}
	return command
}

func Installed(f Format) (bool, error) {
	entry, err := statusLineOf(f)
	if err != nil {
		return false, err
	}
	_, _, is := f.isOurs(entry)
	return is, nil
}

func Install(f Format, command string) error {
	return f.changed(func(now json.RawMessage) (json.RawMessage, error) {
		return f.with(now, command+" "+Marker, carrying(f.mine(now)))
	})
}

func Carry(f Format, kept json.RawMessage) (is bool, err error) {
	return is, f.changed(func(now json.RawMessage) (json.RawMessage, error) {
		var command, carried string
		if command, carried, is = f.isOurs(now); !is {
			return now, nil
		}
		mine := cmp.Or(carrying(f.mine(now)), carrying(f.mine(kept)))
		if mine == carried {
			return now, nil
		}
		return f.with(now, command, mine)
	})
}

func Uninstall(f Format) error {
	return f.changed(func(now json.RawMessage) (json.RawMessage, error) {
		return f.mine(now), nil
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
		return atomicfile.Write(linkedTo(f.SettingsPath), settings.encode())
	})
}

func linkedTo(path string) string {
	if is, err := filepath.EvalSymlinks(path); err == nil {
		return is
	}
	to, err := os.Readlink(path)
	if err != nil || filepath.IsAbs(to) {
		return cmp.Or(to, path)
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return path
	}
	return filepath.Join(dir, to)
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
