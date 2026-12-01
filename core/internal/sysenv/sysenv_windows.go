package sysenv

import (
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// loginShellPath: Windows has no login shell; the PATH a new terminal would
// get is the registry's (RegistryPath), which a process started at login
// may not have yet (a tool installed since).
func loginShellPath() (string, error) { return RegistryPath(), nil }

// RegistryPath is the PATH a new process gets on Windows: the system's PATH
// then the user's, as the registry has them, with their %variables%
// expanded. Where neither can be read, it's this process's.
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

// registryValue is a string value, expanded, or "" when it can't be read.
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
