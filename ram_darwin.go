//go:build darwin

package main

import (
	"strconv"
	"strings"
)

func systemRAM() memorySample {
	out, err := readTool("/usr/sbin/sysctl", "-n", "hw.memsize")
	if err != nil {
		return memorySample{}
	}
	bytes, err := strconv.ParseUint(strings.TrimSpace(out), 10, 64)
	if err != nil || bytes == 0 {
		return memorySample{}
	}
	// Reserve 25% for macOS system overhead when estimating available unified memory.
	availMiB := (bytes * 3 / 4) >> 20
	return memorySample{"RAM", "macOS sysctl", availMiB}
}
