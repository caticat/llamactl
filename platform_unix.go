//go:build linux || darwin

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func serverBinaryName() string    { return "llama-server" }
func toolName(base string) string { return base }
func hideConsoleWindow(*exec.Cmd) {}

func isTerminalFile(file *os.File) bool {
	var termios [64]byte
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), ioctlReadTermios, uintptr(unsafe.Pointer(&termios[0])))
	return errno == 0
}

func enableTerminalColor(file *os.File) bool {
	return isTerminalFile(file)
}

type winSize struct {
	Row, Col, Xpixel, Ypixel uint16
}

func terminalWidth() int {
	var ws winSize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(), ioctlGetWinSize, uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return 0
	}
	return int(ws.Col)
}

func renameDirWithRetry(src, dst string) error { return os.Rename(src, dst) }
func replaceFile(src, dst string) error        { return os.Rename(src, dst) }

func lock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("cannot lock data directory (another command may be running): %w", err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

func (a app) isRunning() (bool, serverState, error) {
	var state serverState
	err := readJSON(a.statePath(), &state)
	if errors.Is(err, os.ErrNotExist) {
		return false, state, nil
	}
	if err != nil {
		return false, state, err
	}
	if state.Root != a.root {
		return false, state, errors.New("server state belongs to another data directory")
	}
	if state.PID == 0 || state.Port < 1 || state.Port > 65535 {
		return false, state, errors.New("invalid server state")
	}
	if err := syscall.Kill(int(state.PID), 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return false, state, nil
	}
	return true, state, nil
}

func (a app) stop() error {
	running, state, err := a.isRunning()
	if err != nil {
		return err
	}
	if running {
		pid := int(state.PID)
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err := syscall.Kill(pid, 0); err == nil || errors.Is(err, syscall.EPERM) {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			time.Sleep(200 * time.Millisecond)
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
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	started := false
	defer func() {
		if !started {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			_ = os.Remove(a.statePath())
		}
	}()
	state := serverState{a.root, uint32(cmd.Process.Pid), uint64(time.Now().UnixNano()), s.Port, s.Engine}
	if err := writeJSON(a.statePath(), state); err != nil {
		return err
	}
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			return fmt.Errorf("Router exited: %v; see %s", err, log.Name())
		case <-time.After(200 * time.Millisecond):
			if a.ready(s.Port, s.Engine) {
				started = true
				success(fmt.Sprintf(tr("Ready (%s)", "启动成功 (%s)"), s.Engine))
				a.printConnectionInfo(s.Port, s.Engine)
				return nil
			}
		}
	}
	return fmt.Errorf("Router startup timed out; see %s", log.Name())
}

func configureEngineEnv(cmd *exec.Cmd, exe string) {
	dir := filepath.Dir(exe)
	var key string
	if runtime.GOOS == "darwin" {
		key = "DYLD_LIBRARY_PATH"
	} else {
		key = "LD_LIBRARY_PATH"
	}
	existing := os.Getenv(key)
	if existing != "" {
		cmd.Env = append(cmd.Env, key+"="+dir+":"+existing)
	} else {
		cmd.Env = append(cmd.Env, key+"="+dir)
	}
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
	args := []string{"--host", "127.0.0.1", "--port", strconv.Itoa(s.Port),
		"--api-key-file", a.path("config", "server.key"), "--models-preset", a.path("runtime", "models.ini"), "--models-max", "1",
		"--fit", "on", "--offline"}
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	for _, value := range os.Environ() {
		name, _, _ := strings.Cut(value, "=")
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "LLAMA_") || strings.HasPrefix(upper, "HF_") || upper == "GH_TOKEN" || upper == "GITHUB_TOKEN" {
			continue
		}
		cmd.Env = append(cmd.Env, value)
	}
	cmd.Env = append(cmd.Env, "LLAMA_CACHE="+a.path("cache", "llama"), "HF_HOME="+a.path("cache", "hf"), "CUDA_CACHE_PATH="+a.path("cache", "cuda"))
	configureEngineEnv(cmd, exe)

	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return err
	}
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		for s := range sig {
			_ = cmd.Process.Signal(s)
		}
	}()
	err = cmd.Wait()
	signal.Stop(sig)
	close(sig)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	return err
}

func userPath(dir string, register bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	binDir := filepath.Join(home, ".local", "bin")
	link := filepath.Join(binDir, "llamactl")
	if !register {
		if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		fmt.Println("Removed symlink:", link)
		return nil
	}
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return err
	}
	target := filepath.Join(dir, "llamactl")
	_ = os.Remove(link)
	if err := os.Symlink(target, link); err != nil {
		return err
	}
	fmt.Printf("Linked %s -> %s\n", link, target)
	fmt.Println("Ensure ~/.local/bin is in your PATH.")
	return nil
}

func readTool(program string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = os.Environ()
	if strings.HasSuffix(program, "llama-server") {
		configureEngineEnv(cmd, program)
	}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return string(output), err
}

func engineDirectoryRemovable(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("unsetup can only remove ordinary folders: %s", path)
	}
	return nil
}

func engineLaunchError(binary string, err error) error {
	return fmt.Errorf("llama-server --help failed: %w", err)
}
