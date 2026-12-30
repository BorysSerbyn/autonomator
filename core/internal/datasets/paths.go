package datasets

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	ext         = ".json"
	notInAName  = `<>:"|?\`
	notInAGlob  = "[]{}"
	anyNameChar = "*"
)

func checkPattern(pattern string) error {
	if pattern == "" {
		return errors.New("path is required, such as captures/*/*.json")
	}
	if strings.ContainsAny(pattern, notInAGlob) {
		return fmt.Errorf("path %s: only * stands for anything, and %s can't be in it", pattern, notInAGlob)
	}
	for part := range strings.SplitSeq(pattern, "/") {
		if strings.Count(part, anyNameChar) > 1 {
			return fmt.Errorf("path %s: at most one * between two slashes, for anything but a /", pattern)
		}
	}
	if err := checkPath(strings.ReplaceAll(pattern, anyNameChar, "x")); err != nil {
		return fmt.Errorf("path %s %w", pattern, err)
	}
	return nil
}

func checkPath(file string) error {
	switch {
	case !strings.HasSuffix(file, ext):
		return errors.New("doesn't end in " + ext)
	case strings.ContainsAny(file, notInAName+anyNameChar) || strings.ContainsFunc(file, unicode.IsControl):
		return errors.New("can't have any of " + notInAName + anyNameChar + " in it")
	case path.Clean(file) != file || !filepath.IsLocal(filepath.FromSlash(file)):
		return errors.New("isn't a path inside the dataset")
	}
	for part := range strings.SplitSeq(file, "/") {
		if strings.HasPrefix(part, ".") {
			return errors.New("has a name that begins with a dot")
		}
	}
	return nil
}

func (k Kind) has(file string) bool {
	is, _ := path.Match(k.Path, file)
	return is
}

func canShareAFile(one, other string) bool {
	ones, others := strings.Split(strings.ToLower(one), "/"), strings.Split(strings.ToLower(other), "/")
	if len(ones) != len(others) {
		return false
	}
	for i := range ones {
		if !canShareAName(ones[i], others[i]) {
			return false
		}
	}
	return true
}

func canShareAName(one, other string) bool {
	start, end, open := strings.Cut(one, anyNameChar)
	otherStart, otherEnd, otherOpen := strings.Cut(other, anyNameChar)
	switch {
	case !open:
		is, _ := path.Match(other, one)
		return is
	case !otherOpen:
		is, _ := path.Match(one, other)
		return is
	}
	return (strings.HasPrefix(start, otherStart) || strings.HasPrefix(otherStart, start)) &&
		(strings.HasSuffix(end, otherEnd) || strings.HasSuffix(otherEnd, end))
}
