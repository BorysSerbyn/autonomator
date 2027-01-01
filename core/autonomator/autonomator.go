package autonomator

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/icons"
	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"github.com/BorysSerbyn/autonomator/core/internal/cli"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type App struct {
	Name           string
	Command        string
	Folder         string
	BundlePrefix   string
	ReleaseRepo    string
	PublicReleases bool
	BugReports     string
	TeamID         string
	Pages          []Page
	Landing        string
}

type Page = product.Page

var (
	version      string
	sourceDir    string
	templatesDir string
	releaseAPI   string
	releaseWeb   string
	bundlePrefix string
)

func Main(app App) error {
	if os.Getenv(engine.PermissionsProbeEnv) != "" {
		return engine.PrintPermissionsProbe(os.Stdout)
	}
	if err := app.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, "Error: this build's App:", err)
		return err
	}
	app.apply()
	return cli.Main()
}

func (a App) apply() {
	product.Name, product.Command, product.Folder = a.Name, a.Command, a.Folder
	product.BundlePrefix = a.BundlePrefix
	product.ReleaseRepo, product.PublicReleases, product.TeamID = a.ReleaseRepo, a.PublicReleases, a.TeamID
	product.BugReports = a.BugReports
	product.Pages, product.Landing = a.Pages, a.Landing
	for dst, v := range map[*string]string{
		&product.BundlePrefix: bundlePrefix, &product.Version: version, &product.SourceDir: sourceDir,
		&product.TemplatesDir: templatesDir, &product.ReleaseAPI: releaseAPI, &product.ReleaseWeb: releaseWeb,
	} {
		if v != "" {
			*dst = v
		}
	}
}

func (a App) Validate() error {
	var errs []error
	if strings.TrimSpace(a.Name) == "" {
		errs = append(errs, errors.New("no Name"))
	}
	for field, v := range map[string]string{"Command": a.Command, "Folder": a.Folder} {
		if !names.Valid(v) {
			errs = append(errs, fmt.Errorf("%s %q: use lowercase letters, digits and dashes", field, v))
		}
	}
	if a.BundlePrefix == "" && bundlePrefix == "" {
		errs = append(errs, errors.New("no BundlePrefix"))
	}
	if owner, name, ok := strings.Cut(a.ReleaseRepo, "/"); a.ReleaseRepo != "" && (!ok || owner == "" || name == "" || strings.Contains(name, "/")) {
		errs = append(errs, fmt.Errorf("ReleaseRepo %q: expected owner/name", a.ReleaseRepo))
	}
	if owner, name, ok := strings.Cut(a.BugReports, "/"); a.BugReports != "" && (!ok || owner == "" || name == "" || strings.Contains(name, "/")) {
		errs = append(errs, fmt.Errorf("BugReports %q: expected owner/name", a.BugReports))
	}
	return errors.Join(append(errs, a.validatePages()...)...)
}

func (a App) validatePages() (errs []error) {
	var listed, works, copied []string
	for _, p := range a.Pages {
		works = append(works, p.Templates...)
	}
	for _, p := range a.Pages {
		switch {
		case !names.Valid(p.ID):
			errs = append(errs, fmt.Errorf("page %q: use lowercase letters, digits and dashes for its ID", p.ID))
		case slices.Contains(listed, p.ID):
			errs = append(errs, fmt.Errorf("page %q: there's already one with that ID", p.ID))
		}
		if strings.TrimSpace(p.Title) == "" {
			errs = append(errs, fmt.Errorf("page %q: no Title", p.ID))
		}
		if !slices.Contains(icons.Names, p.Icon) {
			errs = append(errs, fmt.Errorf("page %q: Icon %q isn't one of %s", p.ID, p.Icon, strings.Join(icons.Names, ", ")))
		}
		if len(p.Copies) > 0 && !p.Optional() {
			errs = append(errs, fmt.Errorf("page %q: it has Copies, which go when it's uninstalled, and no Templates, so it never is", p.ID))
		}
		for _, id := range p.Copies {
			if slices.Contains(works, id) || slices.Contains(copied, id) {
				errs = append(errs, fmt.Errorf("page %q: a page already has the template %s, and one in Copies is that page's alone", p.ID, id))
			}
			copied = append(copied, id)
		}
		listed = append(listed, p.ID)
	}
	if a.Landing != "" && !slices.Contains(listed, a.Landing) {
		errs = append(errs, fmt.Errorf("no page %q to land on: Landing is one of Pages", a.Landing))
	}
	return errs
}

func (a App) CheckPages(templates string) error { return engine.CheckPages(a.Pages, templates) }

func CheckTemplates(dir string) error { return engine.CheckTemplates(dir) }
