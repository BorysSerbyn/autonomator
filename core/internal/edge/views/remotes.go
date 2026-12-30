package views

import (
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func Remotes(rows []runstatus.Remote, now time.Time) RemotesView {
	v := RemotesView{Remotes: make([]runstatus.Remote, len(rows)), Count: "None"}
	if len(rows) > 0 {
		v.Count = words.Counted(len(rows), "remote")
	}
	wrong := 0
	for i, r := range rows {
		Remote(&r, now)
		v.Remotes[i] = r
		if len(r.Problems) > 0 {
			wrong++
		}
		for _, why := range r.Problems {
			if v.Health == "" || v.Health != runstatus.HealthError && why.Health == runstatus.HealthError {
				v.Health, v.Summary = why.Health, why.Text
			}
		}
	}
	if wrong > 1 {
		v.Summary = fmt.Sprintf("%d have problems", wrong)
	}
	return v
}
