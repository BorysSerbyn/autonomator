package loginitems

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/winproc"
)

func Labels() map[string]string {
	return map[string]string{"ui": product.Command + "-tray", "daemon": product.Command + "-daemon"}
}

const (
	runKeyPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKeyPath = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

var runEntries runKey = registryRun{}

type runKey interface {
	installed(name string) bool
	approved(name string) bool
	setApproved(name string, on bool) error
}

type registryRun struct{}

func (registryRun) installed(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer func() { _ = k.Close() }()
	_, _, err = k.GetStringValue(name)
	return err == nil
}

func (registryRun) approved(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, approvedKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer func() { _ = k.Close() }()
	b, _, err := k.GetBinaryValue(name)
	if err != nil || len(b) == 0 {
		return true
	}
	return b[0]&1 == 0
}

func (registryRun) setApproved(name string, on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, approvedKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer func() { _ = k.Close() }()
	b := make([]byte, 12)
	b[0] = 2
	if !on {
		b[0] = 3
		ft := windows.NsecToFiletime(time.Now().UnixNano())
		for i := 0; i < 4; i++ {
			b[4+i] = byte(ft.LowDateTime >> (8 * i))
			b[8+i] = byte(ft.HighDateTime >> (8 * i))
		}
	}
	return k.SetBinaryValue(name, b)
}

func List(labels map[string]string) ([]LoginItem, error) {
	var items []LoginItem
	for name, label := range labels {
		it := LoginItem{Name: name, Label: label, Installed: runEntries.installed(label)}
		it.Enabled = it.Installed && runEntries.approved(label)
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

func Set(labels map[string]string, on bool) error {
	var errs []error
	for _, label := range labels {
		if !runEntries.installed(label) {
			continue
		}
		if err := runEntries.setApproved(label, on); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", label, err))
		}
	}
	return errors.Join(errs...)
}

const UIName = "tray app"

var frontendExecutables = []string{"autonomator-tray.exe", "autonomator-windows.exe"}

func daemonData() (string, error) {
	cfg, err := config.DefaultPath()
	if err != nil {
		return "", err
	}
	return filepath.Dir(cfg), nil
}

func DaemonLog(dataDir string) string { return filepath.Join(dataDir, "daemon.log") }

func DaemonPIDFile(dataDir string) string { return filepath.Join(dataDir, "daemon.pid") }

func StopEventName(lockPath string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(lockPath))))
	return `Local\` + product.BundleID() + ".Daemon.Stop." + hex.EncodeToString(sum[:8])
}

func daemonLock(dataDir string) string { return filepath.Join(dataDir, "daemon.lock") }

func startLock(dataDir string) string { return filepath.Join(dataDir, "daemon-start.lock") }

func WritePID(path string) error { return os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0o600) }

func RemovePID(path string) {
	if pid, err := readPID(path); err == nil && pid == uint32(os.Getpid()) {
		_ = os.Remove(path)
	}
}

func readPID(path string) (uint32, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32)
	return uint32(pid), err
}

var daemon daemonOS = winDaemon{}

type daemonOS interface {
	up(lock string) bool
	spawn(dataDir string) error
	ask(lock string) bool
	end(pid uint32) error
}

func isDaemonRunning(string) (bool, error) {
	data, err := daemonData()
	if err != nil {
		return false, err
	}
	return daemon.up(daemonLock(data)), nil
}

var daemonWait = 15 * time.Second

func waitUp(lock string, up bool) bool {
	for deadline := time.Now().Add(daemonWait); ; {
		if daemon.up(lock) == up {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func startDaemon(string) error {
	data, err := daemonData()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	unlock, err := filelock.Lock(startLock(data), true)
	if err != nil {
		return err
	}
	defer unlock()
	lock := daemonLock(data)
	if daemon.up(lock) {
		return nil
	}
	if err := daemon.spawn(data); err != nil {
		return fmt.Errorf("starting the daemon: %w", err)
	}
	if !waitUp(lock, true) {
		return fmt.Errorf("the daemon didn't start: see %s", DaemonLog(data))
	}
	return nil
}

func stopDaemon(string) error {
	data, err := daemonData()
	if err != nil {
		return err
	}
	lock := daemonLock(data)
	if daemon.ask(lock) && waitUp(lock, false) || !daemon.up(lock) {
		return nil
	}
	pid, err := readPID(DaemonPIDFile(data))
	if err != nil {
		return fmt.Errorf("the daemon didn't stop, and its PID can't be read: %w", err)
	}
	if err := daemon.end(pid); err != nil {
		return fmt.Errorf("ending the daemon (PID %d): %w", pid, err)
	}
	return nil
}

type winDaemon struct{}

func (winDaemon) up(lock string) bool { return winproc.EventExists(StopEventName(lock)) }

func (winDaemon) spawn(data string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	log, err := os.OpenFile(DaemonLog(data), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = log.Close() }()
	cmd := exec.Command(exe, "daemon")
	cmd.Stdout, cmd.Stderr = log, log
	return winproc.StartDetached(cmd)
}

func (winDaemon) ask(lock string) bool {
	name, err := windows.UTF16PtrFromString(StopEventName(lock))
	if err != nil {
		return false
	}
	ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(ev) }()
	return windows.SetEvent(ev) == nil
}

func (winDaemon) end(pid uint32) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	image := winproc.ImagePath(pid)
	if !strings.HasPrefix(strings.ToLower(filepath.Base(image)), strings.ToLower(filepath.Base(exe))) {
		return fmt.Errorf("process %d isn't the daemon (%s)", pid, image)
	}
	since, _ := winproc.Created(pid)
	if err := winproc.Terminate(pid); err != nil {
		return err
	}
	winproc.EndDescendants(pid, since, time.Time{})
	return nil
}

func stopFrontends(_, dir string, spare []int) (bool, error) {
	stopped := false
	for i, name := range frontendExecutables {
		for _, pid := range winproc.Running(filepath.Join(dir, name)) {
			if spared(int(pid), spare) {
				continue
			}
			if err := winproc.Terminate(pid); err == nil && i == 0 {
				stopped = true
			}
		}
	}
	return stopped, nil
}
