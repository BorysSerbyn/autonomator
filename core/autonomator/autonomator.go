package autonomator

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/cli"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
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
	Plugins        []pluginapi.Plugin
}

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
	return cli.Main(app.Plugins)
}

func (a App) apply() {
	product.Name, product.Command, product.Folder = a.Name, a.Command, a.Folder
	product.BundlePrefix = a.BundlePrefix
	product.ReleaseRepo, product.PublicReleases, product.TeamID = a.ReleaseRepo, a.PublicReleases, a.TeamID
	product.BugReports = a.BugReports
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
		if !config.ValidName(v) {
			errs = append(errs, fmt.Errorf("%s %q: use lowercase letters, digits and dashes", field, v))
		}
	}
	if a.BundlePrefix == "" && bundlePrefix == "" {
		errs = append(errs, errors.New("no BundlePrefix"))
	}
	if owner, name, ok := strings.Cut(a.ReleaseRepo, "/"); !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		errs = append(errs, fmt.Errorf("ReleaseRepo %q: expected owner/name", a.ReleaseRepo))
	}
	if owner, name, ok := strings.Cut(a.BugReports, "/"); a.BugReports != "" && (!ok || owner == "" || name == "" || strings.Contains(name, "/")) {
		errs = append(errs, fmt.Errorf("BugReports %q: expected owner/name", a.BugReports))
	}
	if err := config.ValidatePlugins(a.Plugins); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func CheckTemplates(dir string) error { return templates.Check(dir) }
