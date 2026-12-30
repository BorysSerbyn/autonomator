package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheDaemonsLogKeepsOnePreviousFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon.log")
	log, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	for _, line := range []string{"one\n", "two\n", "three\n"} {
		if _, err := log.WriteString(line); err != nil {
			t.Fatal(err)
		}
		if !isOver(path, 6) {
			continue
		}
		if err := capLog(path); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := log.WriteString("four\n"); err != nil {
		t.Fatal(err)
	}
	now, _ := os.ReadFile(path)
	before, _ := os.ReadFile(path + ".1")
	if string(now) != "three\nfour\n" || string(before) != "one\ntwo\n" {
		t.Fatalf("now %q, before %q", now, before)
	}
	if tail, err := tailOf(15, path+".1", path); err != nil || tail != "two\nthree\nfour\n" {
		t.Fatalf("tail %q %v", tail, err)
	}
}
