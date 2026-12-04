package main

import (
	"os"
	"testing"
)

func TestBootstrapPackages(t *testing.T) {
	for _, tc := range []struct {
		requested, backend string
		count              int
	}{
		{"", "cpu", 1},
		{"vulkan", "vulkan", 1},
		{"cuda", "cuda-12.4", 2},
	} {
		backend, err := backendPackage(tc.requested, "")
		if err != nil || backend != tc.backend {
			t.Fatalf("backend = %q, err = %v", backend, err)
		}
		assets := bootstrapRelease.packages(backend)
		if len(assets) != tc.count {
			t.Fatalf("wrong asset count for %s", backend)
		}
		for _, asset := range assets {
			if !(artifact{asset.URL, asset.Digest[len("sha256:"):], asset.Size}).valid() {
				t.Fatal("invalid pinned asset")
			}
		}
	}
}

func TestUnsetupPreservesDurableData(t *testing.T) {
	a := newTestApp(t)
	modelFile := a.modelPath("example")
	if err := os.WriteFile(modelFile, []byte("model"), 0600); err != nil {
		t.Fatal(err)
	}
	key, err := a.key(false)
	if err != nil {
		t.Fatal(err)
	}
	settingsPath := a.path("config", "settings.json")
	if err := writeJSON(settingsPath, settings{Engine: "next-cpu", Previous: "old-cpu", Port: 8181}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.path("engines", "fixture"), []byte("engine"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.unsetup(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.path("engines")); !os.IsNotExist(err) {
		t.Fatalf("engine folder still present: %v", err)
	}
	s, err := a.settings()
	if err != nil || s.Port != 8181 || s.Engine != "" || s.Previous != "" {
		t.Fatalf("settings: %+v, %v", s, err)
	}
	if got, err := a.key(false); err != nil || got != key {
		t.Fatal("API key changed")
	}
	if got, err := os.ReadFile(modelFile); err != nil || string(got) != "model" {
		t.Fatal("model changed")
	}
}
