package apps

import "github.com/BorysSerbyn/autonomator/core/internal/winproc"

func Running(process string) bool { return winproc.Named(process) }
