package programs

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/process-automator/core/internal/sysenv"
)

// DefaultPath is the PATH a program runs with: the user's and the system's
// PATH as the registry has them, what a new terminal would see (a scheduler
// started at login may have an older one).
var DefaultPath = sysenv.RegistryPath()

// systemEnv are the variables Windows' own programs need, given to every
// program as the app has them (without SystemRoot, even the network fails).
var systemEnv = []string{
	"SystemRoot", "SystemDrive", "windir", "ComSpec", "PATHEXT", "OS",
	"USERPROFILE", "USERNAME", "USERDOMAIN", "COMPUTERNAME", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA",
	"ProgramData", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432",
	"CommonProgramFiles", "CommonProgramFiles(x86)", "CommonProgramW6432",
	"PROCESSOR_ARCHITECTURE", "NUMBER_OF_PROCESSORS", "PSModulePath", "TEMP", "TMP",
}

// powershellExt is run through PowerShell; PATHEXT's extensions run as they are.
const powershellExt = ".ps1"

// IsExecutable is whether a file can be run as a program: Windows has no
// execute bit, so it's a file ending in one of PATHEXT's extensions, or a
// PowerShell script.
func IsExecutable(path string, info fs.FileInfo) bool {
	if !info.Mode().IsRegular() {
		return false
	}
	ext := strings.ToLower(filepath.Ext(path))
	return ext != "" && (ext == powershellExt || slices.Contains(pathExt(), ext))
}

// notExecutable says how to make a file one IsExecutable runs.
func notExecutable(exe string) string {
	return "its executable " + exe + " can't be run (it must end in .exe, .cmd, .bat, .ps1 or another of PATHEXT's extensions)"
}

// pathExt is PATHEXT's extensions, lower case.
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

// command is what runs exe with args: a PowerShell script through
// PowerShell, anything else as it is (CreateProcess runs .cmd and .bat
// files through cmd itself).
func command(exe string, args []string) (string, []string) {
	if strings.EqualFold(filepath.Ext(exe), powershellExt) {
		return "powershell.exe", append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", exe}, args...)
	}
	return exe, args
}
