//go:build !darwin && !linux && !windows

package secrets

import (
	"errors"
	"runtime"
)

func Default(string) Store { return unsupported{} }

const StoreName = "this computer's secret store"

var errUnsupported = errors.New("no secrets store is implemented on " + runtime.GOOS)

type unsupported struct{}

func (unsupported) Get(string) (string, error) { return "", errUnsupported }
func (unsupported) Set(string, string) error   { return errUnsupported }
func (unsupported) Delete(string) error        { return errUnsupported }
