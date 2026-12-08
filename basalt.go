package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const basaltEngine = "basalt"

type basaltSettings struct {
	Executable string
	Model      string
	Python     string `json:",omitempty"`
}

func basaltGPU() (string, error) {
	smi, err := exec.LookPath("nvidia-smi.exe")
	if err != nil {
		return "", errors.New("Basalt requires an NVIDIA Blackwell GPU (compute capability 12.0) and nvidia-smi")
	}
	output, err := readTool(smi, "--query-gpu=uuid,compute_cap", "--format=csv,noheader")
	if err != nil {
		return "", fmt.Errorf("could not query NVIDIA GPUs: %w", err)
	}
	return selectBasaltGPU(output)
}

func selectBasaltGPU(output string) (string, error) {
	for _, line := range strings.Split(output, "\n") {
		uuid, capability, ok := strings.Cut(line, ",")
		uuid = strings.TrimSpace(uuid)
		ver, parsed := parseCUDAVersion(strings.TrimSpace(capability))
		if ok && strings.HasPrefix(uuid, "GPU-") && !strings.ContainsAny(uuid, " \t") && parsed && ver[0] >= 12 {
			return uuid, nil
		}
	}
	return "", errors.New("Basalt requires a Blackwell GPU (compute capability 12.0+). Run setup to select llama.cpp on older GPUs")
}

func (b basaltSettings) validate() error {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return errors.New("experimental Basalt support requires Windows x64")
	}
	checks := []struct{ label, path, ext string }{
		{"Basalt executable", b.Executable, ".exe"},
		{"Basalt model", b.Model, ".basalt"},
	}
	if b.Python != "" {
		checks = append(checks, struct{ label, path, ext string }{"Basalt Python", b.Python, ".exe"})
	}
	for _, item := range checks {
		if !filepath.IsAbs(item.path) || !strings.EqualFold(filepath.Ext(item.path), item.ext) {
			return fmt.Errorf("%s requires an absolute %s path", item.label, item.ext)
		}
		info, err := os.Stat(item.path)
		if err != nil {
			return fmt.Errorf("%s: %w", item.label, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s must be a regular file", item.label)
		}
	}
	return nil
}

func (a app) setupBasalt(executable, model string) error {
	return a.setupBasaltWithPython(executable, model, "")
}

func (a app) setupBasaltWithPython(executable, model, python string) error {
	if err := a.requireStopped(); err != nil {
		return err
	}
	path, err := a.resolveEngineModel(model, basaltEngine)
	if err != nil {
		return err
	}
	b := basaltSettings{Executable: executable, Model: path, Python: python}
	if err := b.validate(); err != nil {
		return err
	}
	if _, err := basaltGPU(); err != nil {
		return err
	}
	probe := []string{"serve"}
	if python != "" {
		probe = append(probe, "--python", python)
	}
	help, err := readTool(executable, append(probe, "--help")...)
	if err != nil || !strings.Contains(help, "--api-key-file") {
		return errors.New("Basalt must support serve --api-key-file; check the release and its Python dependencies")
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	if s.Engine != basaltEngine {
		s.Previous, s.Engine = s.Engine, basaltEngine
	} else if s.Basalt != nil && (s.Basalt.Executable != b.Executable || s.Basalt.Python != b.Python) {
		s.Previous = basaltEngine
		s.PreviousBasalt = s.Basalt
	}
	s.Basalt = &b
	if err := writeJSON(a.path("config", "settings.json"), s); err != nil {
		return err
	}
	a.pruneEngines(s)
	success("Selected Basalt (experimental). Run start to launch it.")
	return nil
}

func (a app) basaltArgs(s settings) []string {
	args := []string{"serve", s.Basalt.Model, "--host", "127.0.0.1", "--port", strconv.Itoa(s.Port),
		"--gpu", "0", "--api-key-file", a.path("config", "server.key")}
	if s.Basalt.Python != "" {
		args = append(args, "--python", s.Basalt.Python)
	}
	return args
}

func (a app) validateBasalt(s settings) error {
	if s.Basalt == nil {
		return errors.New("run setup --engine basalt with the executable and model paths")
	}
	return s.Basalt.validate()
}
