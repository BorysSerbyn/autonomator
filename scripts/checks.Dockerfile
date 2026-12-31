ARG GO_IMAGE
FROM docker.io/koalaman/shellcheck:v0.11.0 AS shellcheck

FROM ${GO_IMAGE}
ARG GOLANGCI_LINT
COPY --from=shellcheck /bin/shellcheck /usr/local/bin/
RUN set -eux; \
  apt-get update; \
  apt-get install -y --no-install-recommends make git openssh-client perl python3 procps zip unzip \
    dbus gnome-keyring libsecret-tools desktop-file-utils \
    pkg-config libgl-dev libegl-dev libx11-dev libxcursor-dev libxrandr-dev libxinerama-dev libxi-dev libxxf86vm-dev libwayland-dev libxkbcommon-dev; \
  rm -rf /var/lib/apt/lists/*; \
  GOBIN=/usr/local/bin go install "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@${GOLANGCI_LINT}"; \
  rm -rf /root/.cache /go/pkg/mod; \
  mkdir -m 1777 /caches
ARG USER_ID
RUN useradd --non-unique --create-home --uid ${USER_ID} checks
ENV HOME=/home/checks GOPATH=/caches/go GOMODCACHE=/caches/mod GOCACHE=/caches/build GOLANGCI_LINT_CACHE=/caches/lint GOTOOLCHAIN=auto LINUX_WINDOWS=native LANG=C.UTF-8
