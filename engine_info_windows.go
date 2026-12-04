package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func readTool(program string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return string(output), err
}

func (a app) versions() error {
	s, err := a.settings()
	if err != nil {
		return err
	}
	fmt.Println(styled(os.Stdout, dim, "llamactl  "), styled(os.Stdout, bold, version))
	if s.Engine == "" {
		fmt.Println(styled(os.Stdout, dim, "llama.cpp "), styled(os.Stdout, yellow, "No engine selected"))
	} else {
		fmt.Println(styled(os.Stdout, dim, "Selected  "), styled(os.Stdout, green, s.Engine))
		executable, err := a.engine(s.Engine)
		if err != nil {
			return err
		}
		output, err := readTool(executable, "--version")
		if err != nil {
			return fmt.Errorf("cannot read selected llama.cpp version: %w", err)
		}
		reported := false
		for _, line := range strings.Split(output, "\n") {
			line = strings.TrimSpace(line)
			if value, ok := strings.CutPrefix(line, "version:"); ok {
				fmt.Println(styled(os.Stdout, dim, "llama.cpp "), singleLine(strings.TrimSpace(value)))
				reported = true
				break
			}
		}
		if !reported {
			return fmt.Errorf("selected llama-server did not report a version")
		}
	}

	state, handle, err := a.ownedProcess(false)
	if err != nil {
		return err
	}
	if handle != 0 {
		syscall.CloseHandle(handle)
		fmt.Println(styled(os.Stdout, dim, "Running   "), styled(os.Stdout, cyan, state.Engine))
	}
	return nil
}

type memoryStatus struct {
	Length, Load                               uint32
	TotalPhysical, AvailablePhysical           uint64
	PageFile, AvailablePageFile                uint64
	Virtual, AvailableVirtual, ExtendedVirtual uint64
}

type memorySample struct {
	name, source string
	freeMiB      uint64
}

func systemRAM() memorySample {
	var info memoryStatus
	info.Length = uint32(unsafe.Sizeof(info))
	ok, _, _ := kernel.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return memorySample{}
	}
	return memorySample{"RAM", "Windows", info.AvailablePhysical >> 20}
}

var deviceMemoryPattern = regexp.MustCompile("^[ \t]+([^:]+): (.+) \\(([0-9]+) MiB, ([0-9]+) MiB free\\)$")

func engineDevices(output string) memorySample {
	var best memorySample
	for _, line := range strings.Split(output, "\n") {
		groups := deviceMemoryPattern.FindStringSubmatch(strings.TrimRight(line, "\r "))
		if groups == nil {
			continue
		}
		total, _ := strconv.ParseUint(groups[3], 10, 64)
		free, _ := strconv.ParseUint(groups[4], 10, 64)
		if free > best.freeMiB && free <= total {
			best = memorySample{singleLine(groups[2]), "llama-server --list-devices", free}
		}
	}
	return best
}

func (a app) gpuMemory() (memorySample, string) {
	s, err := a.settings()
	if err == nil && s.Engine != "" && !strings.HasSuffix(s.Engine, "-cpu") {
		if executable, err := a.engine(s.Engine); err == nil {
			if output, err := readTool(executable, "--list-devices"); err == nil {
				if sample := engineDevices(output); sample.freeMiB != 0 {
					return sample, ""
				}
			}
		}
	}
	smi, err := exec.LookPath("nvidia-smi.exe")
	if err != nil {
		return memorySample{}, ""
	}
	output, err := readTool(smi, "--query-gpu=name,memory.free,driver_version", "--format=csv,noheader,nounits")
	if err != nil {
		return memorySample{}, ""
	}
	var best memorySample
	var driver string
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(line, ",")
		if len(fields) != 3 {
			continue
		}
		free, err := strconv.ParseUint(strings.TrimSpace(fields[1]), 10, 64)
		if err == nil && free > best.freeMiB {
			best = memorySample{singleLine(strings.TrimSpace(fields[0])), "nvidia-smi", free}
			driver = singleLine(strings.TrimSpace(fields[2]))
		}
	}
	return best, driver
}

func singleLine(value string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r >= 0x7f && r <= 0x9f {
			return -1
		}
		return r
	}, value)
}

func selectedBackend(id string) string {
	switch {
	case strings.HasSuffix(id, "-cuda-12.4"):
		return "CUDA"
	case strings.HasSuffix(id, "-vulkan"):
		return "Vulkan"
	case strings.HasSuffix(id, "-cpu"):
		return "CPU"
	default:
		return "none"
	}
}

// Keep the plain output and its terminal color independent of the command result.
func printCommandError(err error) {
	fmt.Fprintln(os.Stderr, styled(os.Stderr, red, "Error:"), singleLine(err.Error()))
}
