package main

import (
	"fmt"
	"os"
)

const (
	bold    = "1"
	dim     = "90"
	cyan    = "36"
	green   = "32"
	yellow  = "33"
	red     = "31"
	magenta = "35"
)

func styled(file *os.File, color, message string) string {
	if _, disabled := os.LookupEnv("NO_COLOR"); disabled || os.Getenv("TERM") == "dumb" {
		return message
	}
	if !enableTerminalColor(file) {
		return message
	}
	return "\x1b[" + color + "m" + message + "\x1b[0m"
}

func heading(message string) { fmt.Println(styled(os.Stdout, cyan, message)) }
func success(message string) { fmt.Println(styled(os.Stdout, green, message)) }
func warning(message string) { fmt.Fprintln(os.Stderr, styled(os.Stderr, yellow, message)) }

// Repositories are ASCII. On a console, preserve the full name across indented lines.
func printRepository(name string, width int) {
	const indent = "  "
	if width <= len(indent)+8 {
		fmt.Println(indent + name)
		return
	}
	// Leave one column clear to avoid a second wrap at the console boundary.
	line := width - len(indent) - 1
	for len(name) > line {
		fmt.Println(indent + name[:line])
		name = name[line:]
	}
	fmt.Println(indent + name)
}
