package procgroup

import "os/exec"

func Of(cmd *exec.Cmd) *Group { return &Group{cmd: cmd} }
