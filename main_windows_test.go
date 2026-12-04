//go:build windows

package main

import (
	"os"
	"syscall"
	"testing"
)

func TestStopRejectsReusedPID(t *testing.T) {
	a := newTestApp(t)
	h, err := syscall.OpenProcess(0x1000, false, uint32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	start, err := created(h)
	syscall.CloseHandle(h)
	if err != nil {
		t.Fatal(err)
	}
	state := serverState{a.root, uint32(os.Getpid()), start - 1, 8080, "test"}
	if err := writeJSON(a.statePath(), state); err != nil {
		t.Fatal(err)
	}
	_, owned, err := a.ownedProcess(true)
	if owned != 0 {
		syscall.CloseHandle(owned)
		t.Fatal("reused PID treated as owned")
	}
	if err != nil {
		t.Fatal(err)
	}
}
