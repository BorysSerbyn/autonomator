package update

func buildSteps(dir string, _ []string) ([][]string, error) {
	return [][]string{{"make", "install", "SOURCE_DIR=" + dir}}, nil
}
