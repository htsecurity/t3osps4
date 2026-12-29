//go:build !linux

package main

import (
	"os"
	"strconv"
	"strings"
)

// This is for looking at the page with invented data (tests/example_console.py) on a computer that is
// not Linux: the file in the place of the chip has the number of the register. The panel of a console
// is built for Linux, so this is never in it.
type gpuFile string

func openGPU(node string) (gpuRegister, error) { return gpuFile(node), nil }

func (g gpuFile) read() (uint32, error) {
	raw, err := os.ReadFile(string(g))
	if err != nil {
		return 0, err
	}
	value, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 0, 32)
	return uint32(value), err
}

func (g gpuFile) close() {}
