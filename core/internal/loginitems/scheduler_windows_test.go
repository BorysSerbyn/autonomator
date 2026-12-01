package loginitems

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

// fakeScheduler stands in for the daemon: tests never start one or end a
// process. spawn brings it up after a moment, as a daemon takes a while.
type fakeScheduler struct {
	mu             sync.Mutex
	running, stops bool // stops: asking stops it
	spawned, ended int
	endedPID       uint32
}

func (f *fakeScheduler) up(string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

func (f *fakeScheduler) spawn(string) error {
	f.mu.Lock()
	f.spawned++
	f.mu.Unlock()
	go func() {
		time.Sleep(200 * time.Millisecond)
		f.mu.Lock()
		f.running = true
		f.mu.Unlock()
	}()
	return nil
}

func (f *fakeScheduler) ask(string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.running {
		return false
	}
	if f.stops {
		f.running = false
	}
	return true
}

func (f *fakeScheduler) end(pid uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ended++
	f.endedPID = pid
	f.running = false
	return nil
}

func (f *fakeScheduler) set(running, stops bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running, f.stops = running, stops
}

func fakeSchedulerFor(t *testing.T) (*fakeScheduler, string) {
	t.Helper()
	t.Setenv("APPDATA", t.TempDir())
	data, err := schedulerData()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	f := &fakeScheduler{stops: true}
	old, oldWait := scheduler, schedulerWait
	scheduler, schedulerWait = f, 2*time.Second
	t.Cleanup(func() { scheduler, schedulerWait = old, oldWait })
	return f, data
}

// At login the scheduler's and the tray's Run values both start the
// scheduler: one daemon starts.
func TestSchedulerStartsOnce(t *testing.T) {
	f, _ := fakeSchedulerFor(t)
	labels := Labels()
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := Start(labels)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if f.spawned != 1 {
		t.Fatalf("%d daemons started", f.spawned)
	}
	if _, err := Start(labels); err != nil || f.spawned != 1 {
		t.Fatalf("starting a running scheduler: %v, %d started", err, f.spawned)
	}
}

// A daemon that stops when asked is never ended; one that doesn't is ended
// by its PID.
func TestSchedulerStop(t *testing.T) {
	f, data := fakeSchedulerFor(t)
	f.set(true, true)
	if err := stopScheduler(""); err != nil || f.ended != 0 || f.up("") {
		t.Fatalf("asked: %v, ended %d", err, f.ended)
	}
	f.set(true, false)
	if err := os.WriteFile(SchedulerPIDFile(data), []byte("4242\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := stopScheduler(""); err != nil || f.ended != 1 || f.endedPID != 4242 {
		t.Fatalf("not stopping: %v, ended %d (PID %d)", err, f.ended, f.endedPID)
	}
	f.set(true, false)
	_ = os.Remove(SchedulerPIDFile(data))
	if err := stopScheduler(""); err == nil {
		t.Fatal("no PID file, no error")
	}
}

// A daemon removes the PID file only when it's its own, never the one of
// the daemon that runs.
func TestRemovePID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scheduler.pid")
	_ = os.WriteFile(path, []byte(strconv.Itoa(os.Getpid()+4)), 0o600)
	RemovePID(path)
	if _, err := os.Stat(path); err != nil {
		t.Fatal("another daemon's PID file was removed")
	}
	if err := WritePID(path); err != nil {
		t.Fatal(err)
	}
	RemovePID(path)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("its own PID file was left")
	}
}
