package update

import "runtime"

func buildSteps(dir string, installerArgs []string) ([][]string, error) {
	return [][]string{
		{"make", "package-linux", "LINUX_ARCH=" + runtime.GOARCH, "SOURCE_DIR=" + dir},
		append([]string{"sh", "-c", `./install.sh --yes "$@" --from "$(ls build/dist/*-linux-*.tar.gz | head -n 1)"`, "sh"}, installerArgs...),
	}, nil
}
