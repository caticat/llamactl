//go:build linux

package main

import (
	"os"
	"strconv"
	"strings"
)

func systemRAM() memorySample {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return memorySample{}
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "MemAvailable:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				kb, err := strconv.ParseUint(fields[1], 10, 64)
				if err == nil {
					return memorySample{"RAM", "/proc/meminfo", kb >> 10}
				}
			}
		}
	}
	return memorySample{}
}
