package api

import "github.com/BorysSerbyn/autonomator/core/internal/settings"

var onThisOS = []KnownAPI{{
	Name:  "Apple Intelligence on this Mac, through apfel",
	App:   "apfel",
	URL:   settings.OllamaURL,
	Model: "apple-foundationmodel",
	Start: [][]string{{"brew", "install", "apfel"}, {"brew", "services", "start", "apfel"}},
	About: "apfel is a third-party server for the model built into macOS 26 and later (experimental, untested). " +
		"Apple Intelligence must be on in System Settings: `apfel --model-info` says whether it is. " +
		"The model is small, and holds 4096 or 8192 tokens in all, so it suits short prompts with few tools. " +
		"apfel uses Ollama's port, so only one of them can run.",
}}
