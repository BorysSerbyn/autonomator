package sysenv

import (
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func loginShellPath() (string, error) { return RegistryPath(), nil }

func Writable(string) error { return nil }

func RegistryPath() string {
	var parts []string
	for _, k := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`},
		{registry.CURRENT_USER, `Environment`},
	} {
		if v := registryValue(k.root, k.path, "Path"); v != "" {
			parts = append(parts, v)
		}
	}
	if len(parts) == 0 {
		return os.Getenv("PATH")
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

func registryValue(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer func() { _ = k.Close() }()
	v, typ, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	if typ == registry.EXPAND_SZ {
		if x, err := registry.ExpandString(v); err == nil {
			v = x
		}
	}
	return strings.Trim(v, ";")
}
