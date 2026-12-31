package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

var version = "0.5.2"

const help = `llamactl [--data ABSOLUTE_PATH] [--lang en|zh] COMMAND

Run without a command to open the interactive menu.
Use --help to show this reference.

Run & connect
  start [--port PORT] [--yes]                    Start the Router
  stop                                           Stop the Router
  restart [--port PORT] [--yes]                  Restart the Router
  status                                         Show Router status and connection info
  key [show|path|rotate]                         Show, locate or rotate the API key

Models
  recommend [--engine auto|llama.cpp|strata|basalt]  Suggest models for this PC
  recommend [--refresh] [--cpu | --vram-mib N]   Browse GGUF models
  install OWNER/REPO FILE [ALIAS]                Download and register a GGUF model
  list                                           Show local model aliases
  import FILE [ALIAS]                            Register a GGUF, Basalt pack or Strata profile
  uninstall ALIAS                                Remove a local model
  search [--limit N] [--urls] QUERY              Search Hugging Face GGUF repositories

Engine
  engine                                         Show current and recommended engine
  setup --engine auto|llama.cpp|strata|basalt    Select and save engine
  setup [--backend cpu|vulkan|cuda]              Prepare or switch the llama.cpp backend
  update [--tag TAG]                             Update the active engine (llama.cpp, Strata, Basalt)
  rollback                                       Switch back to the previous engine or version
  setup --engine basalt --exe PATH --model PATH  Configure Basalt (experimental Windows x64)
  setup --engine strata --dir PATH --model PATH  Configure Strata (experimental Windows x64)
  unsetup [--yes]                                Remove engines and keep models/settings

Settings & updates
  self-update                                    Update llamactl from GitHub Releases
  version                                        Show CLI and engine versions
  register | unregister                          Add or remove llamactl from user PATH

`

const helpZH = `llamactl [--data 绝对路径] [--lang en|zh] 命令

直接运行（不带命令）可进入交互菜单；加 --lang zh 使用中文界面。
使用 --help 查看本命令参考。

启停与连接
  start [--port PORT] [--yes]                    启动 Router 服务
  stop                                           停止 Router 服务
  restart [--port PORT] [--yes]                  重启 Router 服务
  status                                         查看运行状态与客户端连接信息
  key [show|path|rotate]                         查看 API 密钥、密钥路径或更换密钥

模型管理
  recommend [--engine auto|llama.cpp|strata|basalt]  按硬件或指定引擎推荐模型
  recommend [--refresh] [--cpu | --vram-mib N]   按显存/内存推荐 GGUF 模型
  install OWNER/REPO FILE [ALIAS]                从 Hugging Face 下载并注册 GGUF 模型
  list                                           查看已安装的本地模型
  import FILE [ALIAS]                            导入 GGUF、Basalt 模型包或 Strata 配置
  uninstall ALIAS                                删除本地模型
  search [--limit N] [--urls] QUERY              搜索 Hugging Face GGUF 仓库

引擎管理
  engine                                         显示当前和推荐引擎
  setup --engine auto|llama.cpp|strata|basalt    自动选择或指定引擎并保存
  setup [--backend cpu|vulkan|cuda]              准备或切换 llama.cpp 后端
  update [--tag TAG]                             升级当前引擎到最新版（llama.cpp / Strata / Basalt）
  rollback                                       回滚到上一个引擎或上一版本
  setup --engine basalt --exe PATH --model PATH  配置 Basalt 引擎（Windows x64 实验性）
  setup --engine strata --dir PATH --model PATH  配置 Strata 引擎（Windows x64 实验性）
  unsetup [--yes]                                卸载引擎并保留模型和配置

工具设置与更新
  self-update                                    从 GitHub Releases 更新 llamactl
  version                                        查看 CLI 与引擎版本
  register | unregister                          添加或移除当前用户 PATH

`

func printHelp() {
	text := help
	if isZH() {
		text = helpZH
	}
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "llamactl "):
			fmt.Println(styled(os.Stdout, bold, line))
		case line == "Run & connect" || line == "Models" || line == "Engine" || line == "Settings & updates" ||
			line == "启停与连接" || line == "模型管理" || line == "引擎管理" || line == "工具设置与更新":
			fmt.Println(styled(os.Stdout, cyan, line))
		case strings.HasPrefix(line, "  "):
			if idx := strings.Index(line, "   "); idx > 2 {
				cmdPart := strings.TrimRight(line[:idx], " ")
				pad := line[len(cmdPart):idx]
				desc := strings.TrimLeft(line[idx:], " ")
				pad += strings.Repeat(" ", len(line[idx:])-len(desc))
				fmt.Println(styled(os.Stdout, bold, cmdPart) + pad + styled(os.Stdout, dim, desc))
			} else {
				fmt.Println(line)
			}
		default:
			fmt.Println(styled(os.Stdout, dim, line))
		}
	}
}

type app struct{ root string }
type settings struct {
	Engine         string
	Previous       string
	Port           int
	Strata         *strataSettings `json:",omitempty"`
	PreviousStrata *strataSettings `json:",omitempty"`
	Basalt         *basaltSettings `json:",omitempty"`
	PreviousBasalt *basaltSettings `json:",omitempty"`
}

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, errCancelled) {
		printCommandError(err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) >= 2 && args[0] == "_serve" {
		return (app{args[1]}).serve()
	}
	globals := flag.NewFlagSet("llamactl", flag.ContinueOnError)
	data := globals.String("data", os.Getenv("LLAMACTL_DATA"), "persistent data path")
	lang := globals.String("lang", os.Getenv("LLAMACTL_LANG"), "UI language: en or zh")
	globals.Usage = func() {
		_ = setLang(*lang)
		printHelp()
	}
	if err := globals.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if err := setLang(*lang); err != nil {
		return err
	}
	args = globals.Args()
	m := terminalMenu()
	if len(args) == 0 && m == nil || len(args) > 0 && args[0] == "help" {
		printHelp()
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if !filepath.IsAbs(exe) {
		return errors.New("cannot resolve executable path")
	}
	if *data == "" {
		*data = filepath.Join(filepath.Dir(exe), "data")
	}
	if !filepath.IsAbs(*data) {
		return errors.New("data path must be absolute")
	}
	a := app{filepath.Clean(*data)}
	if len(args) > 0 {
		return a.dispatch(exe, m, args)
	}
	for {
		cmdArgs, err := m.command(a)
		if err != nil {
			return err
		}
		if err := a.dispatch(exe, m, cmdArgs); err != nil {
			if !errors.Is(err, errCancelled) {
				printCommandError(err)
			}
		} else if cmdArgs[0] == "self-update" {
			return nil
		}
		fmt.Fprintln(m.out)
	}
}

func (a app) dispatch(exe string, m *menu, args []string) error {
	if args[0] == "help" {
		printHelp()
		return nil
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		printHelp()
		return nil
	}
	command, operands := args[0], args[1:]
	var err error
	if m != nil {
		operands, err = m.complete(command, operands)
		if err != nil {
			return err
		}
	}
	switch command {
	case "search":
		repo, err := search(operands, m)
		if err != nil || repo == "" {
			return err
		}
		return a.dispatch(exe, m, []string{"install", repo})
	case "engine":
		if len(operands) != 0 {
			return errors.New("usage: engine")
		}
		return a.showAdvice(hardwareAdvice())
	case "recommend":
		installArgs, err := a.recommend(operands, m)
		if err != nil || len(installArgs) == 0 {
			return err
		}
		return a.dispatch(exe, m, append([]string{"install"}, installArgs...))
	case "register", "unregister":
		if len(operands) != 0 {
			return errors.New("unexpected arguments")
		}
		return userPath(filepath.Dir(exe), command == "register")
	case "version":
		if len(operands) != 0 {
			return errors.New("unexpected arguments")
		}
		return a.versions()
	}
	switch command {
	case "list", "rollback", "stop", "status":
		if len(operands) != 0 {
			return errors.New("unexpected arguments")
		}
	case "uninstall":
		if len(operands) != 1 && !(m != nil && len(operands) == 0) {
			return errors.New("usage: uninstall ALIAS")
		}
	case "import":
		if len(operands) < 1 || len(operands) > 2 {
			return errors.New("usage: import FILE [ALIAS]")
		}
	case "install":
		if len(operands) < 2 || len(operands) > 3 {
			return errors.New("usage: install OWNER/REPO FILE [ALIAS]")
		}
	case "key":
		if len(operands) > 1 || (len(operands) == 1 && operands[0] != "path" && operands[0] != "show" && operands[0] != "rotate") {
			return errors.New("usage: key [path|show|rotate]")
		}
	case "self-update":
		if len(operands) != 0 {
			return errors.New("usage: self-update")
		}
	case "start", "restart", "update", "setup", "unsetup":
	default:
		return fmt.Errorf("unknown command %q; see llamactl --help", command)
	}
	for _, dir := range []string{"engines", "models", "config", "cache", "logs", "runtime"} {
		if err := os.MkdirAll(a.path(dir), 0700); err != nil {
			return err
		}
	}
	unlock, err := lock(a.path("runtime", "lock"))
	if err != nil {
		return err
	}
	defer unlock()
	switch command {
	case "list":
		return a.list()
	case "install", "import":
		if err := a.changeModel(command, operands); err != nil {
			return err
		}
		if running, _, err := a.isRunning(); err == nil && running {
			if m != nil {
				choice, err := m.choose(
					tr("Router is running. Restart now to load the new model?", "服务正在运行，是否立即重启以加载新模型？"),
					[]string{tr("Restart Router now", "立即重启服务"), tr("Keep running (restart later)", "暂不重启（稍后手动重启）")},
					0,
				)
				if err == nil && choice == 0 {
					if err := a.stop(); err != nil {
						return err
					}
					return a.start(exe, 0, false, m)
				}
			} else {
				fmt.Println(tr("Router is running. Run llamactl restart to load the new model.", "服务正在运行，请执行 llamactl restart 加载新模型。"))
			}
		} else if s, err := a.settings(); err == nil && s.Engine == "" {
			fmt.Println(tr("Run llamactl setup to prepare the engine.", "请运行 llamactl setup 准备推理引擎。"))
		}
		return nil
	case "uninstall":
		running, _, err := a.isRunning()
		if err != nil {
			return err
		}
		if running && m == nil {
			return errors.New("stop this Router first")
		}
		if len(operands) == 0 {
			operands, err = m.uninstallArgs(a, running)
			if err != nil {
				return err
			}
		}
		restartAfter := false
		if running {
			choice, err := m.choose(
				tr("Remove "+operands[0]+"? (Router must stop first)", "确认删除 "+operands[0]+"？（需先停止服务）"),
				[]string{tr("Stop Router, remove model, and restart", "停止服务、删除模型并重新启动"), tr("Stop Router and remove model (leave stopped)", "停止服务并删除模型（保持停止）")},
				-1,
			)
			if err != nil {
				return err
			}
			restartAfter = choice == 0
			if err := a.stop(); err != nil {
				return err
			}
		}
		if err := a.changeModel("uninstall", operands); err != nil {
			return err
		}
		if restartAfter {
			return a.start(exe, 0, false, m)
		}
		return nil
	case "setup":
		return a.configureEngine(m, operands)
	case "unsetup":
		f := flag.NewFlagSet(command, flag.ContinueOnError)
		yes := f.Bool("yes", false, "confirm removal of engines")
		if err := parse(f, operands); err != nil {
			return err
		}
		if m != nil && !*yes {
			if _, err := m.choose(
				tr("Stop the Router and remove installed engines and their download cache?", "确认停止服务并移除所有引擎及引擎缓存？"),
				[]string{tr("Remove engines and keep models and settings", "确认移除引擎（保留模型和配置）")},
				-1,
			); err != nil {
				return err
			}
			*yes = true
		}
		return a.unsetup(*yes)
	case "self-update":
		return a.selfUpdate(exe)
	case "update":
		f := flag.NewFlagSet(command, flag.ContinueOnError)
		f.Func("backend", "use setup to switch backends", func(string) error {
			return errors.New("run llamactl setup to switch backends")
		})
		tag := f.String("tag", "", "explicit release tag")
		if err := parse(f, operands); err != nil {
			return err
		}
		return a.update(*tag)
	case "rollback":
		return a.rollback()
	case "start", "restart":
		f := flag.NewFlagSet(command, flag.ContinueOnError)
		yes := f.Bool("yes", false, "install the CPU engine if missing")
		port := f.Int("port", 0, "loopback port")
		if err := parse(f, operands); err != nil {
			return err
		}
		if *port < 0 || *port > 65535 {
			return errors.New("invalid port")
		}
		if command == "restart" {
			if err := a.stop(); err != nil {
				return err
			}
		}
		return a.start(exe, *port, *yes, m)
	case "stop":
		return a.stop()
	case "status":
		return a.status()
	case "key":
		return a.keyCommand(operands)
	}
	panic("unhandled command")
}

func parse(f *flag.FlagSet, args []string) error {
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	return nil
}

func (a app) path(parts ...string) string {
	return filepath.Join(append([]string{a.root}, parts...)...)
}

func (a app) settings() (settings, error) {
	s := settings{Port: 8080}
	err := readJSON(a.path("config", "settings.json"), &s)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err == nil && (s.Port < 1 || s.Port > 65535) {
		err = errors.New("invalid configured port")
	}
	return s, err
}

func readJSON(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func writeJSON(path string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return atomicFile(path, func(w io.Writer) error { _, err := w.Write(append(b, '\n')); return err })
}

func atomicFile(path string, write func(io.Writer) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".llamactl-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = write(tmp)
	if err == nil {
		err = tmp.Sync()
	}
	err = errors.Join(err, tmp.Close())
	if err != nil {
		return err
	}
	return replaceFile(tmp.Name(), path)
}

func (a app) key(rotate bool) (string, error) {
	path := a.path("config", "server.key")
	if !rotate {
		b, err := os.ReadFile(path)
		if err == nil {
			key := strings.TrimSpace(string(b))
			decoded, decodeErr := hex.DecodeString(key)
			if decodeErr != nil || len(decoded) != 32 {
				return "", errors.New("invalid server.key; use key rotate")
			}
			return key, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	key := hex.EncodeToString(b)
	return key, atomicFile(path, func(w io.Writer) error { _, err := fmt.Fprintln(w, key); return err })
}

func (a app) keyCommand(args []string) error {
	mode := ""
	if len(args) > 0 {
		mode = args[0]
	}
	if mode == "rotate" {
		if err := a.requireStopped(); err != nil {
			return err
		}
	}
	key, err := a.key(mode == "rotate")
	if err != nil {
		return err
	}
	if mode == "show" {
		fmt.Println(key)
	} else {
		fmt.Println(a.path("config", "server.key"))
	}
	return nil
}

func confirm(prompt string) bool {
	fmt.Fprint(os.Stderr, prompt+" [y/N] ")
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	answer := strings.TrimSpace(line)
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
}

func endpoint(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }

func (a app) configureEngine(m *menu, operands []string) error {
	var err error
	f := flag.NewFlagSet("setup", flag.ContinueOnError)
	family := f.String("engine", "llama.cpp", "auto, llama.cpp, strata or basalt")
	binary := f.String("exe", "", "absolute path to the engine executable")
	directory := f.String("dir", "", "absolute path to the Strata Terminal installation")
	model := f.String("model", "", "model pack, Strata profile path, or registered alias")
	backend := f.String("backend", "", "cpu, vulkan or cuda (defaults to selected backend or cpu)")
	if err := parse(f, operands); err != nil {
		return err
	}
	if m != nil && len(operands) == 0 && runtime.GOOS == "windows" && runtime.GOARCH == "amd64" {
		engineLabels := []string{
			tr("llama.cpp (GGUF, multi-model Router)", "llama.cpp（GGUF，原生多模型自动切换）"),
			tr("Strata (experimental, Windows x64)", "Strata（实验性，Windows x64）"),
		}
		engineChoices := []string{"llama.cpp", strataEngine}
		if _, gpuErr := basaltGPU(); gpuErr == nil {
			engineLabels = append(engineLabels, tr("Basalt (experimental, Blackwell detected)", "Basalt（实验性，已检测到 Blackwell 显卡）"))
			engineChoices = append(engineChoices, basaltEngine)
		} else {
			engineLabels = append(engineLabels, tr("Basalt (experimental, requires RTX 50 Blackwell GPU)", "Basalt（实验性，需要 RTX 50 系列 Blackwell 显卡）"))
			engineChoices = append(engineChoices, basaltEngine)
		}
		advice := hardwareAdvice()
		engineLabels = append(engineLabels, tr("Automatic selection", "自动选择")+" ("+advice.family+")")
		engineChoices = append(engineChoices, "auto")
		defaultChoice := len(engineChoices) - 1
		if s, err := a.settings(); err == nil {
			for i, c := range engineChoices {
				if c == s.Engine || (c == llamaEngine && s.Engine != "" && !externalEngine(s.Engine)) {
					defaultChoice = i
					engineLabels[i] += tr("  [current]", "  [当前]")
					break
				}
			}
		}
		choice, err := m.choose(tr("Select an inference engine", "选择推理引擎"), engineLabels, defaultChoice)
		if err != nil {
			return err
		}
		*family = engineChoices[choice]
	}
	if *family == "auto" {
		if *backend != "" || *binary != "" || *directory != "" || *model != "" {
			return errors.New("setup --engine auto does not accept manual options")
		}
		h := hardwareAdvice()
		*family = h.family
		if *family == llamaEngine {
			*backend = h.backend
		}
		fmt.Println(tr("Recommended engine:", "推荐引擎："), *family)
	}
	if externalEngine(*family) && *model == "" && *binary == "" && *directory == "" && *backend == "" {
		s, err := a.settings()
		if err != nil {
			return err
		}
		if m != nil {
			if *family == strataEngine {
				return a.guidedStrata(m)
			}
			return a.guidedBasalt(m)
		}
		if *family == strataEngine && s.Strata != nil {
			return a.setupStrata(s.Strata.Directory, s.Strata.Profile)
		}
		if *family == basaltEngine && s.Basalt != nil {
			return a.setupBasaltWithPython(s.Basalt.Executable, s.Basalt.Model, s.Basalt.Python)
		}
		return fmt.Errorf("run llamactl setup --engine %s in a terminal to prepare a model", *family)
	}
	if *family == "strata" {
		if *backend != "" || *binary != "" {
			return errors.New("Strata setup accepts --dir and --model")
		}
		if *directory == "" {

			if err := a.requireStopped(); err != nil {
				return err
			}
			if _, err := a.resolveEngineModel(*model, strataEngine); err != nil {
				return err
			}
			*directory, err = a.installStrata()
			if err != nil {
				return err
			}
		}
		return a.setupStrata(*directory, *model)
	}
	if *family == "basalt" {
		if *backend != "" || *directory != "" {
			return errors.New("Basalt setup accepts --exe and --model")
		}

		return a.setupBasalt(*binary, *model)
	}
	if *family != "llama.cpp" || *binary != "" || *model != "" || *directory != "" {
		return errors.New("invalid setup engine options")
	}
	if m != nil && len(operands) == 0 && *backend == "" {
		*backend, err = m.backend(a, tr("Select an engine backend", "选择推理引擎后端"))
		if err != nil {
			return err
		}
	}
	if *backend == "" && *family == llamaEngine && len(operands) > 0 {
		if s, e := a.settings(); e == nil && (externalEngine(s.Engine) || s.Engine == "") {
			*backend = hardwareAdvice().backend
		}
	}
	return a.setup(*backend)
}
