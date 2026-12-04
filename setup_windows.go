package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

const bootstrapTag = "b12974"
const bootstrapURL = "https://github.com/ggml-org/llama.cpp/releases/download/" + bootstrapTag + "/"

var bootstrapRelease = release{Tag: bootstrapTag, Assets: []releaseAsset{
	pinnedAsset("llama-b12974-bin-win-cpu-x64.zip", "d9b2812c0f8e92608e7658ad890aab0025e7265457950c8d04452b3610c9b044", 25598869),
	pinnedAsset("llama-b12974-bin-win-vulkan-x64.zip", "ea56fbda61c95ec5a139d9eb309c799ae4f7bbc016c80e1fbf3c158af86c8eb9", 38599402),
	pinnedAsset("llama-b12974-bin-win-cuda-12.4-x64.zip", "7a20f8becceb229d5f3d7b1862cbfeba0966b566da084735d747f9fab5efe8d5", 375547515),
	pinnedAsset("cudart-llama-bin-win-cuda-12.4-x64.zip", "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6", 391443627),
	pinnedAsset("llama-b12974-bin-win-cuda-13.5-x64.zip", "e86ef731b078db3171dedf916c7927dfc77a59addac2ee51982bfcca80a01a70", 234761108),
	pinnedAsset("cudart-llama-bin-win-cuda-13.5-x64.zip", "c2bf4cc202bfbaaa7a0b75f5082457c3811326947bb216059b72839d844e9cba", 426314199),
}}

func pinnedAsset(name, hash string, size int64) releaseAsset {
	return releaseAsset{Name: name, URL: bootstrapURL + name, Digest: "sha256:" + hash, Size: size}
}

func backendFamily(requested, engine string) (string, error) {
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

func (a app) setup(requested string) error {
	if runtime.GOARCH != "amd64" {
		return errors.New("managed engine packages require Windows x64")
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
	backend, assets, available := bootstrapRelease.resolveBackend(family, maxCUDA, hasMaxCUDA)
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
	if backend != "cpu" {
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

func (a app) selectEngine(s settings, id string) error {
	if s.Engine == id {
		return nil
	}
	s.Previous, s.Engine = s.Engine, id
	return writeJSON(a.path("config", "settings.json"), s)
}

func engineDirectoryRemovable(path string) error {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := syscall.GetFileAttributes(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attrs&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return fmt.Errorf("unsetup can only remove ordinary folders: %s", path)
	}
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

func engineLaunchError(binary string, err error) error {
	var exitErr interface{ ExitCode() int }
	if errors.As(err, &exitErr) && uint32(exitErr.ExitCode()) == 0xc0000135 {
		for _, dll := range []string{"msvcp140.dll", "vcruntime140.dll", "vcruntime140_1.dll"} {
			_, local := os.Stat(filepath.Join(filepath.Dir(binary), dll))
			_, system := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", dll))
			if errors.Is(local, os.ErrNotExist) && errors.Is(system, os.ErrNotExist) {
				return fmt.Errorf("Microsoft Visual C++ x64 runtime is missing (%s). Install it once from https://aka.ms/vc14/vc_redist.x64.exe and retry", dll)
			}
		}
	}
	return fmt.Errorf("llama-server --help failed: %w", err)
}
