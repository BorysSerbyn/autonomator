package app

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Info struct {
	Name      string
	Command   string
	CLI       string
	Version   string
	BundleID  string
	Icons     string
	URLScheme string
}

const IconsFolder = "tray"

func Discover(exe, dir string) (Info, error) {
	if dir == "" {
		root := filepath.Dir(filepath.Dir(exe))
		matches, _ := filepath.Glob(filepath.Join(root, "share", "*", IconsFolder))
		var found []string
		for _, m := range matches {
			if _, err := os.Stat(filepath.Join(filepath.Dir(m), "install.env")); err == nil {
				found = append(found, filepath.Dir(m))
			}
		}
		switch len(found) {
		case 0:
			return Info{}, fmt.Errorf("no app beside %s: expected %s", exe,
				filepath.Join(root, "share", "<folder>", "install.env"))
		case 1:
			dir = found[0]
		default:
			return Info{}, fmt.Errorf("more than one app beside %s: %s", exe, strings.Join(found, ", "))
		}
	}
	env, err := readEnv(filepath.Join(dir, "install.env"))
	if err != nil {
		return Info{}, err
	}
	info := Info{
		Name: env["NAME"], Command: env["COMMAND"], Version: env["VERSION"], BundleID: env["BUNDLE_ID"],
		Icons: filepath.Join(dir, IconsFolder), URLScheme: env["URL_SCHEME"],
	}
	if info.Name == "" || info.Command == "" || strings.ContainsRune(info.Command, '/') {
		return Info{}, fmt.Errorf("%s doesn't name the app (NAME, COMMAND)", filepath.Join(dir, "install.env"))
	}
	if info.Version == "" {
		info.Version = "dev"
	}
	info.CLI = filepath.Join(filepath.Dir(exe), info.Command+ExeSuffix)
	if st, err := os.Stat(info.CLI); err != nil || !Runnable(info.CLI, st) {
		return Info{}, fmt.Errorf("no %s CLI beside the tray (%s)", info.Name, info.CLI)
	}
	return info, nil
}

func readEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	env := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		}
		env[key] = value
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(env) == 0 {
		return nil, errors.New(path + " is empty")
	}
	return env, nil
}
