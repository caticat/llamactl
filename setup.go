package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const bootstrapTag = "b12974"
const bootstrapURL = "https://github.com/ggml-org/llama.cpp/releases/download/" + bootstrapTag + "/"

var bootstrapRelease = release{Tag: bootstrapTag, Assets: []releaseAsset{
	// Windows x64
	pinnedAsset("llama-b12974-bin-win-cpu-x64.zip", "d9b2812c0f8e92608e7658ad890aab0025e7265457950c8d04452b3610c9b044", 25598869),
	pinnedAsset("llama-b12974-bin-win-vulkan-x64.zip", "ea56fbda61c95ec5a139d9eb309c799ae4f7bbc016c80e1fbf3c158af86c8eb9", 38599402),
	pinnedAsset("llama-b12974-bin-win-cuda-12.4-x64.zip", "7a20f8becceb229d5f3d7b1862cbfeba0966b566da084735d747f9fab5efe8d5", 375547515),
	pinnedAsset("cudart-llama-bin-win-cuda-12.4-x64.zip", "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6", 391443627),
	pinnedAsset("llama-b12974-bin-win-cuda-13.5-x64.zip", "e86ef731b078db3171dedf916c7927dfc77a59addac2ee51982bfcca80a01a70", 234761108),
	pinnedAsset("cudart-llama-bin-win-cuda-13.5-x64.zip", "c2bf4cc202bfbaaa7a0b75f5082457c3811326947bb216059b72839d844e9cba", 426314199),
	// Ubuntu LTS x64
	pinnedAsset("llama-b12974-bin-ubuntu-x64.tar.gz", "18cf2a2d5769be73dda409fb557be9ed1c5c206392534f2560081aea6324ddf9", 23770802),
	pinnedAsset("llama-b12974-bin-ubuntu-vulkan-x64.tar.gz", "515f81dbd6ab171bb9b48fe6d7b00d6e18298514be3d28d826bfc62c5083e261", 36502505),
	pinnedAsset("llama-b12974-bin-ubuntu-cuda-12.8-x64.tar.gz", "5e2bba2bc562d7585f58f2fc1fee0a97c0fe484d23b776639b9a5e95b0147414", 229761719),
	pinnedAsset("cudart-llama-b12974-bin-ubuntu-cuda-12.8-x64.tar.gz", "3790e49b57522039651dde27bf9ec65606d381fb67519c74318b41cca2eaba0f", 594373751),
	pinnedAsset("llama-b12974-bin-ubuntu-cuda-13.5-x64.tar.gz", "2084a604ecc74c5b54b708c612bf028bad39ede1d75af3fc44915e7fc58eece8", 233673790),
	pinnedAsset("cudart-llama-b12974-bin-ubuntu-cuda-13.5-x64.tar.gz", "8c1b2568d43e8526a24d9ec40ecb737053c53c63dd19321fe79e374b118d4fa4", 444078934),
	// macOS (Apple Silicon Metal & Intel x64)
	pinnedAsset("llama-b12974-bin-macos-arm64.tar.gz", "b266784179d9528b05762fa2b1721fddd9d928eddca3c4a8e6b10b6ead57dbdc", 17065971),
	pinnedAsset("llama-b12974-bin-macos-x64.tar.gz", "b4cb2590edf4cd8b6dd5a7720c3a6c8889c4f2fe9a6a29d8837a3fe76d45bec9", 12778096),
}}

func pinnedAsset(name, hash string, size int64) releaseAsset {
	return releaseAsset{Name: name, URL: bootstrapURL + name, Digest: "sha256:" + hash, Size: size}
}

func supportedEnginePlatform(goos, goarch string) bool {
	switch goos {
	case "windows", "linux":
		return goarch == "amd64"
	case "darwin":
		return goarch == "arm64" || goarch == "amd64"
	default:
		return false
	}
}

func backendFamilyFor(goos, goarch, requested, engine string) (string, error) {
	if goos == "darwin" {
		if requested == "" {
			if goarch == "arm64" {
				return "metal", nil
			}
			return "cpu", nil
		}
		switch requested {
		case "metal":
			if goarch == "arm64" {
				return "metal", nil
			}
			return "cpu", nil
		case "cpu":
			if goarch == "arm64" {
				return "metal", nil
			}
			return "cpu", nil
		default:
			return "", errors.New("backend on macOS must be metal or cpu")
		}
	}
	if requested == "" {
		switch selectedBackend(engine) {
		case "CUDA":
			requested = "cuda"
		case "Vulkan":
			requested = "vulkan"
		default:
			requested = "cpu"
		}
	}
	switch requested {
	case "cpu", "vulkan", "cuda":
		return requested, nil
	default:
		return "", errors.New("backend must be cpu, vulkan or cuda")
	}
}

func backendFamily(requested, engine string) (string, error) {
	return backendFamilyFor(runtime.GOOS, runtime.GOARCH, requested, engine)
}

func (a app) setup(requested string) error {
	if !supportedEnginePlatform(runtime.GOOS, runtime.GOARCH) {
		return fmt.Errorf("managed engine packages are not supported on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	family, err := backendFamily(requested, s.Engine)
	if err != nil {
		return err
	}
	var maxCUDA [2]int
	var hasMaxCUDA bool
	if family == "cuda" {
		maxCUDA, hasMaxCUDA = driverCUDAVersion()
	}
	backend, assets, available := bootstrapRelease.resolveBackendFor(runtime.GOOS, runtime.GOARCH, family, maxCUDA, hasMaxCUDA)
	if len(assets) == 0 {
		if len(available) > 0 && hasMaxCUDA {
			return fmt.Errorf("no CUDA package compatible with driver CUDA %d.%d (available: %s); update your NVIDIA driver", maxCUDA[0], maxCUDA[1], strings.Join(available, ", "))
		}
		return errors.New("no matching bootstrap engine package found")
	}
	id, err := a.installedBackend(s.Engine, backend)
	if err != nil {
		return err
	}
	if id == "" {
		id = bootstrapTag + "-" + backend
		if err := a.installEngine(id, assets); err != nil {
			return err
		}
	} else {
		fmt.Println("Using installed engine:", id)
	}
	exe, err := a.engine(id)
	if err != nil {
		return err
	}
	if err := probeEngine(exe); err != nil {
		return err
	}
	if backend != "cpu" && backend != "metal" {
		output, err := readTool(exe, "--list-devices")
		if err != nil || !hasGPUDevice(output) {
			return fmt.Errorf("%s found no compatible GPU device; check the installed driver or run setup --backend cpu", backend)
		}
	}
	if err := a.selectEngine(s, id); err != nil {
		return err
	}
	success("Engine ready: " + id)
	fmt.Printf("%s %s\n", styled(os.Stdout, dim, "Data:"), styled(os.Stdout, dim, a.root))
	return nil
}

func (a app) installedBackend(selected, backend string) (string, error) {
	suffix := "-" + backend
	if strings.HasSuffix(selected, suffix) {
		if _, err := a.engine(selected); err == nil {
			return selected, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	entries, err := os.ReadDir(a.path("engines"))
	if err != nil {
		return "", err
	}
	var candidate string
	var stamp int64
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || !versionName.MatchString(name) || !strings.HasSuffix(name, suffix) {
			continue
		}
		exe, err := a.engine(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		info, err := os.Stat(exe)
		if err != nil {
			return "", err
		}
		if candidate == "" || info.ModTime().UnixNano() > stamp {
			candidate = name
			stamp = info.ModTime().UnixNano()
		}
	}
	return candidate, nil
}

func hasGPUDevice(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		if deviceMemoryPattern.MatchString(strings.TrimRight(line, "\r ")) {
			return true
		}
	}
	return false
}

func isManagedUnder(target, root string) bool {
	if target == "" {
		return false
	}
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func managedEngineFolder(target, enginesDir string) string {
	if !isManagedUnder(target, enginesDir) {
		return ""
	}
	rel, err := filepath.Rel(enginesDir, target)
	if err != nil || rel == "." {
		return ""
	}
	name, _, _ := strings.Cut(rel, string(os.PathSeparator))
	return name
}

func (a app) pruneEngines(s settings) {
	enginesDir := a.path("engines")
	keep := map[string]bool{}
	add := func(folder string) {
		if folder != "" {
			keep[folder] = true
		}
	}
	if s.Engine != "" && !externalEngine(s.Engine) {
		add(s.Engine)
	}
	if s.Previous != "" && !externalEngine(s.Previous) {
		add(s.Previous)
	}
	if running, state, err := a.isRunning(); err == nil && running && state.Engine != "" && !externalEngine(state.Engine) {
		add(state.Engine)
	}
	if s.Strata != nil {
		add(managedEngineFolder(s.Strata.Directory, enginesDir))
	}
	if s.PreviousStrata != nil {
		add(managedEngineFolder(s.PreviousStrata.Directory, enginesDir))
	}
	if s.Basalt != nil {
		add(managedEngineFolder(s.Basalt.Executable, enginesDir))
	}
	if s.PreviousBasalt != nil {
		add(managedEngineFolder(s.PreviousBasalt.Executable, enginesDir))
	}
	if s.Basalt != nil || s.PreviousBasalt != nil {
		keep["uv-0.13.13"] = true
	}
	entries, err := os.ReadDir(enginesDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if keep[name] || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(enginesDir, name)
		if err := engineDirectoryRemovable(path); err != nil {
			continue
		}
		if err := os.RemoveAll(path); err != nil {
			warning(err.Error())
		}
	}
}

func (a app) selectEngine(s settings, id string) error {
	if s.Engine == id {
		return nil
	}
	s.Previous, s.Engine = s.Engine, id
	if err := writeJSON(a.path("config", "settings.json"), s); err != nil {
		return err
	}
	a.pruneEngines(s)
	return nil
}

func (a app) unsetup(yes bool) error {
	dir := a.path("engines")
	if err := engineDirectoryRemovable(a.path("cache")); err != nil {
		return err
	}
	folders := []string{dir, a.path("cache", "engines"), a.path("cache", "cuda")}
	for _, folder := range folders {
		if err := engineDirectoryRemovable(folder); err != nil {
			return err
		}
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	if !yes && !confirm(fmt.Sprintf("Stop the Router and remove all engines in %s?", dir)) {
		return errors.New("engine removal declined")
	}
	if err := a.stop(); err != nil {
		return err
	}
	s.Engine, s.Previous = "", ""
	if s.Basalt != nil && (isManagedUnder(s.Basalt.Executable, dir) || isManagedUnder(s.Basalt.Python, dir)) {
		s.Basalt = nil
	}
	if s.PreviousBasalt != nil && (isManagedUnder(s.PreviousBasalt.Executable, dir) || isManagedUnder(s.PreviousBasalt.Python, dir)) {
		s.PreviousBasalt = nil
	}
	if s.Strata != nil && isManagedUnder(s.Strata.Directory, dir) {
		s.Strata = nil
	}
	if s.PreviousStrata != nil && isManagedUnder(s.PreviousStrata.Directory, dir) {
		s.PreviousStrata = nil
	}
	if err := writeJSON(a.path("config", "settings.json"), s); err != nil {
		return err
	}
	for _, folder := range folders {
		if err := os.RemoveAll(folder); err != nil {
			return err
		}
	}
	// Earlier versions shared the partial-download folder with models.
	for _, asset := range bootstrapRelease.Assets {
		hash, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if !ok {
			continue
		}
		if err := os.Remove(a.path("cache", hash+".part")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	success("Engines removed. Models, settings and key are kept in " + a.root)
	return nil
}
