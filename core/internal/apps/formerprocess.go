package apps

import (
	"fmt"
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
	path := filepath.Join(dir, DescriptionFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	process := formerProcess(raw)
	if process == "" {
		return "", nil
	}
	script, body := processCheck(process)
	if _, err := os.Lstat(filepath.Join(dir, script)); err == nil {
		return "", fmt.Errorf("its process can't become a running script: %s is taken", filepath.Join(dir, script))
	}
	if err := os.WriteFile(filepath.Join(dir, script), []byte(body), 0o755); err != nil {
		return "", err
	}
	if err := atomicfile.Write(path, processLine.ReplaceAll(raw, []byte("running: ./"+script))); err != nil {
		return "", err
	}
	return string(raw), nil
}

func formerProcess(raw []byte) string {
	var f struct {
		Process string `yaml:"process"`
		Running string `yaml:"running"`
	}
	if yaml.Unmarshal(raw, &f) != nil || f.Running != "" {
		return ""
	}
	return f.Process
}
