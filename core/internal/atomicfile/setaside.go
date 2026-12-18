package atomicfile

import (
	"os"
	"strings"
	"time"
)

func SetAside(path string, copied bool) (string, error) {
	kept := strings.TrimSuffix(path, ".json") + ".unreadable-" + time.Now().Format("20060102-150405") + ".json"
	if !copied {
		return kept, os.Rename(path, kept)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return kept, err
	}
	return kept, Write(kept, b)
}
