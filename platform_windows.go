//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var moveFileEx = kernel.NewProc("MoveFileExW")
var createJobObject = kernel.NewProc("CreateJobObjectW")
var setJobInformation = kernel.NewProc("SetInformationJobObject")
var assignProcessToJob = kernel.NewProc("AssignProcessToJobObject")
var getConsoleScreenBufferInfo = kernel.NewProc("GetConsoleScreenBufferInfo")
var setConsoleMode = kernel.NewProc("SetConsoleMode")

func serverBinaryName() string { return "llama-server.exe" }
func toolName(base string) string {
	if strings.HasSuffix(strings.ToLower(base), ".exe") {
		return base
	}
	return base + ".exe"
}

func hideConsoleWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
}

func isTerminalFile(file *os.File) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(file.Fd()), &mode) == nil
}

func enableTerminalColor(file *os.File) bool {
	handle := syscall.Handle(file.Fd())
	var mode uint32
	if syscall.GetConsoleMode(handle, &mode) != nil {
		return false
	}
	const virtualTerminal = 0x0004
	if mode&virtualTerminal == 0 {
		ok, _, _ := setConsoleMode.Call(uintptr(handle), uintptr(mode|virtualTerminal))
		if ok == 0 {
			return false
		}
	}
	return true
}

type consoleInfo struct {
	Size, Cursor             struct{ X, Y int16 }
	Attributes               uint16
	Left, Top, Right, Bottom int16
	Maximum                  struct{ X, Y int16 }
}

func terminalWidth() int {
	var info consoleInfo
	ok, _, _ := getConsoleScreenBufferInfo.Call(os.Stdout.Fd(), uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return 0
	}
	return int(info.Right) - int(info.Left) + 1
}

func isTransientWindowsLock(err error) bool {
	return errors.Is(err, os.ErrPermission) ||
		errors.Is(err, syscall.Errno(5)) || // ERROR_ACCESS_DENIED
		errors.Is(err, syscall.Errno(32)) // ERROR_SHARING_VIOLATION
}

func renameDirWithRetry(src, dst string) error {
	var err error
	delay := 100 * time.Millisecond
	for attempt := range 15 {
		err = os.Rename(src, dst)
		if err == nil || !isTransientWindowsLock(err) {
			return err
		}
		if attempt < 14 {
			time.Sleep(delay)
			if delay < 500*time.Millisecond {
				delay += 100 * time.Millisecond
			}
		}
	}
	return err
}

func replaceFile(src, dst string) error {
	from, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	delay := 100 * time.Millisecond
	for attempt := range 10 {
		ok, _, callErr := moveFileEx.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0x1|0x8)
		if ok != 0 {
			return nil
		}
		if !isTransientWindowsLock(callErr) || attempt == 9 {
			return callErr
		}
		time.Sleep(delay)
		if delay < 500*time.Millisecond {
			delay += 100 * time.Millisecond
		}
	}
	return nil
}

func lock(path string) (func(), error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, fmt.Errorf("cannot lock data directory (another command may be running): %w", err)
	}
	return func() { _ = syscall.CloseHandle(h) }, nil
}

func created(h syscall.Handle) (uint64, error) {
	var start, end, kernelTime, userTime syscall.Filetime
	err := syscall.GetProcessTimes(h, &start, &end, &kernelTime, &userTime)
	return uint64(start.HighDateTime)<<32 | uint64(start.LowDateTime), err
}

func (a app) ownedProcess(terminate bool) (serverState, syscall.Handle, error) {
	var state serverState
	err := readJSON(a.statePath(), &state)
	if errors.Is(err, os.ErrNotExist) {
		return state, 0, nil
	}
	if err != nil {
		return state, 0, err
	}
	if !strings.EqualFold(state.Root, a.root) {
		return state, 0, errors.New("server state belongs to another data directory")
	}
	if state.PID == 0 || state.Created == 0 || state.Port < 1 || state.Port > 65535 {
		return state, 0, errors.New("invalid server state")
	}
	var rights uint32 = 0x1000 | syscall.SYNCHRONIZE
	if terminate {
		rights |= syscall.PROCESS_TERMINATE
	}
	h, err := syscall.OpenProcess(rights, false, state.PID)
	if errors.Is(err, syscall.Errno(87)) {
		return state, 0, nil
	}
	if err != nil {
		return state, 0, err
	}
	start, err := created(h)
	if err != nil || start != state.Created {
		syscall.CloseHandle(h)
		return state, 0, err
	}
	result, err := syscall.WaitForSingleObject(h, 0)
	if err != nil || result != syscall.WAIT_TIMEOUT {
		syscall.CloseHandle(h)
		return state, 0, err
	}
	return state, h, nil
}

func (a app) isRunning() (bool, serverState, error) {
	state, h, err := a.ownedProcess(false)
	if err != nil {
		return false, state, err
	}
	if h == 0 {
		return false, state, nil
	}
	syscall.CloseHandle(h)
	return true, state, nil
}

func (a app) stop() error {
	_, h, err := a.ownedProcess(true)
	if err != nil {
		return err
	}
	if h != 0 {
		defer syscall.CloseHandle(h)
		if err := syscall.TerminateProcess(h, 1); err != nil {
			return err
		}
		outcome, err := syscall.WaitForSingleObject(h, 10000)
		if err != nil {
			return err
		}
		if outcome != syscall.WAIT_OBJECT_0 {
			return errors.New("timed out stopping Router supervisor")
		}
	}
	err = os.Remove(a.statePath())
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err == nil {
		success(tr("Stopped", "已停止"))
	}
	return err
}

func (a app) launchSupervisor(exe string, s settings, log *os.File) error {
	cmd := exec.Command(exe, "_serve", a.root)
	hideConsoleWindow(cmd)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	started := false
	defer func() {
		if !started {
			_ = cmd.Process.Kill()
			_ = os.Remove(a.statePath())
		}
	}()
	h, err := syscall.OpenProcess(0x1000, false, uint32(cmd.Process.Pid))
	if err != nil {
		return err
	}
	start, err := created(h)
	syscall.CloseHandle(h)
	if err != nil {
		return err
	}
	state := serverState{a.root, uint32(cmd.Process.Pid), start, s.Port, s.Engine}
	if err := a.waitForStartup(state, done, log.Name()); err != nil {
		return err
	}
	started = true
	return nil
}

type jobLimits struct {
	PerProcessTime, PerJobTime                                 int64
	Flags                                                      uint32
	MinWorkingSet, MaxWorkingSet                               uintptr
	ActiveProcessLimit                                         uint32
	Affinity                                                   uintptr
	PriorityClass, SchedulingClass                             uint32
	IO                                                         [6]uint64
	ProcessMemory, JobMemory, PeakProcessMemory, PeakJobMemory uintptr
}

func (a app) serve() error {
	s, err := a.settings()
	if err != nil {
		return err
	}
	exe, err := a.engine(s.Engine)
	if err != nil {
		return err
	}
	job, _, err := createJobObject.Call(0, 0)
	if job == 0 {
		return err
	}
	// Keep the handle open for the lifetime of this supervisor.
	limits := jobLimits{Flags: 0x2000}
	if ok, _, err := setJobInformation.Call(job, 9, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); ok == 0 {
		return err
	}
	// Assign the supervisor before starting the Router. Its descendants inherit the job.
	if ok, _, err := assignProcessToJob.Call(job, ^uintptr(0)); ok == 0 {
		return err
	}
	args := []string{"--host", "127.0.0.1", "--port", strconv.Itoa(s.Port),
		"--api-key-file", a.path("config", "server.key"), "--models-preset", a.path("runtime", "models.ini"), "--models-max", "1",
		"--fit", "on", "--offline"}
	var gpu string
	if s.Engine == basaltEngine {
		gpu, err = basaltGPU()
		if err != nil {
			return err
		}
		args = a.basaltArgs(s)
	}
	var strataKey string
	if s.Engine == strataEngine {
		args = strataArgs(s)
		strataKey, err = a.key(false)
		if err != nil {
			return err
		}
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	if s.Engine == strataEngine {
		cmd.Dir = s.Strata.Directory
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	for _, value := range os.Environ() {
		name, _, _ := strings.Cut(value, "=")
		name = strings.ToUpper(name)
		if strings.HasPrefix(name, "LLAMA_") || strings.HasPrefix(name, "HF_") || (gpu != "" && name == "CUDA_VISIBLE_DEVICES") || (strataKey != "" && (strings.HasPrefix(name, "STRATA_") || strings.HasPrefix(name, "PYTHON"))) || name == "GH_TOKEN" || name == "GITHUB_TOKEN" {
			continue
		}
		cmd.Env = append(cmd.Env, value)
	}
	cmd.Env = append(cmd.Env, "LLAMA_CACHE="+a.path("cache", "llama"), "HF_HOME="+a.path("cache", "hf"), "CUDA_CACHE_PATH="+a.path("cache", "cuda"))
	if gpu != "" {
		cmd.Env = append(cmd.Env, "CUDA_VISIBLE_DEVICES="+gpu)
	}
	if strataKey != "" {
		cmd.Env = append(cmd.Env, "STRATA_API_KEY="+strataKey, "PYTHONUTF8=1", "PYTHONNOUSERSITE=1")
	}
	err = cmd.Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	return err
}

func userPath(dir string, register bool) error {
	const script = `$ErrorActionPreference='Stop'
$key=[Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
$old=[string]$key.GetValue('Path','',[Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
$kind=[Microsoft.Win32.RegistryValueKind]::ExpandString
if ($key.GetValueNames() -contains 'Path') {$kind=$key.GetValueKind('Path')}
$dir=$env:LLAMACTL_PATH_ENTRY
$entries=@($old.Split(';') | Where-Object { $_.Trim().Trim('"').TrimEnd('\') -ine $dir.TrimEnd('\') })
$new=$entries -join ';'
if ($env:LLAMACTL_PATH_REGISTER -eq 'true') {
  if ($entries.Count -gt 0 -and $new.Length -gt 0) {$new+=';'}
  $new+=$dir
}
if ($new -cne $old) {$key.SetValue('Path',$new,$kind)}
$key.Dispose()
`
	if strings.Contains(dir, ";") {
		return errors.New("executable directory contains a PATH separator")
	}
	systemRoot := os.Getenv("SystemRoot")
	cmd := exec.Command(filepath.Join(systemRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "LLAMACTL_PATH_ENTRY="+dir, "LLAMACTL_PATH_REGISTER="+strconv.FormatBool(register))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	user32 := syscall.NewLazyDLL("user32.dll")
	env, _ := syscall.UTF16PtrFromString("Environment")
	_, _, _ = user32.NewProc("SendMessageTimeoutW").Call(0xffff, 0x1a, 0, uintptr(unsafe.Pointer(env)), 2, 1000, 0)
	fmt.Println("User PATH updated. Open a new terminal from the refreshed desktop session.")
	return nil
}

func readTool(program string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	hideConsoleWindow(cmd)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return string(output), err
}

type memoryStatus struct {
	Length, Load                               uint32
	TotalPhysical, AvailablePhysical           uint64
	PageFile, AvailablePageFile                uint64
	Virtual, AvailableVirtual, ExtendedVirtual uint64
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

func engineDirectoryRemovable(path string) error {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := syscall.GetFileAttributes(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attrs&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return fmt.Errorf("unsetup can only remove ordinary folders: %s", path)
	}
	return nil
}

func engineLaunchError(binary string, err error) error {
	var exitErr interface{ ExitCode() int }
	if errors.As(err, &exitErr) && uint32(exitErr.ExitCode()) == 0xc0000135 {
		for _, dll := range []string{"msvcp140.dll", "vcruntime140.dll", "vcruntime140_1.dll"} {
			_, local := os.Stat(filepath.Join(filepath.Dir(binary), dll))
			_, system := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", dll))
			if errors.Is(local, os.ErrNotExist) && errors.Is(system, os.ErrNotExist) {
				return fmt.Errorf("Microsoft Visual C++ x64 runtime is missing (%s). Install it once from https://aka.ms/vc14/vc_redist.x64.exe and retry", dll)
			}
		}
	}
	return fmt.Errorf("llama-server --help failed: %w", err)
}

func configureEngineEnv(cmd *exec.Cmd, exe string) {}

var getProcessIOCounters = kernel.NewProc("GetProcessIoCounters")

// Strata starts its CUDA worker under Python. Count reads across the supervisor
// tree, including cached I/O. This is activity, not a percentage of model size.
func startupReadBytes(pid uint32) uint64 {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer syscall.CloseHandle(snapshot)
	children := map[uint32][]uint32{}
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = syscall.Process32First(snapshot, &entry); err == nil; err = syscall.Process32Next(snapshot, &entry) {
		children[entry.ParentProcessID] = append(children[entry.ParentProcessID], entry.ProcessID)
	}
	var bytes uint64
	queue := []uint32{pid}
	for len(queue) > 0 {
		id := queue[0]
		queue = append(queue[1:], children[id]...)
		delete(children, id)
		h, err := syscall.OpenProcess(0x1000, false, id)
		if err != nil {
			continue
		}
		var counters struct{ Reads, Writes, Other, ReadBytes, WriteBytes, OtherBytes uint64 }
		ok, _, _ := getProcessIOCounters.Call(uintptr(h), uintptr(unsafe.Pointer(&counters)))
		syscall.CloseHandle(h)
		if ok != 0 {
			bytes += counters.ReadBytes
		}
	}
	return bytes
}
