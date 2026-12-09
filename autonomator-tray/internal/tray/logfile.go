package tray

import (
	"log"
	"os"
	"path/filepath"
	"sync"
)

const LogLimit = 1 << 20

type LogFile struct {
	path  string
	limit int64
	mu    sync.Mutex
	f     *os.File
}

func OpenLog(path string, limit int64) (*LogFile, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	l := &LogFile{path: path, limit: limit}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *LogFile) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	l.f = f
	if st, err := f.Stat(); err == nil && st.Size() >= l.limit {
		return l.rotate()
	}
	return nil
}

func (l *LogFile) rotate() error {
	_ = l.f.Close()
	_ = os.Rename(l.path, l.path+".old")
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	l.f = f
	return nil
}

func (l *LogFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if st, err := l.f.Stat(); err == nil && st.Size()+int64(len(p)) > l.limit {
		if err := l.rotate(); err != nil {
			return 0, err
		}
	}
	return l.f.Write(p)
}

func (l *LogFile) File() *os.File {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f
}

var (
	logMu   sync.Mutex
	logFile *LogFile
)

func SetLog(l *LogFile) {
	logMu.Lock()
	logFile = l
	logMu.Unlock()
	log.SetOutput(l)
}

func childStderr() *os.File {
	logMu.Lock()
	defer logMu.Unlock()
	if logFile == nil {
		return nil
	}
	return logFile.File()
}
