package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

var errCancelled = errors.New("cancelled")

type menu struct {
	in  *bufio.Reader
	out io.Writer
}

func terminalMenu() *menu {
	for _, file := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		if !isTerminalFile(file) {
			return nil
		}
	}
	return &menu{bufio.NewReader(os.Stdin), os.Stderr}
}

func (m *menu) input(label string) (string, error) {
	fmt.Fprint(m.out, label)
	line, err := m.in.ReadString('\n')
	if err != nil && len(line) == 0 {
		if errors.Is(err, io.EOF) {
			return "", errCancelled
		}
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (m *menu) required(label string) (string, error) {
	value, err := m.input(label)
	if err == nil && value == "" {
		return "", errCancelled
	}
	return value, err
}

func formatMenuOption(text string) string {
	clean := singleLine(text)
	if idx := strings.LastIndex(clean, " ("); idx > 0 && strings.HasSuffix(clean, ")") {
		return clean[:idx] + styled(os.Stderr, dim, clean[idx:])
	}
	if idx := strings.Index(clean, "  ["); idx > 0 && strings.HasSuffix(clean, "]") {
		return clean[:idx] + styled(os.Stderr, green, clean[idx:])
	}
	return clean
}

func (m *menu) choose(title string, options []string, defaultIndex int) (int, error) {
	const pageSize = 12
	page := 0
	fmt.Fprintln(m.out, styled(os.Stderr, cyan, title))
	for {
		end := min(page+pageSize, len(options))
		for i := page; i < end; i++ {
			num := styled(os.Stderr, cyan, fmt.Sprintf("%2d.", i+1))
			fmt.Fprintf(m.out, " %s %s\n", num, formatMenuOption(options[i]))
		}
		if len(options) > pageSize {
			fmt.Fprintln(m.out, styled(os.Stderr, dim, tr("  n. Next page   p. Previous page", "  n. 下一页   p. 上一页")))
		}
		fmt.Fprintln(m.out, styled(os.Stderr, dim, tr("  0. Cancel", "  0. 取消 / 返回")))
		label := tr("Choose: ", "请选择: ")
		if defaultIndex >= 0 {
			label = fmt.Sprintf(tr("Choose [%s]: ", "请选择 [%s]: "), styled(os.Stderr, cyan, strconv.Itoa(defaultIndex+1)))
		}
		value, err := m.input(label)
		if err != nil {
			return 0, err
		}
		switch strings.ToLower(value) {
		case "0", "q":
			return 0, errCancelled
		case "":
			if defaultIndex >= 0 {
				return defaultIndex, nil
			}
			return 0, errCancelled
		case "n":
			if end < len(options) {
				page += pageSize
				continue
			}
		case "p":
			if page > 0 {
				page -= pageSize
				continue
			}
		default:
			index, err := strconv.Atoi(value)
			if err == nil && index > 0 && index <= len(options) {
				return index - 1, nil
			}
		}
		fmt.Fprintln(m.out, tr("Choose one of the listed options.", "请输入列表中的有效编号。"))
	}
}

func (a app) menuSummary() string {
	engine := tr("none", "未配置")
	engineColor := yellow
	if s, err := a.settings(); err == nil && s.Engine != "" {
		engine = selectedBackend(s.Engine)
		engineColor = green
	}
	router := tr("Stopped", "已停止")
	routerColor := dim
	if running, state, err := a.isRunning(); err == nil && running {
		router = fmt.Sprintf(tr("Running (%s/v1)", "运行中 (%s/v1)"), endpoint(state.Port))
		routerColor = green
	}
	models := a.registeredModelCount()
	sep := styled(os.Stderr, dim, " | ")
	return fmt.Sprintf("%s %s%s%s %s%s%s %s",
		tr("Engine:", "引擎:"),
		styled(os.Stderr, engineColor, engine),
		sep,
		tr("Router:", "服务:"),
		styled(os.Stderr, routerColor, router),
		sep,
		tr("Models:", "模型:"),
		styled(os.Stderr, bold, strconv.Itoa(models)),
	)
}

func (m *menu) command(a app) ([]string, error) {
	for {
		running, _, _ := a.isRunning()
		engineID := ""
		engine := "none"
		if s, err := a.settings(); err == nil && s.Engine != "" {
			engineID = s.Engine
			engine = selectedBackend(s.Engine)
		}
		models := a.registeredModelCount()
		fmt.Fprintln(m.out, a.menuSummary())
		var actions [][]string
		var labels []string
		modelsLabel := fmt.Sprintf(tr("Models (%d) ...", "模型管理 (%d) ..."), models)
		engineLabel := fmt.Sprintf(tr("Engine (%s) ...", "引擎管理 (%s) ..."), engine)
		if engine == "none" {
			engineLabel = tr("Engine (not set up) ...", "引擎管理 (未配置) ...")
		}
		connectLabel := tr("Connection & API key ...", "连接信息与 API 密钥 ...")
		settingsLabel := tr("Settings & updates ...", "工具设置与更新 ...")
		switch {
		case running:
			actions = [][]string{
				{"stop"},
				{"restart"},
				{"_models"},
				{"_engine"},
				{"_connect"},
				{"_settings"},
			}
			labels = []string{
				tr("Stop Router (stop)", "停止服务 (stop)"),
				tr("Restart Router (restart)", "重启服务 (restart)"),
				modelsLabel,
				engineLabel,
				connectLabel,
				settingsLabel,
			}
		case engine == "none":
			actions = [][]string{
				{"setup"},
				{"_models"},
				{"_engine"},
				{"_connect"},
				{"_settings"},
			}
			labels = []string{
				tr("Set up engine (setup)", "初始化引擎 (setup)"),
				modelsLabel,
				engineLabel,
				connectLabel,
				settingsLabel,
			}
		default:
			actions = [][]string{
				{"start"},
				{"_models"},
				{"_engine"},
				{"_connect"},
				{"_settings"},
			}
			labels = []string{
				tr("Start Router (start)", "启动服务 (start)"),
				modelsLabel,
				engineLabel,
				connectLabel,
				settingsLabel,
			}
		}
		index, err := m.choose("llamactl "+version, labels, -1)
		if err != nil {
			return nil, err
		}
		picked := actions[index]
		var sub []string
		switch picked[0] {
		case "_models":
			sub, err = m.modelsSubmenu(engineID)
		case "_engine":
			sub, err = m.engineSubmenu(engineID)
		case "_connect":
			sub, err = m.connectSubmenu()
		case "_settings":
			sub, err = m.settingsSubmenu()
		default:
			return picked, nil
		}
		if errors.Is(err, errCancelled) {
			fmt.Fprintln(m.out)
			continue
		}
		return sub, err
	}
}

func (m *menu) modelsSubmenu(engineID string) ([]string, error) {
	if engineID == basaltEngine || engineID == strataEngine {
		name := "Strata"
		if engineID == basaltEngine {
			name = "Basalt"
		}
		actions := [][]string{
			{"setup", "--engine", engineID},
			{"list"},
			{"import"},
			{"uninstall"},
			{"recommend"},
			{"install"},
			{"search"},
		}
		labels := []string{
			fmt.Sprintf(tr("Prepare or switch %s model (setup --engine %s)", "准备或切换 %s 模型 (setup --engine %s)"), name, engineID),
			tr("List registered models (list)", "查看已登记的模型 (list)"),
			tr("Import a local model / pack / profile (import)", "导入本地模型 / 模型包 / 配置 (import)"),
			tr("Remove or unregister a model (uninstall)", "删除或移除模型登记 (uninstall)"),
			tr("Recommend GGUF models for llama.cpp (recommend)", "为 llama.cpp 推荐 GGUF 模型 (recommend)"),
			tr("Install GGUF / .basalt from Hugging Face (install)", "从 Hugging Face 下载 GGUF / .basalt (install)"),
			tr("Search Hugging Face GGUF repos (search)", "搜索 Hugging Face GGUF 仓库 (search)"),
		}
		index, err := m.choose(tr("Models", "模型管理"), labels, -1)
		if err != nil {
			return nil, err
		}
		return actions[index], nil
	}
	actions := [][]string{
		{"recommend"},
		{"install"},
		{"list"},
		{"import"},
		{"uninstall"},
		{"search"},
	}
	labels := []string{
		tr("Recommend & install a model (recommend)", "按显存/内存推荐并安装模型 (recommend)"),
		tr("Install a model from Hugging Face (install)", "从 Hugging Face 搜索或安装模型 (install)"),
		tr("List installed models (list)", "查看已安装的模型 (list)"),
		tr("Import a local model (import)", "导入本地模型 (import)"),
		tr("Remove a model (uninstall)", "删除本地模型 (uninstall)"),
		tr("Search Hugging Face (search)", "搜索 Hugging Face 仓库 (search)"),
	}
	index, err := m.choose(tr("Models", "模型管理"), labels, -1)
	if err != nil {
		return nil, err
	}
	return actions[index], nil
}

func (m *menu) engineSubmenu(engineID string) ([]string, error) {
	if externalEngine(engineID) {
		actions := [][]string{
			{"setup"},
			{"rollback"},
			{"unsetup"},
		}
		labels := []string{
			tr("Switch engine or reconfigure (setup)", "切换引擎或重新配置 (setup)"),
			tr("Roll back to previous engine (rollback)", "回滚到上一个引擎 (rollback)"),
			tr("Remove managed engines and keep models/settings (unsetup)", "卸载受管引擎并保留模型和配置 (unsetup)"),
		}
		index, err := m.choose(tr("Engine", "引擎管理"), labels, -1)
		if err != nil {
			return nil, err
		}
		return actions[index], nil
	}
	actions := [][]string{
		{"setup"},
		{"update"},
		{"rollback"},
		{"unsetup"},
	}
	labels := []string{
		tr("Switch engine or backend (setup)", "切换引擎或后端：llama.cpp / Basalt / Strata (setup)"),
		tr("Update to latest llama.cpp for current backend (update)", "升级当前后端到最新版 llama.cpp (update)"),
		tr("Roll back to previous engine (rollback)", "回滚到上一个引擎 (rollback)"),
		tr("Remove engines and keep models/settings (unsetup)", "卸载引擎并保留模型和配置 (unsetup)"),
	}
	index, err := m.choose(tr("Engine (llama.cpp)", "引擎管理 (llama.cpp)"), labels, -1)
	if err != nil {
		return nil, err
	}
	return actions[index], nil
}

func (m *menu) connectSubmenu() ([]string, error) {
	actions := [][]string{
		{"status"},
		{"key", "show"},
		{"key", "path"},
		{"key", "rotate"},
	}
	labels := []string{
		tr("Show Router status & connection info (status)", "查看运行状态与连接信息 (status)"),
		tr("Print the current API key (key show)", "查看当前 API 密钥 (key show)"),
		tr("Show API key file location (key path)", "查看密钥文件路径 (key path)"),
		tr("Rotate API key (key rotate)", "更换 API 密钥 (key rotate)"),
	}
	index, err := m.choose(tr("Connection & API key", "连接信息与 API 密钥"), labels, -1)
	if err != nil {
		return nil, err
	}
	picked := actions[index]
	if len(picked) == 2 && picked[1] == "rotate" {
		if _, err := m.choose(tr("Replace the current API key?", "确认更换当前 API 密钥？（旧密钥将失效）"), []string{tr("Rotate key", "确认更换")}, -1); err != nil {
			return nil, err
		}
	}
	return picked, nil
}

func (m *menu) settingsSubmenu() ([]string, error) {
	actions := [][]string{
		{"self-update"},
		{"version"},
		{"register"},
		{"unregister"},
		{"help"},
	}
	labels := []string{
		tr("Update llamactl itself (self-update)", "更新 llamactl 本身 (self-update)"),
		tr("Show CLI and engine versions (version)", "查看 CLI 与引擎版本 (version)"),
		tr("Add llamactl to user PATH (register)", "将 llamactl 加入用户 PATH (register)"),
		tr("Remove llamactl from user PATH (unregister)", "从用户 PATH 移除 llamactl (unregister)"),
		tr("Show command help (help)", "查看命令行帮助 (help)"),
	}
	index, err := m.choose(tr("Settings & updates", "工具设置与更新"), labels, -1)
	if err != nil {
		return nil, err
	}
	return actions[index], nil
}

func (m *menu) backend(a app, title string) (string, error) {
	if runtime.GOOS == "darwin" {
		if runtime.GOARCH == "arm64" {
			return "metal", nil
		}
		return "cpu", nil
	}
	s, err := a.settings()
	if err != nil {
		return "", err
	}
	backends := []string{"cpu", "vulkan", "cuda"}
	labels := []string{
		tr("CPU (no GPU required)", "CPU（无需独立显卡）"),
		tr("Vulkan (compatible GPU driver required)", "Vulkan（适用于 AMD / Intel / 通用显卡）"),
		tr("CUDA (NVIDIA, includes runtime DLLs)", "CUDA（NVIDIA 显卡，自动下载配套 DLL）"),
	}
	defaultIndex := 0
	switch selectedBackend(s.Engine) {
	case "Vulkan":
		defaultIndex = 1
	case "CUDA":
		defaultIndex = 2
	}
	if s.Engine == "" {
		_, driver := a.gpuMemory()
		if driver != "" {
			defaultIndex = 2
			labels[2] += tr("  [recommended: NVIDIA detected]", "  [推荐：已检测到 NVIDIA 显卡]")
		} else {
			labels[0] += tr("  [default: CPU]", "  [默认：CPU]")
		}
	} else {
		labels[defaultIndex] += tr("  [current]", "  [当前]")
	}
	index, err := m.choose(title, labels, defaultIndex)
	if err != nil {
		return "", err
	}
	return backends[index], nil
}

func (m *menu) installArgs(args []string) ([]string, error) {
	if len(args) == 0 {
		query, err := m.required(tr("Model name or Hugging Face owner/repo (Enter cancels): ", "输入模型关键词或 Hugging Face 仓库 owner/repo（直接回车取消）: "))
		if err != nil {
			return nil, err
		}
		if repoPattern.MatchString(query) {
			args = []string{query}
		} else {
			repo, err := browseRepositories(newRepositorySearch(query, 0), m, false)
			if err != nil {
				return nil, err
			}
			if repo == "" {
				return nil, errCancelled
			}
			args = []string{repo}
		}
	}
	repo := args[0]
	if !repoPattern.MatchString(repo) {
		return nil, errors.New("repository must be OWNER/REPO")
	}
	// Hugging Face uses the field rfilename for repository siblings.
	var hub struct{ Siblings []struct{ RFilename string } }
	if err := getJSON(hf+"/api/models/"+repo, &hub); err != nil {
		return nil, err
	}
	files := make([]string, 0, len(hub.Siblings))
	for _, entry := range hub.Siblings {
		file := entry.RFilename
		if file == singleLine(file) && validateFilename(file) == nil {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		return nil, errors.New("no supported single-file GGUF found in this repository")
	}
	sort.Strings(files)
	index, err := m.choose(tr("Select a GGUF file in ", "选择 GGUF 文件：")+repo, files, -1)
	if err != nil {
		return nil, err
	}
	return m.modelAlias([]string{repo, files[index]})
}

func (m *menu) modelAlias(args []string) ([]string, error) {
	label := tr("Model alias [Enter uses the filename]: ", "模型别名 [直接回车使用默认文件名]: ")
	if len(args) > 0 {
		if suggested := defaultAlias(args[len(args)-1]); validAlias(suggested) {
			label = fmt.Sprintf(tr("Model alias [Enter uses %s]: ", "模型别名 [直接回车使用 %s]: "), suggested)
		}
	}
	alias, err := m.input(label)
	if err != nil {
		return nil, err
	}
	if alias != "" {
		args = append(args, alias)
	}
	return args, nil
}

func (m *menu) uninstallArgs(a app, running bool) ([]string, error) {
	reg, err := a.registry()
	if err != nil {
		return nil, err
	}
	models := make([]string, 0, len(reg))
	for name := range reg {
		models = append(models, name)
	}
	if len(models) == 0 {
		return nil, errors.New("no registered models")
	}
	sort.Strings(models)
	index, err := m.choose(tr("Select the model to remove", "选择要删除的模型"), models, -1)
	if err != nil {
		return nil, err
	}
	alias := models[index]
	if reg[alias].Path != "" {
		if _, err := m.choose(tr("Unregister "+alias+" and keep its files?", "移除 "+alias+" 的登记并保留文件？"), []string{tr("Unregister", "移除登记")}, -1); err != nil {
			return nil, err
		}
		return []string{alias}, nil
	}
	if !running {
		_, err = m.choose(tr("Remove the local model "+alias+"?", "确认删除本地模型 "+alias+"？"), []string{tr("Remove model", "确认删除")}, -1)
		if err != nil {
			return nil, err
		}
	}
	return []string{alias}, nil
}

func (m *menu) keyArgs() ([]string, error) {
	actions := []string{"show", "path", "rotate"}
	index, err := m.choose(tr("API key", "API 密钥"), []string{
		tr("Print the current API key (for client setup)", "查看当前 API 密钥（客户端配置用）"),
		tr("Show key file location", "查看密钥文件路径"),
		tr("Rotate key (generate a new key; old key stops working)", "更换密钥（生成新密钥，旧密钥立即失效）"),
	}, 0)
	if err != nil {
		return nil, err
	}
	if actions[index] == "rotate" {
		if _, err := m.choose(tr("Replace the current API key?", "确认更换当前 API 密钥？"), []string{tr("Rotate key", "确认更换")}, -1); err != nil {
			return nil, err
		}
	}
	return []string{actions[index]}, nil
}

func (m *menu) complete(command string, args []string) ([]string, error) {
	switch command {
	case "install":
		if len(args) < 2 {
			return m.installArgs(args)
		}
	case "import":
		if len(args) == 0 {
			file, err := m.required(tr("Local GGUF, Basalt pack or Strata profile path (Enter cancels): ", "本地 GGUF、Basalt 模型包或 Strata 配置路径（回车取消）: "))
			if err != nil {
				return nil, err
			}
			return m.modelAlias([]string{strings.Trim(file, "\"")})
		}
	case "search":
		if len(args) == 0 {
			query, err := m.required(tr("Model name (Enter cancels): ", "输入搜索关键词（直接回车取消）: "))
			if err != nil {
				return nil, err
			}
			return []string{query}, nil
		}
	case "key":
		if len(args) == 0 {
			return m.keyArgs()
		}
	}
	return args, nil
}
