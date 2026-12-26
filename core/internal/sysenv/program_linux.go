package sysenv

import "os"

func RunningProgram() (os.FileInfo, error) { return os.Stat("/proc/self/exe") }
