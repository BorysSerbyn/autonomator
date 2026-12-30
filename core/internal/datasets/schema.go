package datasets

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"go.yaml.in/yaml/v3"
)

func schemaIn(n *yaml.Node) (string, error) {
	if n.IsZero() || n.Tag == "!!null" {
		return "", errors.New("schema is required: a JSON Schema, for what fits")
	}
	datesAsText(n)
	var is any
	if err := n.Decode(&is); err != nil {
		return "", fmt.Errorf("schema: %w", err)
	}
	raw, err := json.Marshal(is)
	if err != nil {
		return "", fmt.Errorf("schema: it isn't JSON: %w", err)
	}
	schema, err := resolved(raw)
	if err != nil {
		return "", fmt.Errorf("schema: %w", err)
	}
	if ignored := neverChecked(reflect.ValueOf(schema.Schema())); len(ignored) > 0 {
		return "", fmt.Errorf("schema: nothing checks %s, so it can't be in it", strings.Join(ignored, ", "))
	}
	return string(raw), nil
}

func datesAsText(n *yaml.Node) {
	if n.Tag == "!!timestamp" {
		n.Tag = "!!str"
	}
	for _, c := range n.Content {
		datesAsText(c)
	}
}

func resolved(raw []byte) (*jsonschema.Resolved, error) {
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	known, err := (&jsonschema.Schema{Schema: s.Schema}).Resolve(nil)
	if err == nil {
		err = known.Validate(nil)
	}
	if err != nil {
		return nil, err
	}
	return s.Resolve(nil)
}

var types = []string{"null", "boolean", "object", "array", "number", "integer", "string"}

var subschemas = []reflect.Type{reflect.TypeFor[*jsonschema.Schema](), reflect.TypeFor[[]*jsonschema.Schema](), reflect.TypeFor[map[string]*jsonschema.Schema]()}

func neverChecked(of reflect.Value) (found []string) {
	switch s := of.Interface().(type) {
	case *jsonschema.Schema:
		if s == nil {
			return nil
		}
		found = slices.Collect(maps.Keys(s.Extra))
		for keyword, used := range map[string]bool{"format": s.Format != "", "contentEncoding": s.ContentEncoding != "", "contentMediaType": s.ContentMediaType != "", "contentSchema": s.ContentSchema != nil} {
			if used {
				found = append(found, keyword)
			}
		}
		for _, is := range append(slices.Clone(s.Types), s.Type) {
			if is != "" && !slices.Contains(types, is) {
				found = append(found, "type "+is)
			}
		}
		for _, field := range of.Elem().Fields() {
			if slices.Contains(subschemas, field.Type()) {
				found = append(found, neverChecked(field)...)
			}
		}
	case []*jsonschema.Schema:
		for _, one := range s {
			found = append(found, neverChecked(reflect.ValueOf(one))...)
		}
	case map[string]*jsonschema.Schema:
		for _, one := range s {
			found = append(found, neverChecked(reflect.ValueOf(one))...)
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

const MaxSize = 512 << 10

func CheckSize(size int64) error {
	if size > MaxSize {
		return fmt.Errorf("is over %d KB, the most a dataset's file can be", MaxSize>>10)
	}
	return nil
}

type rules struct {
	of      Definition
	schemas map[string]*jsonschema.Resolved
}

func (d Definition) rules() rules { return rules{d, map[string]*jsonschema.Resolved{}} }

func (d Definition) Fits(file string, content []byte) (Kind, error) {
	return d.rules().fits(file, content)
}

func (r rules) fits(file string, content []byte) (Kind, error) {
	k, err := r.of.kindOfFile(file)
	if err != nil {
		return k, err
	}
	if err := r.fitsKind(k, content); err != nil {
		return k, fmt.Errorf("%s doesn't fit %s: %w", file, k.Name, err)
	}
	return k, nil
}

func (r rules) schemaOf(k Kind) (*jsonschema.Resolved, error) {
	if known := r.schemas[k.Name]; known != nil {
		return known, nil
	}
	schema, err := resolved([]byte(k.Schema))
	r.schemas[k.Name] = schema
	return schema, err
}

func (r rules) fitsKind(k Kind, content []byte) error {
	if err := CheckSize(int64(len(content))); err != nil {
		return fmt.Errorf("it %w", err)
	}
	if !utf8.Valid(content) {
		return errors.New("it isn't UTF-8")
	}
	var is any
	if err := json.Unmarshal(content, &is); err != nil {
		return fmt.Errorf("it isn't JSON: %w", err)
	}
	schema, err := r.schemaOf(k)
	if err != nil {
		return err
	}
	if err := schema.Validate(is); err != nil {
		return errors.New(strings.TrimPrefix(err.Error(), "validating root: "))
	}
	return nil
}

func (d Definition) kindOfFile(file string) (Kind, error) {
	if err := checkPath(file); err != nil {
		return Kind{}, fmt.Errorf("%s %w", file, err)
	}
	for _, k := range d.Kinds {
		if k.has(file) {
			return k, nil
		}
	}
	var keeps []string
	for _, k := range d.Kinds {
		keeps = append(keeps, k.Name+" ("+k.Path+")")
	}
	return Kind{}, fmt.Errorf("%s keeps no such file as %s: it keeps %s", d.Name(), file, strings.Join(keeps, ", "))
}
