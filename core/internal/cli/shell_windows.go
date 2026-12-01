package cli

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// detach makes cmd outlive this process and the console it runs in: a
// process group of its own, with a console of its own that's never shown
// (so it opens no window, and what it starts shares that console).
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
	}
}

// runShell runs a status line command as Claude Code does on Windows:
// through Git Bash when it's installed, else PowerShell; with the given
// stdin, stdout and stderr, and waits for it.
func runShell(command string, stdin io.Reader, stdout, stderr io.Writer) error {
	var cmd *exec.Cmd
	if bash := gitBash(); bash != "" {
		cmd = exec.Command(bash, "-c", command)
	} else {
		cmd = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", command)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}

// gitBash is Git for Windows' bash, as Claude Code finds it
// (CLAUDE_CODE_GIT_BASH_PATH, else beside git on PATH), or "".
func gitBash() string {
	if p := os.Getenv("CLAUDE_CODE_GIT_BASH_PATH"); p != "" {
		return p
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return ""
	}
	// git.exe is in <Git>\cmd (or <Git>\bin, or <Git>\mingw64\bin); bash in <Git>\bin.
	for _, up := range []string{"..", filepath.Join("..", "..")} {
		bash := filepath.Join(filepath.Dir(git), up, "bin", "bash.exe")
		if _, err := os.Stat(bash); err == nil {
			return filepath.Clean(bash)
		}
	}
	return ""
}

// plainWord is a word both Git Bash and PowerShell read as it is.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:~-]+$`)

// shellQuote writes a path for a status line command, which Claude Code
// runs through Git Bash or PowerShell, whose quoting differs: with forward
// slashes (Git Bash drops backslashes), and with nothing to quote, as
// both read it the same, else as its short (8.3) name, which has no
// spaces; quoted for Git Bash when there's none.
func shellQuote(s string) string {
	if w := filepath.ToSlash(s); plainWord.MatchString(w) {
		return w
	}
	if short := shortPath(s); short != "" {
		if w := filepath.ToSlash(short); plainWord.MatchString(w) {
			return w
		}
	}
	return "'" + strings.ReplaceAll(filepath.ToSlash(s), "'", `'\''`) + "'"
}

// shortPath is path's short (8.3) name, or "" when it has none.
func shortPath(path string) string {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetShortPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}
