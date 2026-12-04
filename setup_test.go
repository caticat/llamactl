package main

import (
	"os"
	"testing"
)

func TestBootstrapPackages(t *testing.T) {
	for _, tc := range []struct {
		requested, family, wantBackend string
		maxCUDA                        [2]int
		hasMaxCUDA                     bool
		count                          int
	}{
		{"", "cpu", "cpu", [2]int{}, false, 1},
		{"vulkan", "vulkan", "vulkan", [2]int{}, false, 1},
		{"cuda", "cuda", "cuda-12.4", [2]int{}, false, 2},
		{"cuda", "cuda", "cuda-12.4", [2]int{13, 2}, true, 2},
		{"cuda", "cuda", "cuda-13.5", [2]int{13, 5}, true, 2},
		{"cuda", "cuda", "cuda-13.5", [2]int{14, 0}, true, 2},
		{"cuda", "cuda", "", [2]int{12, 0}, true, 0},
	} {
		family, err := backendFamily(tc.requested, "")
		if err != nil || family != tc.family {
			t.Fatalf("family = %q, err = %v", family, err)
		}
		backend, assets, _ := bootstrapRelease.resolveBackend(family, tc.maxCUDA, tc.hasMaxCUDA)
		if backend != tc.wantBackend || len(assets) != tc.count {
			t.Fatalf("resolveBackend(%q, %v, %v) = (%q, %d assets), want (%q, %d)",
				family, tc.maxCUDA, tc.hasMaxCUDA, backend, len(assets), tc.wantBackend, tc.count)
		}
		for _, asset := range assets {
			if !(artifact{asset.URL, asset.Digest[len("sha256:"):], asset.Size}).valid() {
				t.Fatal("invalid pinned asset")
			}
		}
	}
	if ver, ok := parseDriverCUDA("| NVIDIA-SMI 595.95  Driver Version: 595.95  CUDA Version: 13.2 |"); !ok || ver != [2]int{13, 2} {
		t.Fatalf("parseDriverCUDA = (%v, %v)", ver, ok)
	}
	if selectedBackend("b12974-cuda-13.5") != "CUDA" || selectedBackend("b99999-cuda-14.0") != "CUDA" {
		t.Fatal("selectedBackend did not recognize dynamic CUDA versions")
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
