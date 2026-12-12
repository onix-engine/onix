//go:build (!js && !linux && !darwin && !windows) || (android && !cgo)

package audio

import (
	"errors"
	"runtime"
)

type unavailableOutput struct{}

var errOutputUnavailable = errors.New("audio: native playback is unavailable in this " + runtime.GOOS + " build")

func openNativeOutput() (unavailableOutput, error) {
	return unavailableOutput{}, errOutputUnavailable
}

func (unavailableOutput) write([]float32) error { return errOutputUnavailable }
func (unavailableOutput) idle() error           { return nil }
func (unavailableOutput) close(bool) error      { return nil }
