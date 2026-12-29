package api

import (
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

const firstMacOSWithTheModel = 26

func onThisMachine() []KnownAPI {
	version, _ := syscall.Sysctl("kern.osproductversion")
	major, _, _ := strings.Cut(version, ".")
	if n, err := strconv.Atoi(major); err != nil || n < firstMacOSWithTheModel || runtime.GOARCH != "arm64" {
		return nil
	}
	return []KnownAPI{{
		Name:       "Apple Intelligence on this Mac, through apfel",
		Connection: "apple",
		Server:     ApfelServer,
		URL:        ApfelURL,
		Model:      appleModel,
		Context:    4096,
		About: "apfel is a third-party server for the model built into macOS, installed with Homebrew (https://brew.sh). " +
			"It's experimental and untested here. The model is small and holds 4096 or 8192 tokens in all, so it suits " +
			"short prompts with few tools.",
		Install: "brew install apfel",
		App:     Apfel(),
	}}
}
