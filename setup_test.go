package main

import (
	"os"
	"testing"
)

func TestBootstrapPackages(t *testing.T) {
	for _, tc := range []struct {
		goos, goarch                   string
		requested, family, wantBackend string
		maxCUDA                        [2]int
		hasMaxCUDA                     bool
		count                          int
	}{
		{"windows", "amd64", "", "cpu", "cpu", [2]int{}, false, 1},
		{"windows", "amd64", "vulkan", "vulkan", "vulkan", [2]int{}, false, 1},
		{"windows", "amd64", "cuda", "cuda", "cuda-12.4", [2]int{}, false, 2},
		{"windows", "amd64", "cuda", "cuda", "cuda-12.4", [2]int{13, 2}, true, 2},
		{"windows", "amd64", "cuda", "cuda", "cuda-13.5", [2]int{13, 5}, true, 2},
		{"windows", "amd64", "cuda", "cuda", "cuda-13.5", [2]int{14, 0}, true, 2},
		{"windows", "amd64", "cuda", "cuda", "", [2]int{12, 0}, true, 0},
		{"linux", "amd64", "", "cpu", "cpu", [2]int{}, false, 1},
		{"linux", "amd64", "vulkan", "vulkan", "vulkan", [2]int{}, false, 1},
		{"linux", "amd64", "cuda", "cuda", "cuda-12.8", [2]int{}, false, 2},
		{"linux", "amd64", "cuda", "cuda", "cuda-12.8", [2]int{13, 2}, true, 2},
		{"linux", "amd64", "cuda", "cuda", "cuda-13.5", [2]int{13, 5}, true, 2},
		{"darwin", "arm64", "", "metal", "metal", [2]int{}, false, 1},
		{"darwin", "amd64", "", "cpu", "cpu", [2]int{}, false, 1},
	} {
		family, err := backendFamilyFor(tc.goos, tc.goarch, tc.requested, "")
		if err != nil || family != tc.family {
			t.Fatalf("%s/%s family = %q, err = %v", tc.goos, tc.goarch, family, err)
		}
		backend, assets, _ := bootstrapRelease.resolveBackendFor(tc.goos, tc.goarch, family, tc.maxCUDA, tc.hasMaxCUDA)
		if backend != tc.wantBackend || len(assets) != tc.count {
			t.Fatalf("%s/%s resolveBackend(%q, %v, %v) = (%q, %d assets), want (%q, %d)",
				tc.goos, tc.goarch, family, tc.maxCUDA, tc.hasMaxCUDA, backend, len(assets), tc.wantBackend, tc.count)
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
	if selectedBackend("b12974-cuda-13.5") != "CUDA" || selectedBackend("b12974-metal") != "Metal" {
		t.Fatal("selectedBackend did not recognize CUDA/Metal versions")
	}
	for _, tc := range []struct {
		goos, goarch, want string
	}{
		{"windows", "amd64", "llamactl-v0.5.0-windows-x64.zip"},
		{"linux", "amd64", "llamactl-v0.5.0-ubuntu-x64.tar.gz"},
		{"darwin", "arm64", "llamactl-v0.5.0-macos-arm64.tar.gz"},
		{"darwin", "amd64", "llamactl-v0.5.0-macos-x64.tar.gz"},
	} {
		got, err := cliPackageName("v0.5.0", tc.goos, tc.goarch)
		if err != nil || got != tc.want {
			t.Fatalf("cliPackageName(%s/%s) = (%q, %v), want %q", tc.goos, tc.goarch, got, err, tc.want)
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

func TestPruneEnginesKeepsCurrentAndPreviousOnly(t *testing.T) {
	a := newTestApp(t)
	for _, name := range []string{"b100-cuda-12.4", "b200-cuda-12.4", "b300-cuda-12.4", "strata-0.2.28", "strata-0.2.29", "uv-0.13.13"} {
		if err := os.MkdirAll(a.path("engines", name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	s := settings{
		Engine:   "b300-cuda-12.4",
		Previous: "b200-cuda-12.4",
		Port:     8080,
		Strata:   &strataSettings{Directory: a.path("engines", "strata-0.2.29"), Profile: "C:\\p.json"},
	}
	a.pruneEngines(s)
	for _, kept := range []string{"b300-cuda-12.4", "b200-cuda-12.4", "strata-0.2.29"} {
		if _, err := os.Stat(a.path("engines", kept)); err != nil {
			t.Fatalf("expected %s to be kept: %v", kept, err)
		}
	}
	for _, pruned := range []string{"b100-cuda-12.4", "strata-0.2.28", "uv-0.13.13"} {
		if _, err := os.Stat(a.path("engines", pruned)); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be pruned, stat err = %v", pruned, err)
		}
	}
}
