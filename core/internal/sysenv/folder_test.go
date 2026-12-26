package sysenv

import (
	"context"
	"io/fs"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestAFolderThatNeverAnswersIsLookedAtOnce(t *testing.T) {
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var looks atomic.Int64
		mounted := make(chan struct{})
		stat = func(path string) (fs.FileInfo, error) {
			looks.Add(1)
			<-mounted
			return os.Stat(path)
		}
		defer func() { stat = os.Stat }()
		for range 3 {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			if is, err := IsFolder(ctx, folder); err == nil {
				t.Errorf("it gave no answer, and yet: %v", is)
			}
			cancel()
		}
		if n := looks.Load(); n != 1 {
			t.Errorf("%d looks wait on it", n)
		}
		close(mounted)
		synctest.Wait()
		if is, err := IsFolder(t.Context(), folder); err != nil || !is || looks.Load() != 2 {
			t.Errorf("once it answers: %v %v after %d looks", is, err, looks.Load())
		}
	})
}
