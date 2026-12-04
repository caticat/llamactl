//go:build linux

package main

const (
	ioctlReadTermios = 0x5401 // TCGETS
	ioctlGetWinSize  = 0x5413 // TIOCGWINSZ
)
