package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

var errCancelled = errors.New("cancelled")

type menu struct {
	in  *bufio.Reader
	out io.Writer
}

func terminalMenu() *menu {
	for _, file := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		var mode uint32
		if syscall.GetConsoleMode(syscall.Handle(file.Fd()), &mode) != nil {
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
			fmt.Fprintln(m.out, styled(os.Stderr, dim, "  n. Next page   p. Previous page"))
		}
		fmt.Fprintln(m.out, styled(os.Stderr, dim, "  0. Cancel"))
		label := "Choose: "
		if defaultIndex >= 0 {
			label = fmt.Sprintf("Choose [%s]: ", styled(os.Stderr, cyan, strconv.Itoa(defaultIndex+1)))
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
		fmt.Fprintln(m.out, "Choose one of the listed options.")
	}
}

func (a app) menuSummary() string {
	engine := "none"
	engineColor := yellow
	if s, err := a.settings(); err == nil && s.Engine != "" {
		engine = selectedBackend(s.Engine)
		engineColor = green
	}
	router := "Stopped"
	routerColor := dim
	if running, state, err := a.isRunning(); err == nil && running {
		router = fmt.Sprintf("Running (%s/v1)", endpoint(state.Port))
		routerColor = green
	}
	models := 0
	if aliases, err := a.modelAliases(); err == nil {
		models = len(aliases)
	}
	sep := styled(os.Stderr, dim, " | ")
	return fmt.Sprintf("Engine: %s%sRouter: %s%sModels: %s",
		styled(os.Stderr, engineColor, engine),
		sep,
		styled(os.Stderr, routerColor, router),
		sep,
		styled(os.Stderr, bold, strconv.Itoa(models)),
	)
}

func (m *menu) command(a app) ([]string, error) {
	for {
		running, _, _ := a.isRunning()
		engine := "none"
		if s, err := a.settings(); err == nil && s.Engine != "" {
			engine = selectedBackend(s.Engine)
		}
		models := 0
		if aliases, err := a.modelAliases(); err == nil {
			models = len(aliases)
		}
		fmt.Fprintln(m.out, a.menuSummary())
		var actions [][]string
		var labels []string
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
				"Stop Router (stop)",
				"Restart Router (restart)",
				fmt.Sprintf("Models (%d) ...", models),
				fmt.Sprintf("Engine (%s) ...", engine),
				"Connection & API key ...",
				"Settings & updates ...",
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
				"Set up engine (setup)",
				fmt.Sprintf("Models (%d) ...", models),
				"Engine (not set up) ...",
				"Connection & API key ...",
				"Settings & updates ...",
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
				"Start Router (start)",
				fmt.Sprintf("Models (%d) ...", models),
				fmt.Sprintf("Engine (%s) ...", engine),
				"Connection & API key ...",
				"Settings & updates ...",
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
			sub, err = m.modelsSubmenu()
		case "_engine":
			sub, err = m.engineSubmenu()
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

func (m *menu) modelsSubmenu() ([]string, error) {
	actions := [][]string{
		{"recommend"},
		{"install"},
		{"list"},
		{"import"},
		{"uninstall"},
		{"search"},
	}
	labels := []string{
		"Recommend & install a model (recommend)",
		"Install a model from Hugging Face (install)",
		"List installed models (list)",
		"Import a local GGUF file (import)",
		"Remove a model (uninstall)",
		"Search Hugging Face (search)",
	}
	index, err := m.choose("Models", labels, -1)
	if err != nil {
		return nil, err
	}
	return actions[index], nil
}

func (m *menu) engineSubmenu() ([]string, error) {
	actions := [][]string{
		{"setup"},
		{"update"},
		{"rollback"},
		{"unsetup"},
	}
	labels := []string{
		"Prepare or switch backend: CPU / Vulkan / CUDA (setup)",
		"Update to latest llama.cpp for current backend (update)",
		"Roll back to previous llama.cpp engine (rollback)",
		"Remove engines and keep models/settings (unsetup)",
	}
	index, err := m.choose("Engine (llama.cpp)", labels, -1)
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
		"Show Router status & connection info (status)",
		"Print the current API key (key show)",
		"Show API key file location (key path)",
		"Rotate API key (key rotate)",
	}
	index, err := m.choose("Connection & API key", labels, -1)
	if err != nil {
		return nil, err
	}
	picked := actions[index]
	if len(picked) == 2 && picked[1] == "rotate" {
		if _, err := m.choose("Replace the current API key?", []string{"Rotate key"}, -1); err != nil {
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
		"Update llamactl itself (self-update)",
		"Show CLI and engine versions (version)",
		"Add llamactl to user PATH (register)",
		"Remove llamactl from user PATH (unregister)",
		"Show command help (help)",
	}
	index, err := m.choose("Settings & updates", labels, -1)
	if err != nil {
		return nil, err
	}
	return actions[index], nil
}

func (m *menu) backend(a app, title string) (string, error) {
	s, err := a.settings()
	if err != nil {
		return "", err
	}
	backends := []string{"cpu", "vulkan", "cuda"}
	labels := []string{"CPU (no GPU required)", "Vulkan (compatible GPU driver required)", "CUDA (NVIDIA, includes runtime DLLs)"}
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
			labels[2] += "  [recommended: NVIDIA detected]"
		} else {
			labels[0] += "  [default: CPU]"
		}
	} else {
		labels[defaultIndex] += "  [current]"
	}
	index, err := m.choose(title, labels, defaultIndex)
	if err != nil {
		return "", err
	}
	return backends[index], nil
}

func (m *menu) installArgs(args []string) ([]string, error) {
	if len(args) == 0 {
		query, err := m.required("Model name or Hugging Face owner/repo (Enter cancels): ")
		if err != nil {
			return nil, err
		}
		if repoPattern.MatchString(query) {
			args = []string{query}
		} else {
			repos, err := searchRepositories(query, 10)
			if err != nil {
				return nil, err
			}
			if len(repos) == 0 {
				return nil, errors.New("no matching GGUF repositories")
			}
			index, err := m.choose("Select a repository", repos, -1)
			if err != nil {
				return nil, err
			}
			args = []string{repos[index]}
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
	index, err := m.choose("Select a GGUF file in "+repo, files, -1)
	if err != nil {
		return nil, err
	}
	return m.modelAlias([]string{repo, files[index]})
}

func (m *menu) modelAlias(args []string) ([]string, error) {
	label := "Model alias [Enter uses the filename]: "
	if len(args) > 0 {
		if suggested := defaultAlias(args[len(args)-1]); validAlias(suggested) {
			label = fmt.Sprintf("Model alias [Enter uses %s]: ", suggested)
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
	index, err := m.choose("Select the model to remove", models, -1)
	if err != nil {
		return nil, err
	}
	alias := models[index]
	if !running {
		_, err = m.choose("Remove the local model "+alias+"?", []string{"Remove model"}, -1)
		if err != nil {
			return nil, err
		}
	}
	return []string{alias}, nil
}

func (m *menu) keyArgs() ([]string, error) {
	actions := []string{"show", "path", "rotate"}
	index, err := m.choose("API key", []string{"Print the current API key (for client setup)", "Show key file location", "Rotate key (generate a new key; old key stops working)"}, 0)
	if err != nil {
		return nil, err
	}
	if actions[index] == "rotate" {
		if _, err := m.choose("Replace the current API key?", []string{"Rotate key"}, -1); err != nil {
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
			file, err := m.required("Local GGUF path (Enter cancels): ")
			if err != nil {
				return nil, err
			}
			return m.modelAlias([]string{strings.Trim(file, "\"")})
		}
	case "search":
		if len(args) == 0 {
			query, err := m.required("Model name (Enter cancels): ")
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
