LINUX_ARCH    ?= $(shell uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
CI_STEPS      += ci-install-linux

.PHONY: deps package install ci-install-linux

deps: ## Install dev tools (scripts/host/linux-deps.sh: Go, shellcheck, the windows app's C libraries, golangci-lint)
	scripts/host/linux-deps.sh

package: package-linux ## This machine's release artifact (build/dist): the Linux tarball, for LINUX_ARCH (this machine's)

install: package-linux ## Build, install and (re)start in place, as install.sh installs a release
	BIN_DIR="$(BIN_DIR)" "$(INSTALL_SH)" --yes $(INSTALL_ARGS) --from "$(DIST)/$(FOLDER)-$(VERSION)-linux-$(LINUX_ARCH).tar.gz"

ci-install-linux: ci-package-linux
	@$(TIMED) "test: install (linux artifact)" 'scripts/test-install.sh "$(BUILD)"/ci/*-linux-$(LINUX_ARCH).tar.gz'
