package sysenv

import "os"

func LookForFolder(path string) (isThere <-chan bool) {
	answer := make(chan bool, 1)
	go func() {
		info, err := os.Stat(path)
		answer <- err == nil && info.IsDir()
	}()
	return answer
}
