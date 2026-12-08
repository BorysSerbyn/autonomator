// Package contracttest checks Go types against the JSON Schemas in contracts/.
package contracttest

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Load reads a schema file.
func Load(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var node map[string]any
	if err := json.Unmarshal(b, &node); err != nil {
		t.Fatal(err)
	}
	return node
}

// Fields checks that each of typ's JSON fields is a property of node, all
// the way down; $refs are resolved in root.
func Fields(t *testing.T, where string, typ reflect.Type, root, node map[string]any) {
	t.Helper()
	node = resolve(root, node)
	for typ.Kind() == reflect.Slice || typ.Kind() == reflect.Pointer {
		if typ.Kind() == reflect.Slice {
			items, _ := node["items"].(map[string]any)
			node = resolve(root, items)
		}
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || typ == reflect.TypeOf(time.Time{}) {
		return
	}
	props := properties(root, node)
	for i := range typ.NumField() {
		f := typ.Field(i)
		if f.Anonymous {
			Fields(t, where, f.Type, root, node)
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if props[name] == true {
			continue
		}
		prop, ok := props[name].(map[string]any)
		if !ok {
			t.Errorf("%s: no property %q (%s.%s)", where, name, typ.Name(), f.Name)
			continue
		}
		Fields(t, where+"."+name, f.Type, root, prop)
	}
}

func resolve(root, node map[string]any) map[string]any {
	ref, ok := node["$ref"].(string)
	if !ok {
		return node
	}
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		root, _ = root[part].(map[string]any)
	}
	return root
}

func properties(root, node map[string]any) map[string]any {
	props := map[string]any{}
	if p, ok := node["properties"].(map[string]any); ok {
		for k, v := range p {
			props[k] = v
		}
	}
	all, _ := node["allOf"].([]any)
	for _, part := range all {
		if m, ok := part.(map[string]any); ok {
			for k, v := range properties(root, resolve(root, m)) {
				props[k] = v
			}
		}
	}
	return props
}
