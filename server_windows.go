package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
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

type serverState struct {
	Root    string
	PID     uint32
	Created uint64
	Port    int
	Engine  string
}

func created(h syscall.Handle) (uint64, error) {
	var start, end, kernelTime, userTime syscall.Filetime
	err := syscall.GetProcessTimes(h, &start, &end, &kernelTime, &userTime)
	return uint64(start.HighDateTime)<<32 | uint64(start.LowDateTime), err
}

func (a app) statePath() string { return a.path("runtime", "server.json") }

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

func (a app) requireStopped() error {
	running, _, err := a.isRunning()
	if err != nil {
		return err
	}
	if !running {
		return nil
	}
	return errors.New("stop this Router first")
}

func (a app) printConnectionInfo(port int) {
	fmt.Printf("%s %s\n", styled(os.Stdout, dim, "Base URL:"), styled(os.Stdout, cyan, endpoint(port)+"/v1"))
	if key, err := a.key(false); err == nil {
		fmt.Printf("%s %s\n", styled(os.Stdout, dim, "API Key: "), styled(os.Stdout, bold, key))
	}
	if aliases, err := a.modelAliases(); err == nil {
		if len(aliases) == 0 {
			fmt.Printf("%s %s\n", styled(os.Stdout, dim, tr("Models:  ", "已装模型:")), styled(os.Stdout, dim, tr("(none yet; run llamactl install)", "（暂无，请先运行 recommend 或 install）")))
		} else {
			fmt.Printf("%s %s\n", styled(os.Stdout, dim, tr("Models:  ", "已装模型:")), styled(os.Stdout, green, strings.Join(aliases, ", ")))
		}
	}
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
		success("Stopped")
	}
	return err
}

var loopbackClient = &http.Client{
	Timeout:       time.Second,
	Transport:     &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (a app) ready(port int) bool {
	key, err := os.ReadFile(a.path("config", "server.key"))
	if err != nil {
		return false
	}
	for _, path := range []string{"/health", "/v1/models"} {
		req, err := http.NewRequest("GET", endpoint(port)+path, nil)
		if err != nil {
			return false
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
		resp, err := loopbackClient.Do(req)
		if err != nil {
			return false
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return false
		}
	}
	return true
}

func (a app) status() error {
	state, h, err := a.ownedProcess(false)
	if err != nil {
		return err
	}
	if h != 0 {
		defer syscall.CloseHandle(h)
	}
	settings, err := a.settings()
	if err != nil {
		return err
	}
	if h == 0 {
		fmt.Println(styled(os.Stdout, yellow, tr("Stopped", "已停止")))
		backend := selectedBackend(settings.Engine)
		bColor := green
		if backend == "none" {
			bColor = yellow
		}
		fmt.Printf("%s %s\n", styled(os.Stdout, dim, tr("Selected backend:", "当前已选后端:")), styled(os.Stdout, bColor, backend))
		return nil
	}
	if !a.ready(state.Port) {
		return fmt.Errorf("Router PID %d is running but not ready; see logs", state.PID)
	}
	success(fmt.Sprintf(tr("Ready (%s)", "运行中 (%s)"), state.Engine))
	if state.Engine != settings.Engine && settings.Engine != "" {
		fmt.Printf("%s %s\n", styled(os.Stdout, dim, tr("Selected engine:", "已切换目标引擎:")), styled(os.Stdout, bold, settings.Engine))
		fmt.Println(styled(os.Stdout, yellow, tr("Run restart to use the selected engine.", "请运行 restart 以启用新选择的引擎。")))
	}
	fmt.Println(styled(os.Stdout, dim, tr("Routing: automatic | one loaded model at a time", "路由模式：自动按模型别名切换（同时加载 1 个模型）")))
	a.printConnectionInfo(state.Port)
	return nil
}

func (a app) start(exe string, port int, yes bool, m *menu) error {
	if _, h, err := a.ownedProcess(false); err != nil {
		return err
	} else if h != 0 {
		syscall.CloseHandle(h)
		return a.status()
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	if s.Engine == "" {
		backend := "cpu"
		if !yes {
			if m == nil {
				return errors.New("no engine selected; run setup first or start --yes")
			}
			backend, err = m.backend(a, "No engine selected. Choose a backend to set up")
			if err != nil {
				return err
			}
		}
		if err := a.setup(backend); err != nil {
			return err
		}
		s, err = a.settings()
		if err != nil {
			return err
		}
	}
	if _, err := a.engine(s.Engine); err != nil {
		return fmt.Errorf("%w; run llamactl setup to restore the engine", err)
	}
	if _, err := a.key(false); err != nil {
		return err
	}
	if port != 0 {
		s.Port = port
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(s.Port))
	if err != nil {
		return fmt.Errorf("port %d unavailable: %w", s.Port, err)
	}
	listener.Close()
	if _, err := a.modelPreset(); err != nil {
		return err
	}
	if err := writeJSON(a.path("config", "settings.json"), s); err != nil {
		return err
	}
	log, err := os.OpenFile(a.path("logs", "server.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(exe, "_serve", a.root)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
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
	if err := writeJSON(a.statePath(), state); err != nil {
		return err
	}
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			return fmt.Errorf("Router exited: %v; see %s", err, log.Name())
		case <-time.After(200 * time.Millisecond):
			if a.ready(s.Port) {
				started = true
				success(fmt.Sprintf(tr("Ready (%s)", "启动成功 (%s)"), s.Engine))
				a.printConnectionInfo(s.Port)
				return nil
			}
		}
	}
	return fmt.Errorf("Router startup timed out; see %s", log.Name())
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
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	for _, value := range os.Environ() {
		name, _, _ := strings.Cut(value, "=")
		name = strings.ToUpper(name)
		if strings.HasPrefix(name, "LLAMA_") || strings.HasPrefix(name, "HF_") || name == "GH_TOKEN" || name == "GITHUB_TOKEN" {
			continue
		}
		cmd.Env = append(cmd.Env, value)
	}
	cmd.Env = append(cmd.Env, "LLAMA_CACHE="+a.path("cache", "llama"), "HF_HOME="+a.path("cache", "hf"), "CUDA_CACHE_PATH="+a.path("cache", "cuda"))
	err = cmd.Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	return err
}

func userPath(dir string, register bool) error {
	// Use the raw registry value so existing expandable entries remain intact.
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
