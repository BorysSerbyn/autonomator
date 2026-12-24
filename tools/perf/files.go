package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	filesDropped   = 150
	droppedPrefix  = "dropped-"
	filesSampling  = 100 * time.Millisecond
	filesStep      = remoteRunEvery
	filesEditEvery = filesStep / 4
)

const (
	editingAFile  = "file edited"
	droppingFiles = "files dropped"
	folderGone    = "folder gone"
	folderBack    = "folder back"
	configAddedTo = "config added to"
	configPutBack = "config put back"
)

func (t *timeline) filesMissed() figure {
	return figure{"files missed", fmt.Sprintf("of %d", 2*filesDropped), margin{}, func(d *daemon) float64 {
		return float64(2*filesDropped - t.window(d, droppingFiles, droppingFiles).last().shown.dropped - t.window(d, folderBack, folderBack).last().shown.dropped)
	}}
}

func (t *timeline) changeFiles() error {
	fmt.Printf("Load measured; now a file edited, %d files dropped, their folder emptied and brought back, and the config edited\n", filesDropped)
	t.ticker.Reset(filesSampling)
	for _, step := range []struct {
		name string
		do   func(*daemon) error
	}{
		{editingAFile, func(d *daemon) error { return d.edit(filesEditEvery, filesStep) }},
		{droppingFiles, (*daemon).dropFiles},
		{folderGone, (*daemon).takeFolderAway},
		{folderBack, (*daemon).bringFolderBack},
		{configAddedTo, func(d *daemon) error { return d.configure(append(remotes, addedLater), append(plugins, addedLater)) }},
		{configPutBack, func(d *daemon) error { return d.configure(remotes, plugins) }},
	} {
		if err := t.part(step.name, filesStep, step.do); err != nil {
			return err
		}
	}
	t.end()
	return nil
}

func (d *daemon) edit(every, length time.Duration) error {
	prompt := filepath.Join(d.prompts(), routine(0)+".prompt")
	written, err := os.ReadFile(prompt)
	for over := time.Now().Add(length); err == nil && time.Now().Before(over); time.Sleep(every) {
		err = os.WriteFile(prompt, fmt.Appendf(written, "Written at %s.\n", time.Now()), 0o644)
	}
	return err
}

func (d *daemon) dropFiles() error {
	for i := range filesDropped {
		prompt := "---\nautonomator.schedule: \"0 9 1 1 *\"\n---\nGo.\n"
		if err := os.WriteFile(filepath.Join(d.prompts(), fmt.Sprintf("%s%d.prompt", droppedPrefix, i+1)), []byte(prompt), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) takeFolderAway() error { return os.Rename(d.prompts(), d.path("unmounted")) }

func (d *daemon) bringFolderBack() error {
	if err := os.RemoveAll(d.prompts()); err != nil {
		return err
	}
	return os.Rename(d.path("unmounted"), d.prompts())
}
