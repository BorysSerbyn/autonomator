package instance

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var ErrHeld = errors.New("the window is open in another process")

type Holder struct {
	Raised <-chan string
	lock   *os.File
	ln     net.Listener
}

func Dir(getenv func(string) string, app string) string {
	if d := getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, app)
	}
	return userDir(app)
}

func Claim(dir, name string) (*Holder, error) { return Ask(dir, name, "raise") }

func Ask(dir, name, ask string) (*Holder, error) {
	h, err := claim(dir, name)
	if errors.Is(err, errBusy) {
		return nil, raise(filepath.Join(dir, name+".sock"), ask)
	}
	return h, err
}

const QuitAsk = "quit"

var Terminate = terminate

func Replace(dir, name string, wait time.Duration) (*Holder, error) {
	h, err := claim(dir, name)
	if !errors.Is(err, errBusy) {
		return h, err
	}
	pid := holderPID(dir, name)
	_ = raise(filepath.Join(dir, name+".sock"), QuitAsk)
	if h, err := waitClaim(dir, name, wait); !errors.Is(err, errBusy) {
		return h, err
	}
	if pid <= 0 || pid == os.Getpid() {
		return nil, fmt.Errorf("the window is open in another process, which didn't quit")
	}
	if err := Terminate(pid); err != nil {
		return nil, fmt.Errorf("the window is open in process %d, which didn't quit and can't be ended: %w", pid, err)
	}
	if h, err := waitClaim(dir, name, wait); !errors.Is(err, errBusy) {
		return h, err
	}
	return nil, fmt.Errorf("the window is open in process %d, which didn't quit", pid)
}

func waitClaim(dir, name string, wait time.Duration) (*Holder, error) {
	deadline := time.Now().Add(wait)
	for {
		h, err := claim(dir, name)
		if !errors.Is(err, errBusy) || time.Now().After(deadline) {
			return h, err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

var errBusy = errors.New("held by another process")

func holderPID(dir, name string) int {
	b, err := os.ReadFile(filepath.Join(dir, name+".lock"))
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

func claim(dir, name string) (*Holder, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, name+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	sock := filepath.Join(dir, name+".sock")
	held, err := tryLock(lock)
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	if !held {
		_ = lock.Close()
		return nil, errBusy
	}
	if err := lock.Truncate(0); err == nil {
		_, _ = lock.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	}
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	raised := make(chan string, 1)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			line, _ := bufio.NewReader(conn).ReadString('\n')
			_ = conn.Close()
			select {
			case raised <- strings.TrimSpace(line):
			default:
			}
		}
	}()
	return &Holder{Raised: raised, lock: lock, ln: ln}, nil
}

func (h *Holder) Release() {
	_ = h.ln.Close()
	_ = h.lock.Close()
}

func raise(sock, ask string) error {
	var err error
	for range 20 {
		var conn net.Conn
		if conn, err = net.DialTimeout("unix", sock, time.Second); err == nil {
			_, err = conn.Write([]byte(ask + "\n"))
			_ = conn.Close()
			if err == nil {
				return ErrHeld
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("the window is open in another process, which didn't answer: %w", err)
}
