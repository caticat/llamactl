package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type serverState struct {
	Root    string
	PID     uint32
	Created uint64
	Port    int
	Engine  string
}

func (a app) statePath() string { return a.path("runtime", "server.json") }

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

func (a app) printConnectionInfo(port int, engine string) {
	fmt.Printf(tr("Port: %d\n", "实际端口：%d\n"), port)
	fmt.Printf("%s %s\n", styled(os.Stdout, dim, "Base URL:"), styled(os.Stdout, cyan, endpoint(port)+"/v1"))
	if key, err := a.key(false); err == nil {
		fmt.Printf("%s %s\n", styled(os.Stdout, dim, "API Key: "), styled(os.Stdout, bold, key))
	}
	if externalEngine(engine) {
		if s, err := a.settings(); err == nil {
			switch {
			case engine == basaltEngine && s.Basalt != nil && s.Basalt.Model != "":
				fmt.Printf("%s %s\n", styled(os.Stdout, dim, tr("Model:   ", "当前模型:")), styled(os.Stdout, green, filepath.Base(s.Basalt.Model)))
			case engine == strataEngine && s.Strata != nil && s.Strata.Profile != "":
				fmt.Printf("%s %s\n", styled(os.Stdout, dim, tr("Profile: ", "当前配置:")), styled(os.Stdout, green, filepath.Base(s.Strata.Profile)))
			}
		}
		return
	}
	if aliases, err := a.modelAliases(); err == nil {
		if len(aliases) == 0 {
			fmt.Printf("%s %s\n", styled(os.Stdout, dim, tr("Models:  ", "已装模型:")), styled(os.Stdout, dim, tr("(none yet; run llamactl install)", "（暂无，请先运行 recommend 或 install）")))
		} else {
			fmt.Printf("%s %s\n", styled(os.Stdout, dim, tr("Models:  ", "已装模型:")), styled(os.Stdout, green, strings.Join(aliases, ", ")))
		}
	}
}

var loopbackClient = &http.Client{
	Timeout:       time.Second,
	Transport:     &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (a app) ready(port int, engine string) bool {
	return a.checkReady(port, engine, nil)
}

func (a app) checkReady(port int, engine string, healthy func()) bool {
	key, err := os.ReadFile(a.path("config", "server.key"))
	if err != nil {
		return false
	}
	for _, path := range []string{"/health", "/v1/models"} {
		if path == "/v1/models" && healthy != nil {
			healthy()
		}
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
	if externalEngine(engine) {
		resp, err := loopbackClient.Get(endpoint(port) + "/v1/models")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden
	}
	return true
}

func (a app) status() error {
	running, state, err := a.isRunning()
	if err != nil {
		return err
	}
	settings, err := a.settings()
	if err != nil {
		return err
	}
	if !running {
		fmt.Println(styled(os.Stdout, yellow, tr("Stopped", "已停止")))
		backend := selectedBackend(settings.Engine)
		bColor := green
		if backend == "none" {
			bColor = yellow
		}
		fmt.Printf("%s %s\n", styled(os.Stdout, dim, tr("Selected backend:", "当前已选后端:")), styled(os.Stdout, bColor, backend))
		return nil
	}
	if !a.ready(state.Port, state.Engine) {
		return fmt.Errorf("Router PID %d is running but not ready; see logs", state.PID)
	}
	success(fmt.Sprintf(tr("Ready (%s)", "运行中 (%s)"), state.Engine))
	if state.Engine != settings.Engine && settings.Engine != "" {
		fmt.Printf("%s %s\n", styled(os.Stdout, dim, tr("Selected engine:", "已切换目标引擎:")), styled(os.Stdout, bold, settings.Engine))
		fmt.Println(styled(os.Stdout, yellow, tr("Run restart to use the selected engine.", "请运行 restart 以启用新选择的引擎。")))
	}
	if !externalEngine(state.Engine) {
		fmt.Println(styled(os.Stdout, dim, tr("Routing: automatic | one loaded model at a time", "路由模式：自动按模型别名切换（同时加载 1 个模型）")))
	}
	a.printConnectionInfo(state.Port, state.Engine)
	return nil
}

func availablePort(preferred int) (int, error) {
	if preferred < 1 || preferred > 65535 {
		return 0, errors.New("invalid port")
	}
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: preferred})
	if err != nil {
		alt, fallbackErr := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if fallbackErr != nil {
			return 0, fmt.Errorf("port %d unavailable: %v; fallback: %w", preferred, err, fallbackErr)
		}
		l = alt
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func (a app) start(exe string, port int, yes bool, m *menu) error {
	if running, _, err := a.isRunning(); err != nil {
		return err
	} else if running {
		return a.status()
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	if s.Engine == "" {
		if yes {
			err = a.setup("")
		} else if m != nil {
			err = a.configureEngine(m, nil)
		} else {
			return errors.New("no engine selected; run setup first or start --yes")
		}
		if err != nil {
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
	actual, err := availablePort(s.Port)
	if err != nil {
		return err
	}
	if actual != s.Port {
		fmt.Printf(tr("Port %d unavailable, using %d\n", "端口 %d 不可用，改用 %d\n"), s.Port, actual)
		s.Port = actual
	}
	if !externalEngine(s.Engine) {
		if _, err := a.modelPreset(); err != nil {
			return err
		}
	}
	if err := writeJSON(a.path("config", "settings.json"), s); err != nil {
		return err
	}
	log, err := os.OpenFile(a.path("logs", "server.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	return a.launchSupervisor(exe, s, log)
}

const startupTimeout = 10 * time.Minute

func startupLine(state serverState, elapsed time.Duration, bytes uint64, checking bool) string {
	stage := tr("Starting", "启动中")
	if externalEngine(state.Engine) {
		stage = tr("Loading model", "加载模型")
	}
	if checking {
		stage = tr("Checking API", "检查接口")
	}
	line := fmt.Sprintf("%s %s :%d  %02d:%02d / %02d:00", stage, state.Engine, state.Port, int(elapsed/time.Minute), int(elapsed/time.Second)%60, int(startupTimeout/time.Minute))
	if bytes >= 1<<20 {
		line += fmt.Sprintf(tr("  Read %.2f GiB", "  已读取 %.2f GiB"), float64(bytes)/(1<<30))
	}
	return line
}

func (a app) waitForStartup(state serverState, done <-chan error, logName string) error {
	if err := writeJSON(a.statePath(), state); err != nil {
		return err
	}
	start := time.Now()
	live := isTerminalFile(os.Stderr)
	interval := 15 * time.Second
	if live {
		interval = time.Second
	}
	var peak uint64
	var checking bool
	draw := func() {
		if externalEngine(state.Engine) {
			peak = max(peak, startupReadBytes(state.PID))
		}
		line := startupLine(state, time.Since(start), peak, checking)
		if live {
			fmt.Fprintf(os.Stderr, "\r%-68s", line)
		} else {
			fmt.Fprintln(os.Stderr, line)
		}
	}
	draw()
	lineOpen := live
	defer func() {
		if lineOpen {
			fmt.Fprintln(os.Stderr)
		}
	}()
	progress := time.NewTicker(interval)
	defer progress.Stop()
	poll := time.NewTicker(200 * time.Millisecond)
	defer poll.Stop()
	timeout := time.NewTimer(startupTimeout)
	defer timeout.Stop()
	for {
		select {
		case err := <-done:
			return fmt.Errorf("Router exited: %v; see %s", err, logName)
		case <-timeout.C:
			return fmt.Errorf("Router startup timed out after %s; see %s", startupTimeout, logName)
		case <-progress.C:
			draw()
		case <-poll.C:
			if a.checkReady(state.Port, state.Engine, func() {
				if !checking {
					checking = true
					draw()
				}
			}) {
				if live {
					fmt.Fprintln(os.Stderr)
					lineOpen = false
				}
				success(fmt.Sprintf(tr("Ready (%s) in %s", "启动成功 (%s)，耗时 %s"), state.Engine, time.Since(start).Round(time.Millisecond)))
				a.printConnectionInfo(state.Port, state.Engine)
				return nil
			}
		}
	}
}
