package appwindow

import (
	"context"
	"encoding/json"

	"fyne.io/fyne/v2"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/shell"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/ui"
)

type Page func(whileShown context.Context, core Core) fyne.CanvasObject

type Core struct{ cli cli.CLI }

func (c Core) Ask(args ...string) ([]byte, error) { return c.cli.Ask(args...) }

func (c Core) Follow(ctx context.Context, onLine func(line []byte, err error), args ...string) {
	ui.Following(c.cli)(ctx, func(line []byte) {
		if line == nil {
			onLine(nil, &cli.Failure{Message: "couldn't start " + c.cli.Command})
			return
		}
		_, err := cli.Parse[json.RawMessage](line)
		onLine(line, err)
	}, args...)
}

func drawnWith(c cli.CLI, pages map[string]Page) shell.DrawnPages {
	drawn := shell.DrawnPages{}
	for id, page := range pages {
		drawn[id] = func(whileShown context.Context) fyne.CanvasObject { return page(whileShown, Core{c}) }
	}
	return drawn
}
