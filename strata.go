package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const strataEngine = "strata"

type strataSettings struct {
	Directory string
	Profile   string
}

func externalEngine(id string) bool { return id == basaltEngine || id == strataEngine }

func (s *strataSettings) validate() error {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return errors.New("experimental Strata support requires Windows x64")
	}
	if s == nil {
		return errors.New("run setup --engine strata with the installation directory and prepared profile path")
	}
	if !filepath.IsAbs(s.Directory) || !filepath.IsAbs(s.Profile) || !strings.EqualFold(filepath.Ext(s.Profile), ".json") {
		return errors.New("Strata setup requires an absolute Terminal installation directory and JSON model profile path")
	}
	for _, file := range []string{s.python(), filepath.Join(s.Directory, "strata.py"), s.Profile} {

		info, err := os.Stat(file)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("not a regular file: %s", file)
		}
	}
	return nil
}

func (s *strataSettings) python() string {
	return filepath.Join(s.Directory, "python", "python.exe")
}

func strataArgs(s settings) []string {
	return []string{filepath.Join(s.Strata.Directory, "strata.py"), "serve", "--profile", s.Strata.Profile, "--host", "127.0.0.1", "--port", strconv.Itoa(s.Port), "--offline"}
}

func (a app) setupStrata(directory, profile string) error {
	if err := a.requireStopped(); err != nil {
		return err
	}
	path, err := a.resolveEngineModel(profile, strataEngine)
	if err != nil {
		return err
	}
	configuration := &strataSettings{directory, path}
	if err := configuration.validate(); err != nil {
		return err
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	old := s.Strata
	s.Strata = configuration
	args := append(strataArgs(s), "--plan", "--output", "json")
	if _, err := readTool(configuration.python(), args...); err != nil {
		return fmt.Errorf("Strata could not validate the prepared profile using serve --plan: %w", err)
	}
	if s.Engine != strataEngine {
		s.Previous, s.Engine = s.Engine, strataEngine
	} else if old != nil && old.Directory != configuration.Directory {
		s.Previous = strataEngine
		s.PreviousStrata = old
	}
	if err := writeJSON(a.path("config", "settings.json"), s); err != nil {
		return err
	}
	a.pruneEngines(s)
	success("Selected Strata (experimental). Run start to launch it.")
	return nil
}
