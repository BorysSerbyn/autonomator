package history

import (
	"errors"
	"strings"
	"time"
)

var ErrNotFound = errors.New("shim: the rewrite has no sentinel")

func stamp(t time.Time) string { return strings.TrimPrefix(RunID("", t), "/") }
