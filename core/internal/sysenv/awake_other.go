//go:build !darwin && !linux && !windows

package sysenv

func KeepAwake() (release func()) { return func() {} }

func FullyAwake() bool { return true }
