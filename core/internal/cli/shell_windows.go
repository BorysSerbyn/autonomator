package cli

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/autonomator/core/internal/winproc"
)

func detach(cmd *exec.Cmd) { winproc.Detach(cmd) }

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

func gitBash() string {
	if p := os.Getenv("CLAUDE_CODE_GIT_BASH_PATH"); p != "" {
		return p
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return ""
	}
	for _, up := range []string{"..", filepath.Join("..", "..")} {
		bash := filepath.Join(filepath.Dir(git), up, "bin", "bash.exe")
		if _, err := os.Stat(bash); err == nil {
			return filepath.Clean(bash)
		}
	}
	return ""
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:~-]+$`)

func shellQuote(s string) string {
	if w := filepath.ToSlash(s); plainWord.MatchString(w) {
		return w
	}
	if short := shortPath(s); short != "" {
		if w := filepath.ToSlash(short); plainWord.MatchString(w) {
			return w
		}
	}
	return shQuote(filepath.ToSlash(s))
}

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

func ignoreBrokenPipes() {}
