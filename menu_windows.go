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

func (m *menu) choose(title string, options []string, defaultIndex int) (int, error) {
	const pageSize = 12
	page := 0
	fmt.Fprintln(m.out, styled(os.Stderr, cyan, title))
	for {
		end := min(page+pageSize, len(options))
		for i := page; i < end; i++ {
			fmt.Fprintf(m.out, "  %d. %s\n", i+1, singleLine(options[i]))
		}
		if len(options) > pageSize {
			fmt.Fprintln(m.out, "  n. Next page   p. Previous page")
		}
		fmt.Fprintln(m.out, "  0. Cancel")
		label := "Choose: "
		if defaultIndex >= 0 {
			label = fmt.Sprintf("Choose [%d]: ", defaultIndex+1)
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

func (m *menu) command() (string, error) {
	commands := []string{"setup", "recommend", "install", "start", "status", "list", "search", "stop", "update", "import", "uninstall", "key", "restart", "rollback", "unsetup", "version", "register", "unregister", "self-update", "help"}
	labels := []string{"Set up the engine", "Recommend models for this PC", "Install a model", "Start the Router", "Show Router status", "List installed models", "Search Hugging Face", "Stop the Router", "Update the engine", "Import a local model", "Remove a model", "Manage the API key", "Restart the Router", "Roll back the engine", "Remove engines", "Show versions", "Add llamactl to user PATH", "Remove llamactl from user PATH", "Update llamactl itself", "Show command help"}
	index, err := m.choose("llamactl", labels, -1)
	if err != nil {
		return "", err
	}
	return commands[index], nil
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
	alias, err := m.input("Model alias [Enter uses the filename]: ")
	if err != nil {
		return nil, err
	}
	if alias != "" {
		args = append(args, alias)
	}
	return args, nil
}

func (m *menu) uninstallArgs(a app) ([]string, error) {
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
	_, err = m.choose("Remove the local model "+alias+"?", []string{"Remove model"}, -1)
	if err != nil {
		return nil, err
	}
	return []string{alias}, nil
}

func (m *menu) keyArgs() ([]string, error) {
	actions := []string{"path", "show", "rotate"}
	index, err := m.choose("API key", []string{"Show key file location", "Print the existing key", "Rotate key (disconnects clients using the old key)"}, 0)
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

func (m *menu) recommendArgs() ([]string, error) {
	index, err := m.choose("Model recommendations", []string{"Use this PC's current free memory", "Show CPU recommendations only", "Refresh catalog and show recommendations", "Estimate for a custom GPU memory budget"}, 0)
	if err != nil {
		return nil, err
	}
	switch index {
	case 1:
		return []string{"--cpu"}, nil
	case 2:
		return []string{"--refresh"}, nil
	case 3:
		budget, err := m.required("Available GPU memory in MiB (for example 8192): ")
		if err != nil {
			return nil, err
		}
		return []string{"--vram-mib", budget}, nil
	default:
		return nil, nil
	}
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
	case "recommend":
		if len(args) == 0 {
			return m.recommendArgs()
		}
	}
	return args, nil
}
