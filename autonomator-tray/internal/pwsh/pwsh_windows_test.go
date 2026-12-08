package pwsh

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// argsEnv makes this test binary write its arguments (JSON) to the file it
// names, and exit: a command to run through cmd and PowerShell.
const argsEnv = "PWSH_TEST_ARGS_TO"

func TestMain(m *testing.M) {
	if out := os.Getenv(argsEnv); out != "" {
		b, _ := json.Marshal(os.Args[1:])
		_ = os.WriteFile(out, b, 0o600)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// On Windows itself: a command whose path has what cmd reads as its own
// (& ( ) ^ and spaces, as a profile may), run as the tray opens a screen in
// a terminal (cmd's start, then PowerShell with the command encoded), gets
// its arguments as they were.
func TestCallThroughCmd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Tom & Jerry (x) ^1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "cli.exe")
	b, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, b, 0o700); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "args.json")
	args := []string{"routines", "show", "a&b", "it’s"}
	cmd := exec.Command("cmd.exe")
	// As the tray's terminal, but waiting here (/b /wait) and leaving
	// PowerShell when the command ends (no -NoExit).
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       `cmd.exe /d /c start "" /b /wait powershell.exe -NoProfile -NonInteractive -EncodedCommand ` + Encode(Call(append([]string{exe}, args...))),
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	cmd.Env = append(os.Environ(), argsEnv+"="+out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	b, err = os.ReadFile(out)
	if err != nil {
		t.Fatalf("the command didn't run: %v", err)
	}
	var got []string
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(args) {
		t.Fatalf("got %q, want %q", got, args)
	}
	for i := range args {
		if got[i] != args[i] {
			t.Fatalf("got %q, want %q", got, args)
		}
	}
}
