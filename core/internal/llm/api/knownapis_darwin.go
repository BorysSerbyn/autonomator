package api

import (
	"embed"
	"io/fs"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

//go:embed apfel
var apfel embed.FS

const firstMacOSWithTheModel = 26

func onThisMachine() []KnownAPI {
	version, _ := syscall.Sysctl("kern.osproductversion")
	major, _, _ := strings.Cut(version, ".")
	if n, err := strconv.Atoi(major); err != nil || n < firstMacOSWithTheModel || runtime.GOARCH != "arm64" {
		return nil
	}
	folder, _ := fs.Sub(apfel, "apfel")
	return []KnownAPI{{
		Name:    "Apple Intelligence on this Mac, through apfel",
		Server:  "apfel",
		URL:     settings.OllamaURL,
		Model:   "apple-foundationmodel",
		Context: 4096,
		About: "apfel is a third-party server for the model built into macOS, installed with Homebrew (https://brew.sh). " +
			"It's experimental and untested here. The model is small and holds 4096 or 8192 tokens in all, so it suits " +
			"short prompts with few tools. apfel uses Ollama's port, so only one of them can run.",
		Install: "brew install apfel",
		App:     folder,
	}}
}
