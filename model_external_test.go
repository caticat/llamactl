package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMixedModelRegistryPreservesImports(t *testing.T) {
	a := newTestApp(t)
	source := t.TempDir()
	basalt := filepath.Join(source, "qwen.basalt")
	profile := filepath.Join(source, "strata-model.json")
	for path, content := range map[string]string{basalt: "BASALTMF", profile: `{"model":"qwen"}`} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.changeModel("import", []string{basalt, "basalt-test"}); err != nil {
		t.Fatal(err)
	}
	if err := a.changeModel("import", []string{profile, "strata-test"}); err != nil {
		t.Fatal(err)
	}
	if path, err := a.resolveEngineModel("strata-test", strataEngine); err != nil || path != profile {
		t.Fatalf("profile %q, error %v", path, err)
	}
	if _, err := a.resolveEngineModel("strata-test", basaltEngine); err == nil {
		t.Fatal("accepted wrong engine")
	}
	if _, err := a.resolveEngineModel("basalt-test", basaltEngine); err != nil {
		t.Fatal(err)
	}
	preset, err := a.modelPreset()
	if err != nil {
		t.Fatal(err)
	}
	ini, err := os.ReadFile(preset)
	if err != nil || strings.Contains(string(ini), "test]") {
		t.Fatalf("external model entered llama.cpp preset: %s %v", ini, err)
	}
	for _, alias := range []string{"basalt-test", "strata-test"} {
		if err := a.changeModel("uninstall", []string{alias}); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{basalt, profile} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
}
