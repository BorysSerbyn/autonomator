INSTALL_DIR   ?= $(HOME)/Applications
LINUX_ARCH    ?= amd64
SIGN_IDENTITY ?= $(APP_NAME) Dev
MACOS_ARCH    ?= $(shell uname -m)
APP           := $(INSTALL_DIR)/$(APP_NAME).app
APP_BUILD     := $(BUILD)/$(APP_NAME).app
UI_SCRATCH    := .build-release
UI_BUILD      := swift build -c release --scratch-path $(UI_SCRATCH) --arch $(MACOS_ARCH)
UI_DIR        ?= $(CURDIR)/autonomator-ui
UI_PROGRAM    ?= AutonomatorUI
export AUTONOMATOR_UI := $(CURDIR)/autonomator-ui
UI_BIN         = $(shell cd "$(UI_DIR)" && $(UI_BUILD) --show-bin-path)/$(UI_PROGRAM)
CI_STEPS      += ci-test-ui ci-windows-arm64 ci-package-macos ci-install-macos

define MACOS_INSTALL_ENV
OS=macos
NAME="$(APP_NAME)"
COMMAND=$(CLI)
FOLDER=$(FOLDER)
VERSION=$(VERSION)
BUNDLE_ID=$(BUNDLE_ID)
UI_LABEL=$(UI_LABEL)
DAEMON_LABEL=$(DAEMON_LABEL)
RETIRED_DAEMON_LABEL=$(RETIRED_DAEMON_LABEL)
KEYCHAIN_SERVICE=$(BUNDLE_ID)
endef
export MACOS_INSTALL_ENV

.PHONY: deps build build-core build-ui bundle package install publish check-identity test-ui lint-ui fmt-ui clean-ui ci-test-ui ci-windows-arm64 ci-package-macos ci-install-macos

deps: ## Install dev tools (Brewfile)
	brew bundle --file=Brewfile

build: build-core build-ui ## Build the core and autonomator-ui

build-core:
	@mkdir -p "$(BUILD)"
	cd "$(GO_DIR)" && CGO_ENABLED=1 GOARCH=$(MACOS_ARCH:x86_64=amd64) MACOSX_DEPLOYMENT_TARGET=14.0 CGO_CFLAGS="-O2 -g -mmacosx-version-min=14.0" \
	  go build -trimpath -ldflags '$(COMMON_LDFLAGS) -X "$(AUTONOMATOR).templatesDir=../Resources/templates"' -o "$(CORE_BIN)" $(MAIN)

build-ui:
	@$(TIMED) "· autonomator-ui (swift build)" 'cd "$(UI_DIR)" && $(UI_BUILD)'

bundle: build check-identity ## Assemble and sign the .app
	@printf '%s\n' "$$MACOS_INSTALL_ENV" > "$(BUILD)/install.env"
	SIGN_FLAGS="$(SIGN_FLAGS)" TEMPLATES="$(TEMPLATES)" LOGO="$(LOGO)" \
	  scripts/bundle.sh "$(CORE_BIN)" "$(UI_BIN)" "$(BUILD)" "$(SIGN_IDENTITY)" "$(BUILD)/install.env"

package: bundle ## The release artifact (build/dist): the signed .app, zipped, for MACOS_ARCH=arm64|x86_64 (this machine's)
	scripts/package.sh macos "$(APP_BUILD)" "$(DIST)"

install: bundle ## Build, install and (re)start in place (the installer every install runs)
	INSTALL_DIR="$(INSTALL_DIR)" BIN_DIR="$(BIN_DIR)" "$(APP_BUILD)/Contents/Resources/install-app.sh" install $(INSTALL_ARGS)

publish: ## Build, sign, test and publish the release tagged at HEAD (SIGN_IDENTITY or SIGN_P12): see scripts/publish.sh
	scripts/publish.sh

check-identity:
	@[ "$(SIGN_IDENTITY)" = "-" ] || security find-identity -p codesigning | grep -qF -e "\"$(SIGN_IDENTITY)\"" -e ") $(SIGN_IDENTITY) " || { \
	  echo "Signing identity '$(SIGN_IDENTITY)' not found. Create it (see docs/Guides/Getting started.md) or set SIGN_IDENTITY=..."; exit 1; }

test: test-ui
lint: lint-ui
fmt: fmt-ui
clean: clean-ui

test-ui:
	cd autonomator-ui && swift test

lint-ui:
	cd autonomator-ui && swift format lint --recursive --strict Sources Tests

fmt-ui:
	cd autonomator-ui && swift format --in-place --recursive Sources Tests

clean-ui:
	rm -rf autonomator-ui/.build autonomator-ui/$(UI_SCRATCH) "$(UI_DIR)/$(UI_SCRATCH)"

ci-test-ui:
	@$(TIMED) "test: autonomator-ui (swift)" '$(MAKE) test-ui'
ci-windows-arm64: | ci-package-linux
	@$(TIMED) "windows app: linux arm64 (docker; for make publish)" 'scripts/build-linux-windows.sh "$(TRAY_DIR)" arm64 "$(BUILD)/ci/autonomator-windows-arm64"'
ci-package-macos:
	@$(TIMED) "package: macos" '$(MAKE) package SIGN_IDENTITY=- BUNDLE_PREFIX=ci.test DIST="$(BUILD)/ci"'
ci-install-macos: ci-package-macos
	@$(TIMED) "test: install (macos artifact)" 'scripts/test-install.sh "$(BUILD)"/ci/*-macos.zip'
