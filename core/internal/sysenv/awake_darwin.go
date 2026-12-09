package sysenv

import (
	"os"
	"os/exec"
	"regexp"
	"strconv"
)

func KeepAwake() (release func()) {
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if err := cmd.Start(); err != nil {
		return func() {}
	}
	return func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}

const capabilityGraphics = 0x2

var systemCapabilities = regexp.MustCompile(`"System Capabilities" = (\d+)`)

func FullyAwake() bool {
	out, err := exec.Command("/usr/sbin/ioreg", "-n", "IOPMrootDomain", "-d1", "-r").Output()
	if err != nil {
		return true
	}
	return fullyAwake(out)
}

func fullyAwake(ioreg []byte) bool {
	m := systemCapabilities.FindSubmatch(ioreg)
	if m == nil {
		return true
	}
	caps, err := strconv.ParseUint(string(m[1]), 10, 32)
	return err != nil || caps&capabilityGraphics != 0
}
