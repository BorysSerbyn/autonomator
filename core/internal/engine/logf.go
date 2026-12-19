package engine

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

var (
	logging sync.Mutex
	capping cappedLog
)

func logf(format string, args ...any) {
	logging.Lock()
	defer logging.Unlock()
	fmt.Fprintf(os.Stderr, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	capping.wrote()
}

type logWriter struct{ hook string }

func (w logWriter) Write(p []byte) (int, error) {
	logf("%s: %s", w.hook, string(trimNL(p)))
	return len(p), nil
}

func trimNL(p []byte) []byte {
	for len(p) > 0 && p[len(p)-1] == '\n' {
		p = p[:len(p)-1]
	}
	return p
}

func logTo(w io.Writer, format string, args ...any) {
	if w != nil {
		fmt.Fprintf(w, format+"\n", args...)
	}
}
