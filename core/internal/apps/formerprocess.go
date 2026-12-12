package apps

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

var processLine = regexp.MustCompile(`(?m)^process:.*$`)

func NamesProcess(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, DescriptionFile))
	return err == nil && formerProcess(raw) != ""
}

func ReplaceProcess(dir string) (former string, err error) {
	desc := filepath.Join(dir, DescriptionFile)
	raw, err := os.ReadFile(desc)
	if err != nil {
		return "", err
	}
	process := formerProcess(raw)
	if process == "" {
		return "", nil
	}
	script, body := processCheck(process)
	path := filepath.Join(dir, script)
	if had, err := os.ReadFile(path); err == nil && string(had) != body || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("its process can't become a running script: %s is taken", path)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		return "", err
	}
	if err := atomicfile.Write(desc, processLine.ReplaceAll(raw, []byte("running: ./"+script))); err != nil {
		return "", err
	}
	return string(raw), nil
}

func formerProcess(raw []byte) string {
	var f file
	if yaml.Unmarshal(raw, &f) != nil || f.Running != "" {
		return ""
	}
	return f.Process
}
