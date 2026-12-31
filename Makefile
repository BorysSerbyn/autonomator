.DEFAULT_GOAL := help
SHELL := /bin/bash

INSTALL_SH    ?= $(CURDIR)/install.sh
INSTALL_PS1   ?= $(dir $(INSTALL_SH))install.ps1
GO_DIR        ?= $(CURDIR)/core
MAIN          ?= ./cmd/autono
TEMPLATES     ?= $(CURDIR)/templates
LOGO          ?= $(CURDIR)/autonomator-ui/Resources/Logo
TRAY_DIR      ?= $(CURDIR)/autonomator-tray
WINDOW_DIR    ?= $(TRAY_DIR)/windows
BUNDLE_PREFIX ?= dev
BIN_DIR       ?= $(HOME)/.local/bin
SOURCE_DIR    ?= $(CURDIR)
SIGN_FLAGS    ?=
LINUX_WINDOWS ?= docker
WINDOWS_APP   ?= docker
RELEASE_API   ?=
RELEASE_WEB   ?=
BUILD         ?= $(CURDIR)/build
TIMINGS       ?=
RACE          ?= -race
export GORACE ?= atexit_sleep_ms=0
ifeq ($(origin VERSION),undefined)
VERSION       := $(shell scripts/version.sh)
endif

install_var = $(shell sed -n 's/^$(1)=//p' "$(INSTALL_SH)" | tr -d '"')
APP_NAME  := $(call install_var,NAME)
CLI       := $(call install_var,COMMAND)
FOLDER    := $(call install_var,FOLDER)

BUNDLE_ID := $(BUNDLE_PREFIX).$(CLI)
UI_LABEL  := $(BUNDLE_ID).ui
DAEMON_LABEL := $(BUNDLE_ID).daemon
RETIRED_DAEMON_LABEL := $(BUNDLE_ID).scheduler
LINUX_UI_LABEL := $(CLI)-tray.desktop
LINUX_DAEMON_LABEL := $(CLI)-daemon.service
CORE_BIN  := $(BUILD)/$(CLI)
DIST      := $(BUILD)/dist
AUTONOMATOR := github.com/BorysSerbyn/autonomator/core/autonomator
COMMON_LDFLAGS := -s -w -X "$(AUTONOMATOR).version=$(VERSION)" -X "$(AUTONOMATOR).sourceDir=$(SOURCE_DIR)" \
             -X "$(AUTONOMATOR).bundlePrefix=$(BUNDLE_PREFIX)" -X "$(AUTONOMATOR).releaseAPI=$(RELEASE_API)" \
             -X "$(AUTONOMATOR).releaseWeb=$(RELEASE_WEB)"
LINUX_LDFLAGS := $(COMMON_LDFLAGS) -X "$(AUTONOMATOR).templatesDir=../share/$(FOLDER)/templates"

define LINUX_INSTALL_ENV
OS=linux
NAME="$(APP_NAME)"
COMMAND=$(CLI)
FOLDER=$(FOLDER)
VERSION=$(VERSION)
BUNDLE_ID=$(BUNDLE_ID)
UI_LABEL=$(LINUX_UI_LABEL)
DAEMON_LABEL=$(LINUX_DAEMON_LABEL)
RETIRED_DAEMON_LABEL=$(CLI)-scheduler.service
KEYCHAIN_SERVICE=$(BUNDLE_ID)
endef
define WINDOWS_INSTALL_ENV
OS=windows
NAME="$(APP_NAME)"
COMMAND=$(CLI)
FOLDER=$(FOLDER)
VERSION=$(VERSION)
BUNDLE_ID=$(BUNDLE_ID)
UI_LABEL=$(CLI)-tray
DAEMON_LABEL=$(CLI)-daemon
RETIRED_DAEMON_LABEL=$(CLI)-scheduler
URL_SCHEME=$(CLI)-tray
KEYCHAIN_SERVICE=$(BUNDLE_ID)
endef
export LINUX_INSTALL_ENV WINDOWS_INSTALL_ENV

TIMED = TIMINGS="$(TIMINGS)" "$(CURDIR)/scripts/timed.sh"
HOST_OS   := $(shell uname -s | tr '[:upper:]' '[:lower:]')
OTHER_OSES := $(filter-out $(HOST_OS),darwin linux windows)
CI_JOBS   ?= $(shell getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4)
ifeq ($(origin GOTOOLCHAIN)$(shell go env GOTOOLCHAIN 2>/dev/null),undefinedlocal)
export GOTOOLCHAIN := auto
endif

.PHONY: contracts coupling writes in-container perf perf-reads help package-example package-linux package-relay package-windows test test-core test-tray test-windows test-relay lint fmt uninstall release release-in-vm publish-macos ci version clean

help: ## Show targets
	@grep -hE '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-16s %s\n", $$1, $$2}'

version: ## Print the build version
	@echo $(VERSION)

package-linux: ## Release artifact for Linux (build/dist), for LINUX_ARCH=amd64|arm64: the core, the tray, the windows app (Docker or Podman), templates, installer
	@mkdir -p "$(BUILD)/linux-$(LINUX_ARCH)"
	cd "$(GO_DIR)" && CGO_ENABLED=0 GOOS=linux GOARCH=$(LINUX_ARCH) go build -trimpath -ldflags '$(LINUX_LDFLAGS)' \
	  -o "$(BUILD)/linux-$(LINUX_ARCH)/$(CLI)" $(MAIN)
	cd "$(TRAY_DIR)" && CGO_ENABLED=0 GOOS=linux GOARCH=$(LINUX_ARCH) go build -trimpath -ldflags '-s -w' \
	  -o "$(BUILD)/linux-$(LINUX_ARCH)/autonomator-tray" .
	rm -rf "$(BUILD)/linux-$(LINUX_ARCH)/tray" "$(BUILD)/linux-$(LINUX_ARCH)/autonomator-windows"
	cd "$(TRAY_DIR)" && go run ./cmd/trayicons "$(LOGO)" "$(BUILD)/linux-$(LINUX_ARCH)/tray"
	@case "$(LINUX_WINDOWS)" in \
	  docker) $(TIMED) "· windows app, linux $(LINUX_ARCH) (container)" 'scripts/build-linux-windows.sh "$(TRAY_DIR)" $(LINUX_ARCH) "$(BUILD)/linux-$(LINUX_ARCH)/autonomator-windows" "$(WINDOW_DIR)"' ;; \
	  native) GOOS=linux GOARCH=$(LINUX_ARCH) scripts/build-window.sh "$(TRAY_DIR)" "$(WINDOW_DIR)" \
	    "$(BUILD)/linux-$(LINUX_ARCH)/autonomator-windows" -ldflags '-s -w' ;; \
	  *) echo "package-linux: LINUX_WINDOWS is docker or native, not $(LINUX_WINDOWS)"; exit 1 ;; \
	esac
	@printf '%s\n' "$$LINUX_INSTALL_ENV" > "$(BUILD)/linux-$(LINUX_ARCH)/install.env"
	TEMPLATES="$(TEMPLATES)" scripts/package.sh linux "$(BUILD)/linux-$(LINUX_ARCH)/$(CLI)" "$(DIST)" $(LINUX_ARCH) \
	  "$(BUILD)/linux-$(LINUX_ARCH)/install.env" "$(BUILD)/linux-$(LINUX_ARCH)/autonomator-tray" "$(BUILD)/linux-$(LINUX_ARCH)/tray" \
	  "$(BUILD)/linux-$(LINUX_ARCH)/autonomator-windows"

release-in-vm: ## Release HEAD from Linux (PART=major|minor|patch): my macOS VM checks it and builds its macOS app, then publish-macos. See scripts/release-in-vm.sh
	@scripts/release-in-vm.sh $(PART)

publish-macos: ## Have the Release workflow publish the release tagged at HEAD, with its macOS app built elsewhere (MACOS_ZIP): see scripts/publish.sh
	@[ -f "$(MACOS_ZIP)" ] || { echo "publish-macos: set MACOS_ZIP to the release's macOS app"; exit 1; }
	MACOS_ZIP="$(MACOS_ZIP)" scripts/publish.sh

package-relay: ## The relay's release artifact (build/dist), for LINUX_ARCH=amd64|arm64: autono-relay and its examples
	cd relay && CGO_ENABLED=0 GOOS=linux GOARCH=$(LINUX_ARCH) go build -trimpath -ldflags '-s -w -X main.version=$(VERSION)' \
	  -o "$(BUILD)/relay-linux-$(LINUX_ARCH)/autono-relay" ./cmd/autono-relay
	scripts/package.sh relay "$(BUILD)/relay-linux-$(LINUX_ARCH)/autono-relay" "$(DIST)" "$(VERSION)" $(LINUX_ARCH)

package-windows: ## Release artifact for Windows amd64 (build/dist; experimental, unsigned): the core, the tray, the windows app (WINDOWS_APP), templates, installer
	@[ -f "$(INSTALL_PS1)" ] || { echo "package-windows: this app has no Windows installer ($(INSTALL_PS1))"; exit 1; }
	@mkdir -p "$(BUILD)/windows-amd64"
	cd "$(GO_DIR)" && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags '$(LINUX_LDFLAGS)' \
	  -o "$(BUILD)/windows-amd64/$(CLI).exe" $(MAIN)
	cd "$(GO_DIR)" && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags '-s -w -H windowsgui' \
	  -o "$(BUILD)/windows-amd64/autonomator-start.exe" github.com/BorysSerbyn/autonomator/core/cmd/autonomator-start
	cd "$(TRAY_DIR)" && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags '-s -w -H windowsgui' \
	  -o "$(BUILD)/windows-amd64/autonomator-tray.exe" .
	rm -rf "$(BUILD)/windows-amd64/tray"
	cd "$(TRAY_DIR)" && go run ./cmd/trayicons "$(LOGO)" "$(BUILD)/windows-amd64/tray"
	rm -f "$(BUILD)/windows-amd64/autonomator-windows.exe"
	@case "$(WINDOWS_APP)" in \
	  docker) $(TIMED) "· windows app, windows amd64 (container)" 'scripts/build-linux-windows.sh "$(TRAY_DIR)" windows-amd64 "$(BUILD)/windows-amd64/autonomator-windows.exe" "$(WINDOW_DIR)"' ;; \
	  *) [ -f "$(WINDOWS_APP)" ] || { echo "package-windows: WINDOWS_APP is docker or a built autonomator-windows.exe, not $(WINDOWS_APP)"; exit 1; }; \
	     cp "$(WINDOWS_APP)" "$(BUILD)/windows-amd64/autonomator-windows.exe" ;; \
	esac
	@printf '%s\n' "$$WINDOWS_INSTALL_ENV" > "$(BUILD)/windows-amd64/install.env"
	TEMPLATES="$(TEMPLATES)" scripts/package.sh windows "$(BUILD)/windows-amd64/$(CLI).exe" "$(DIST)" \
	  "$(BUILD)/windows-amd64/install.env" "$(BUILD)/windows-amd64/autonomator-start.exe" \
	  "$(BUILD)/windows-amd64/autonomator-tray.exe" "$(BUILD)/windows-amd64/tray" \
	  "$(BUILD)/windows-amd64/autonomator-windows.exe"

package-example: ## This machine's artifact of examples/pages, an app with pages of its own (build/example/dist)
	$(MAKE) --no-print-directory package BUILD="$(BUILD)/example" INSTALL_SH="$(CURDIR)/examples/pages/app.env" \
	  GO_DIR="$(CURDIR)/examples/pages/app" MAIN=. TEMPLATES="$(CURDIR)/examples/pages/templates" \
	  WINDOW_DIR="$(CURDIR)/examples/pages/window" UI_DIR="$(CURDIR)/examples/pages/ui" UI_PROGRAM=PagesUI

contracts: ## Regenerate contracts/ (CLI reference, output schemas, settings schema) from code
	cd core && go run ./cmd/gencontracts ../contracts

coupling: ## Check the engine's and the CLI's concepts (concepts.txt in each): no cycles between them, every file in exactly one
	cd tools/coupling && go run . ../../core ./internal/engine ../../core/internal/engine/concepts.txt ./internal/cli ../../core/internal/cli/concepts.txt

writes: ## Check that nothing but the writer writes a node in the engine (writers.txt names what else may, and why), that an action changes nothing itself, that every hook is a flow, that an element's change is only of its own thing, and that a judgement reads only its own node (judgements.txt names what else is read, and why), and that nothing is remembered beside the graph (besidethegraph.txt names what is, and why)
	cd tools/writes && go run . ../../core ./internal/engine ../../core/internal/engine/writers.txt ../../core/internal/engine/judgements.txt ../../core/internal/engine/besidethegraph.txt

test: test-core test-tray test-windows test-relay ## Run all tests (RACE= for the Go ones without the race detector)

test-core:
	cd core && go test $(RACE) ./...

test-tray:
	cd autonomator-tray && go test $(RACE) ./...

test-windows:
	cd autonomator-tray/windows && go test $(RACE) ./...

test-relay:
	cd relay && go test $(RACE) ./...

lint: ## Lint Go, and Swift on macOS (the tray as built for Linux and Windows, too; the windows app as built here, with cgo; the perf harness)
	cd core && golangci-lint run
	$(MAKE) --no-print-directory writes
	cd autonomator-tray && golangci-lint run && GOOS=linux golangci-lint run && GOOS=windows golangci-lint run
	cd autonomator-tray/windows && golangci-lint run
	cd relay && golangci-lint run
	cd tools/perf && GOOS=linux golangci-lint run --config ../../core/.golangci.yml

fmt: ## Format Go, and Swift on macOS
	cd core && "$$(go env GOROOT)/bin/gofmt" -w .
	cd autonomator-tray && "$$(go env GOROOT)/bin/gofmt" -w .
	cd relay && "$$(go env GOROOT)/bin/gofmt" -w .
	cd tools/perf && "$$(go env GOROOT)/bin/gofmt" -w .

uninstall: ## Remove the app, CLI link and login items; PURGE=1 also removes config, data, routines folder, logs and secrets
	"$(BIN_DIR)/$(CLI)" uninstall --yes $(if $(PURGE),--purge)

release: ## Tag a release: make release PART=major|minor|patch
	scripts/release.sh $(PART)

CI_STEPS := ci-test-core ci-test-tray ci-test-windows ci-test-relay ci-lint ci-coupling ci-cross-core ci-cross-tray ci-relay-package \
  ci-shellcheck ci-test-install-app ci-test-build-linux-windows ci-package-linux ci-package-example
.PHONY: $(CI_STEPS)

ci: export TIMINGS = $(BUILD)/timings.tsv
ci: ## The checks CI runs, here: tests, lint, the other OSes' builds, shellcheck, the Linux package (Docker or Podman, for the windows app), and this machine's artifact's install test; in parallel, each step timed
	@mkdir -p "$(BUILD)" && : > "$(TIMINGS)" && rm -rf "$(BUILD)/ci"
	@$(TIMED) "· make ci (wall time: the steps run in parallel)" 'TIMED_HOLD=1 $(MAKE) --no-print-directory -j$(CI_JOBS) $(CI_STEPS)'; \
	  status=$$?; scripts/timed.sh --summary "$(TIMINGS)"; exit $$status

ci-test-core:
	@$(TIMED) "test: core" '$(MAKE) test-core'
ci-test-tray:
	@$(TIMED) "test: tray" '$(MAKE) test-tray'
ci-test-windows:
	@$(TIMED) "test: windows app" '$(MAKE) test-windows'
ci-test-relay:
	@$(TIMED) "test: relay" '$(MAKE) test-relay'
ci-lint:
	@$(TIMED) "lint" '$(MAKE) lint'
ci-coupling:
	@$(TIMED) "coupling (reports, never fails)" '$(MAKE) --no-print-directory coupling'
ci-cross-core:
	@$(TIMED) "vet as built for the other OSes: core ($(OTHER_OSES))" 'cd core && for os in $(OTHER_OSES); do CGO_ENABLED=0 GOOS=$$os go vet ./... || exit 1; done'
ci-cross-tray:
	@$(TIMED) "cross-compile: tray (linux amd64, arm64; windows amd64)" 'cd autonomator-tray && for arch in amd64 arm64; do CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build ./... || exit 1; done && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...'
ci-relay-package:
	@$(TIMED) "package and install test: relay (linux amd64, arm64)" 'for arch in amd64 arm64; do $(MAKE) package-relay LINUX_ARCH=$$arch DIST="$(BUILD)/ci/relay" >/dev/null || exit 1; done && \
	  scripts/test-install.sh --relay "$(BUILD)"/ci/relay/autono-relay-*-linux-$(LINUX_ARCH).tar.gz'
ci-shellcheck:
	@$(TIMED) "shellcheck" 'if command -v shellcheck >/dev/null; then shellcheck install.sh scripts/*.sh scripts/host/*.sh examples/dead-man-switch/dead-man-switch examples/health-check/health-check; \
	  else echo "shellcheck skipped: not installed (make deps)"; fi'
ci-test-install-app:
	@$(TIMED) "test: install-app.sh" 'scripts/test-install-app.sh'
ci-test-build-linux-windows:
	@$(TIMED) "test: build-linux-windows.sh" 'scripts/test-build-linux-windows.sh'
ci-package-example:
	@$(TIMED) "package: the example app with pages of its own" '$(MAKE) package-example SIGN_IDENTITY=- BUNDLE_PREFIX=ci.test'
ci-package-linux:
	@$(TIMED) "package: linux $(LINUX_ARCH)" '$(MAKE) package-linux BUNDLE_PREFIX=ci.test DIST="$(BUILD)/ci"'
	@tar -tzf "$(BUILD)"/ci/*-linux-$(LINUX_ARCH).tar.gz | grep -Eq '^[^/]+/bin/autonomator-tray$$' && \
	  tar -tzf "$(BUILD)"/ci/*-linux-$(LINUX_ARCH).tar.gz | grep -Eq '^[^/]+/bin/autonomator-windows$$' && \
	  tar -tzf "$(BUILD)"/ci/*-linux-$(LINUX_ARCH).tar.gz | grep -Eq '^[^/]+/share/[^/]+/tray/status-green-dim\.png$$' || \
	  { echo "the Linux package lacks the tray, the windows app or the tray's icons"; exit 1; }

RUN ?= make ci
in-container: ## Run RUN (make ci, unless it says something else) in a container that has this checkout and nothing else of this computer (scripts/in-container.sh takes any command, and opens a shell without one)
	scripts/in-container.sh $(RUN)

perf: ## Whether the daemon got more expensive to run (CPU, memory and disk: starting, idle, under load and as files change): CANDIDATE (this checkout) against BASE (where it left origin/main), in a container; what each used over time goes to build/perf
	@BASE="$(BASE)" CANDIDATE="$(CANDIDATE)" scripts/perf.sh cost

perf-reads: ## Whether reads got slower to answer (the status in full, the graph, the control loops, the automations list: at rest, under load, as files are dropped in and with them there): CANDIDATE against BASE, in a container
	@BASE="$(BASE)" CANDIDATE="$(CANDIDATE)" scripts/perf.sh reads

clean: ## Remove build output
	rm -rf "$(BUILD)"

HOST_MK := $(CURDIR)/scripts/host/$(HOST_OS).mk
$(if $(wildcard $(HOST_MK)),,$(error no host layer for $(shell uname -s): developing is supported on macOS and Linux (scripts/host/)))
include $(HOST_MK)
