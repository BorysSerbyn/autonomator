package atomicfile

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func SetAside(path, folder string, copied bool) (string, error) {
	f, err := os.CreateTemp(folder, strings.TrimSuffix(filepath.Base(path), ".json")+".unreadable-"+time.Now().Format("20060102-150405")+"-*.json")
	if err != nil {
		return "", cause(err)
	}
	kept := f.Name()
	switch err = f.Close(); {
	case err != nil:
	case copied:
		var b []byte
		if b, err = os.ReadFile(path); err == nil {
			err = Write(kept, b)
		}
	default:
		err = os.Rename(path, kept)
	}
	if err != nil {
		_ = os.Remove(kept)
	}
	return kept, cause(err)
}
