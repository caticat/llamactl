package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func (m model) engine() string {
	switch m.Format {
	case basaltEngine:
		return "Basalt"
	case strataEngine:
		return "Strata"
	default:
		return "llama.cpp"
	}
}

func (a app) registeredPath(alias string, m model) string {
	if m.Path != "" {
		return m.Path
	}
	if m.Format == basaltEngine {
		return a.path("models", alias+".basalt")
	}
	return a.modelPath(alias)
}

func checkExternalModel(path, format string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("model source must be a regular file")
	}
	if format == basaltEngine {
		var header [8]byte
		if _, err := io.ReadFull(f, header[:]); err != nil || string(header[:]) != "BASALTMF" {
			return errors.New("invalid .basalt model header")
		}
		return nil
	}
	if info.Size() > 1<<20 {
		return errors.New("Strata profile exceeds 1 MiB")
	}
	var profile map[string]json.RawMessage
	decoder := json.NewDecoder(f)
	if err := decoder.Decode(&profile); err != nil || len(profile) == 0 {
		return errors.New("expected a nonempty Strata JSON profile")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected data after the Strata JSON profile")
	}
	return nil
}

// A registered model can be selected by alias or passed as an existing filesystem path.
func (a app) resolveEngineModel(input, engine string) (string, error) {
	input = strings.Trim(input, "\"")
	if filepath.IsAbs(input) {
		return input, nil
	}
	reg, err := a.registry()
	if err != nil {
		return "", err
	}
	alias := strings.ToLower(input)
	item, ok := reg[alias]
	if !ok || item.Format != engine {
		return "", fmt.Errorf("select a registered %s alias or supply an absolute path", engine)
	}
	return a.registeredPath(alias, item), nil
}
