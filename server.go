package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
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
		backend := ""
		if !yes {
			if m == nil {
				return errors.New("no engine selected; run setup first or start --yes")
			}
			backend, err = m.backend(a, tr("No engine selected. Choose a backend to set up", "尚未配置引擎，请选择要安装的后端"))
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
	return a.launchSupervisor(exe, s, log)
}
