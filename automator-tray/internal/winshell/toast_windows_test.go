package winshell

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/process-automator/automator-tray/internal/pwsh"
)

// On Windows itself: a toast whose text has PowerShell's quotes (’ above
// all) loads as it is, and none of it runs. The toast isn't shown: only its
// XML is loaded, as ToastScript does first.
func TestToastScriptOnWindows(t *testing.T) {
	dir := t.TempDir()
	marker, loaded := dir+`\ran`, dir+`\loaded.xml`
	hostile := "It’s done’); New-Item -ItemType File '" + marker + "'; (‘ & 'x'"
	content := Toast{Title: hostile, Body: "it's <b>"}.XML("pa", 1)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand",
		pwsh.Encode(toastLoad+"\n[IO.File]::WriteAllText($env:TOAST_TEST_OUT, $x.GetXml())"))
	cmd.Env = append(append(os.Environ(), ToastEnv("com.example.app", content)...), "TOAST_TEST_OUT="+loaded)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the toast's text ran")
	}
	b, err := os.ReadFile(loaded)
	if err != nil || !strings.Contains(string(b), "It’s done’)") {
		t.Errorf("the title didn't load as it is: %s, %v", b, err)
	}
}
