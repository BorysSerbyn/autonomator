//go:build unix

package procgroup

import (
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"
)

const endsGroups = `groups=
while read -r op group; do
	case $op in
	+) groups="$groups $group" ;;
	-) kept=; for g in $groups; do [ "$g" = "$group" ] || kept="$kept $g"; done; groups=$kept ;;
	esac
done
for g in $groups; do kill -s KILL -- "-$g" 2>/dev/null; done`

type groupEnder struct {
	once sync.Once
	mu   sync.Mutex
	in   io.WriteCloser
}

var ends groupEnder

func (e *groupEnder) tell(op string, group int) {
	e.once.Do(e.start)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.in != nil {
		_, _ = fmt.Fprintln(e.in, op, group)
	}
}

func (e *groupEnder) start() {
	cmd := exec.Command("/bin/sh", "-c", endsGroups)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, err := cmd.StdinPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	e.in = in
	go func() { _ = cmd.Wait() }()
}
