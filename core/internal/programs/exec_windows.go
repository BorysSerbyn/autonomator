package programs

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

var DefaultPath = sysenv.RegistryPath()

var systemEnv = []string{
	"SystemRoot", "SystemDrive", "windir", "ComSpec", "PATHEXT", "OS",
	"USERPROFILE", "USERNAME", "USERDOMAIN", "COMPUTERNAME", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA",
	"ProgramData", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432",
	"CommonProgramFiles", "CommonProgramFiles(x86)", "CommonProgramW6432",
	"PROCESSOR_ARCHITECTURE", "NUMBER_OF_PROCESSORS", "PSModulePath", "TEMP", "TMP",
}

const powershellExt = ".ps1"

func IsExecutable(path string, info fs.FileInfo) bool {
	if !info.Mode().IsRegular() {
		return false
	}
	ext := strings.ToLower(filepath.Ext(path))
	return ext != "" && (ext == powershellExt || slices.Contains(pathExt(), ext))
}

func notExecutable(exe string) string {
	return "its executable " + exe + " can't be run (it must end in .exe, .cmd, .bat, .ps1 or another of PATHEXT's extensions)"
}

func pathExt() []string {
	v := os.Getenv("PATHEXT")
	if v == "" {
		v = ".COM;.EXE;.BAT;.CMD"
	}
	var out []string
	for _, e := range strings.Split(strings.ToLower(v), ";") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

func command(exe string, args []string) (string, []string) {
	if strings.EqualFold(filepath.Ext(exe), powershellExt) {
		return "powershell.exe", append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", exe}, args...)
	}
	return exe, args
}

func inherit(cmd *exec.Cmd, files []*os.File) error {
	for _, f := range files {
		h := windows.Handle(f.Fd())
		if err := windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return err
		}
		cmd.SysProcAttr.AdditionalInheritedHandles = append(cmd.SysProcAttr.AdditionalInheritedHandles, syscall.Handle(h))
	}
	return nil
}
