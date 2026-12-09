//go:build !darwin && !windows

package programs

func unquarantine(string) error { return nil }
