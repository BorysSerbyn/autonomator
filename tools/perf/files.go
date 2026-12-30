package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	filesDropped   = 150
	droppedName    = "dropped-"
	droppedThing   = "automation:" + droppedName
	filesSampling  = 100 * time.Millisecond
	filesStep      = remoteRunEvery
	filesEditEvery = filesStep / 4
	filesEdits     = int(filesStep / filesEditEvery)
	editedAlone    = "Edited alone"
)

type step struct {
	name    string
	do      func(*daemon) error
	changes int
	missed  func(*daemon) (int, error)
}

var (
	editAFile = step{"file edited", func(d *daemon) error { return d.edit(editedAlone, filesEdits, filesEditEvery) }, 1, (*daemon).missesTheEdit}
	dropFiles = step{"files dropped", (*daemon).dropFiles, filesDropped, func(d *daemon) (int, error) {
		return filesDropped - d.frontend.shows(droppedThing), nil
	}}
	takeFolder = step{"folder gone", (*daemon).takeFolderAway, filesDropped, func(d *daemon) (int, error) {
		return d.frontend.shows(droppedThing), nil
	}}
	bringFolder = step{"folder back", (*daemon).bringFolderBack, filesDropped, dropFiles.missed}
	addToConfig = step{"config added to", func(d *daemon) error { return d.configure(append(remotes, addedLater), append(plugins, addedLater)) }, 2, func(d *daemon) (int, error) {
		shown, err := d.addedShown()
		return 2 - shown, err
	}}
	putConfigBack = step{"config put back", func(d *daemon) error { return d.configure(remotes, plugins) }, 2, (*daemon).addedShown}
)

func (m *measurement) changeFiles(steps []step) error {
	fmt.Printf("Load measured; now files changing, in %d steps of %s\n", len(steps), filesStep)
	m.ticker.Reset(filesSampling)
	for _, s := range steps {
		if err := m.part(s.name, filesStep, s.do); err != nil {
			return err
		}
		if err := each(m.daemons, func(d *daemon) (err error) {
			d.now().missed, err = s.missed(d)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

func changesMissed(steps []step) figure {
	changes := 0
	for _, s := range steps {
		changes += s.changes
	}
	return figure{"file changes missed", fmt.Sprintf("of %d", changes), margin{}, func(d *daemon) float64 {
		missed := 0
		for _, p := range d.parts {
			missed += p.missed
		}
		return float64(missed)
	}}
}

func (d *daemon) edit(says string, times int, every time.Duration) error {
	prompt := filepath.Join(d.prompts(), routine(0)+".prompt")
	written, err := os.ReadFile(prompt)
	for edit := 1; err == nil && edit <= times; edit++ {
		err = os.WriteFile(prompt, fmt.Appendf(written, "%s, %d.\n", says, edit), 0o644)
		time.Sleep(every)
	}
	return err
}

func (d *daemon) missesTheEdit() (int, error) {
	held, err := d.ask("automations", "show", routine(0), "--json")
	return 1 - bytes.Count(held, fmt.Appendf(nil, "%s, %d.", editedAlone, filesEdits)), err
}

func (d *daemon) addedShown() (int, error) {
	listed, err := d.ask("plugins", "list", "--json")
	return min(1, bytes.Count(listed, fmt.Appendf(nil, "%q", addedLater))) + min(1, d.frontend.shows("remote:"+addedLater+`"`)), err
}

func (d *daemon) dropFiles() error {
	for i := range filesDropped {
		prompt := "---\n" + d.lists + "autonomator.schedule: \"0 9 1 1 *\"\n---\nGo.\n"
		if err := os.WriteFile(filepath.Join(d.prompts(), fmt.Sprintf("%s%d.prompt", droppedName, i+1)), []byte(prompt), 0o644); err != nil {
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
