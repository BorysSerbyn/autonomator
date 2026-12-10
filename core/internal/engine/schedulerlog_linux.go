package engine

import (
	"os/exec"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/loginitems"
)

var SchedulerLog = func(since time.Time) (string, error) {
	out, err := exec.Command("journalctl", "--user", "-u", loginitems.Labels()["scheduler"],
		"--since", since.Format("2006-01-02 15:04:05"), "--no-pager", "-o", "cat").Output()
	return string(out), err
}
