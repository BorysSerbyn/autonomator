package views

import (
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
)

func RunRecord(e *history.Entry) {
	if p := e.Program; p != nil && p.OutputTruncated {
		p.Clipped = "It printed more than is kept: this is its start and its end, with what was left out marked between them."
	}
	if e.Result == nil {
		return
	}
	for i := range e.Result.Calls {
		c := &e.Result.Calls[i]
		if !c.Truncated {
			continue
		}
		kept := len(c.Result)
		if c.Error != "" {
			kept = len(c.Error)
		}
		c.Clipped = "Clipped: the run's record keeps only so much."
		if c.ResultSize > 0 {
			c.Clipped = fmt.Sprintf("Clipped: %s of %s kept.", bytesText(kept), bytesText(c.ResultSize))
		}
	}
}

func bytesText(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%d KiB", (n+512)/1024)
}
