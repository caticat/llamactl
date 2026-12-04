//go:build darwin

package main

const (
	ioctlReadTermios = 0x40487413 // TIOCGETA
	ioctlGetWinSize  = 0x40087468 // TIOCGWINSZ
)
