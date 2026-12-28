//go:build !darwin

package api

func onThisMachine() []KnownAPI { return nil }
