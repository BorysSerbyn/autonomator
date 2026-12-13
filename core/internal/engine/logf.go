package engine

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

var logWords = func(err error) error { return err }

func UseLogWords(word func(error) error) { logWords = word }

func worded(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case said.Text:
			out[i] = logWords(&said.Error{Text: v})
		case error:
			out[i] = logWords(v)
		default:
			out[i] = a
		}
	}
	return out
}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, worded(args)...))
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
		fmt.Fprintf(w, format+"\n", worded(args)...)
	}
}
