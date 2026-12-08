package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const releasesAPI = "https://api.github.com/repos/ggml-org/llama.cpp/releases"

var versionName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,90}$")

type releaseAsset struct {
	Name   string
	URL    string `json:"browser_download_url"`
	Digest string
	Size   int64
}

type release struct {
	Tag    string `json:"tag_name"`
	Assets []releaseAsset
}

func (r release) packagesFor(goos, goarch, backend string) []releaseAsset {
	var mainName, cudartName string
	switch {
	case goos == "windows" && goarch == "amd64":
		mainName = "llama-" + r.Tag + "-bin-win-" + backend + "-x64.zip"
		if strings.HasPrefix(backend, "cuda-") {
			cudartName = "cudart-llama-bin-win-" + backend + "-x64.zip"
		}
	case goos == "linux" && goarch == "amd64":
		if backend == "cpu" {
			mainName = "llama-" + r.Tag + "-bin-ubuntu-x64.tar.gz"
		} else {
			mainName = "llama-" + r.Tag + "-bin-ubuntu-" + backend + "-x64.tar.gz"
		}
		if strings.HasPrefix(backend, "cuda-") {
			cudartName = "cudart-llama-" + r.Tag + "-bin-ubuntu-" + backend + "-x64.tar.gz"
		}
	case goos == "darwin" && goarch == "arm64":
		mainName = "llama-" + r.Tag + "-bin-macos-arm64.tar.gz"
	case goos == "darwin" && goarch == "amd64":
		mainName = "llama-" + r.Tag + "-bin-macos-x64.tar.gz"
	default:
		return nil
	}
	var selected []releaseAsset
	for _, asset := range r.Assets {
		if asset.Name == mainName {
			selected = append(selected, asset)
			break
		}
	}
	if cudartName != "" && len(selected) > 0 {
		for _, asset := range r.Assets {
			if asset.Name == cudartName {
				return append(selected, asset)
			}
		}
		return nil
	}
	return selected
}

func (r release) packages(backend string) []releaseAsset {
	return r.packagesFor(runtime.GOOS, runtime.GOARCH, backend)
}

type cudaCandidate struct {
	backend string
	version [2]int
	assets  []releaseAsset
}

func (r release) cudaCandidatesFor(goos, goarch string) []cudaCandidate {
	var prefix, suffix string
	switch {
	case goos == "windows" && goarch == "amd64":
		prefix = "llama-" + r.Tag + "-bin-win-cuda-"
		suffix = "-x64.zip"
	case goos == "linux" && goarch == "amd64":
		prefix = "llama-" + r.Tag + "-bin-ubuntu-cuda-"
		suffix = "-x64.tar.gz"
	default:
		return nil
	}
	var list []cudaCandidate
	for _, asset := range r.Assets {
		if !strings.HasPrefix(asset.Name, prefix) || !strings.HasSuffix(asset.Name, suffix) {
			continue
		}
		verText := strings.TrimSuffix(strings.TrimPrefix(asset.Name, prefix), suffix)
		ver, ok := parseCUDAVersion(verText)
		if !ok {
			continue
		}
		backend := "cuda-" + verText
		assets := r.packagesFor(goos, goarch, backend)
		if len(assets) == 2 {
			list = append(list, cudaCandidate{backend: backend, version: ver, assets: assets})
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].version[0] != list[j].version[0] {
			return list[i].version[0] > list[j].version[0]
		}
		return list[i].version[1] > list[j].version[1]
	})
	return list
}

func (r release) resolveBackendFor(goos, goarch, family string, maxCUDA [2]int, hasMaxCUDA bool) (string, []releaseAsset, []string) {
	if family != "cuda" {
		return family, r.packagesFor(goos, goarch, family), nil
	}
	candidates := r.cudaCandidatesFor(goos, goarch)
	if len(candidates) == 0 {
		return "", nil, nil
	}
	available := make([]string, len(candidates))
	for i, c := range candidates {
		available[i] = c.backend
	}
	if !hasMaxCUDA {
		// Without driver info, pick the lowest CUDA version for widest compatibility.
		pick := candidates[len(candidates)-1]
		return pick.backend, pick.assets, available
	}
	for _, c := range candidates {
		if cudaLessOrEqual(c.version, maxCUDA) {
			return c.backend, c.assets, available
		}
	}
	return "", nil, available
}

func (r release) resolveBackend(family string, maxCUDA [2]int, hasMaxCUDA bool) (string, []releaseAsset, []string) {
	return r.resolveBackendFor(runtime.GOOS, runtime.GOARCH, family, maxCUDA, hasMaxCUDA)
}

func (a app) rollback() error {
	s, err := a.settings()
	if err != nil {
		return err
	}
	if s.Previous == "" {
		return errors.New("no preceding engine")
	}
	if s.Previous == s.Engine && s.Engine == strataEngine {
		if s.PreviousStrata == nil {
			return errors.New("no preceding engine")
		}
		if err := s.PreviousStrata.validate(); err != nil {
			return err
		}
		s.Strata, s.PreviousStrata = s.PreviousStrata, s.Strata
		if err := writeJSON(a.path("config", "settings.json"), s); err != nil {
			return err
		}
		success("Rolled back Strata to " + filepath.Base(s.Strata.Directory) + " (restart a running Router to use it)")
		return nil
	}
	if s.Previous == s.Engine && s.Engine == basaltEngine {
		if s.PreviousBasalt == nil {
			return errors.New("no preceding engine")
		}
		if err := s.PreviousBasalt.validate(); err != nil {
			return err
		}
		s.Basalt, s.PreviousBasalt = s.PreviousBasalt, s.Basalt
		if err := writeJSON(a.path("config", "settings.json"), s); err != nil {
			return err
		}
		success("Rolled back Basalt to " + filepath.Base(filepath.Dir(filepath.Dir(s.Basalt.Executable))) + " (restart a running Router to use it)")
		return nil
	}
	if _, err := a.engine(s.Previous); err != nil {
		return err
	}
	s.Engine, s.Previous = s.Previous, s.Engine
	if err := writeJSON(a.path("config", "settings.json"), s); err != nil {
		return err
	}
	success("Rolled back engine to " + s.Engine + " (restart a running Router to use it)")
	return nil
}

func (a app) engine(id string) (string, error) {
	if id == strataEngine {
		s, err := a.settings()
		if err != nil {
			return "", err
		}
		if err := s.Strata.validate(); err != nil {
			return "", err
		}
		return s.Strata.python(), nil
	}
	if id == basaltEngine {
		s, err := a.settings()
		if err != nil {
			return "", err
		}
		if err := a.validateBasalt(s); err != nil {
			return "", err
		}
		return s.Basalt.Executable, nil
	}
	if !versionName.MatchString(id) {
		return "", errors.New("invalid engine version")
	}
	path := a.path("engines", id, serverBinaryName())
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("engine %s: %w", id, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("invalid %s", serverBinaryName())
	}
	return path, nil
}

func (a app) update(tag string) error {
	if !supportedEnginePlatform(runtime.GOOS, runtime.GOARCH) {
		return fmt.Errorf("managed engine packages are not supported on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	if s.Engine == strataEngine {
		return a.updateStrata(tag)
	}
	if s.Engine == basaltEngine {
		return a.updateBasalt(tag)
	}
	family, err := backendFamily("", s.Engine)
	if err != nil {
		return err
	}
	var maxCUDA [2]int
	var hasMaxCUDA bool
	if family == "cuda" {
		maxCUDA, hasMaxCUDA = driverCUDAVersion()
	}
	var releases []release
	if tag != "" {
		if !versionName.MatchString(tag) {
			return errors.New("invalid release tag")
		}
		var r release
		if err := getJSON(releasesAPI+"/tags/"+tag, &r); err != nil {
			return err
		}
		releases = []release{r}
	} else {
		if err := getJSON(releasesAPI+"?per_page=20", &releases); err != nil {
			return err
		}
	}
	var incompatibleAvailable []string
	for _, r := range releases {
		backend, assets, available := r.resolveBackend(family, maxCUDA, hasMaxCUDA)
		if len(assets) == 0 {
			if len(available) > 0 && len(incompatibleAvailable) == 0 {
				incompatibleAvailable = available
			}
			continue
		}
		id := r.Tag + "-" + backend
		if !versionName.MatchString(id) {
			return errors.New("invalid engine ID")
		}
		if err := a.installEngine(id, assets); err != nil {
			return err
		}
		if err := a.selectEngine(s, id); err != nil {
			return err
		}
		success("Selected " + id + " (restart a running Router to use it)")
		return nil
	}
	if len(incompatibleAvailable) > 0 && hasMaxCUDA {
		return fmt.Errorf("no CUDA release package compatible with driver CUDA %d.%d (available: %s); update your NVIDIA driver", maxCUDA[0], maxCUDA[1], strings.Join(incompatibleAvailable, ", "))
	}
	return errors.New("no matching official release assets found for this platform")
}

func isSharedLib(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".dll") || strings.HasSuffix(lower, ".dylib") || strings.HasSuffix(lower, ".so") || strings.Contains(lower, ".so.")
}

func (a app) installEngine(id string, assets []releaseAsset) error {
	if _, err := a.engine(id); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	staging, err := os.MkdirTemp(a.path("engines"), ".staging-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	cache := a.path("cache", "engines")
	if err := os.MkdirAll(cache, 0700); err != nil {
		return err
	}
	var downloads []packageDownload
	seen := map[string]bool{}
	for _, asset := range assets {
		hash, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if !ok {
			return errors.New("release asset has no SHA-256")
		}
		art := artifact{asset.URL, hash, asset.Size}
		if !art.valid() {
			return errors.New("invalid release asset integrity metadata")
		}
		partName := strings.ToLower(hash) + ".part"
		part := filepath.Join(cache, partName)
		// Preserve progress from versions that used the model cache directory.
		if _, err := os.Stat(part); errors.Is(err, os.ErrNotExist) {
			legacy := a.path("cache", partName)
			if info, err := os.Lstat(legacy); err == nil && info.Mode().IsRegular() {
				if err := os.Rename(legacy, part); err != nil {
					return err
				}
			}
		}
		if seen[part] {
			return errors.New("duplicate package digest")
		}
		seen[part] = true
		downloads = append(downloads, packageDownload{art, part, asset.Name})
	}
	if err := fetchPackages(downloads); err != nil {
		return err
	}
	fmt.Println(styled(os.Stdout, cyan, tr("Extracting engine...", "正在解压引擎...")))
	for _, pkg := range downloads {
		if err := extractArchive(pkg.path, pkg.name, staging); err != nil {
			return err
		}
	}
	// Some releases wrap their binaries in one directory.
	wantBin := serverBinaryName()
	var binary string
	err = filepath.WalkDir(staging, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), wantBin) {
			if binary != "" {
				return fmt.Errorf("engine archive contains multiple %s files", wantBin)
			}
			binary = path
		}
		return nil
	})
	if err != nil {
		return err
	}
	if binary == "" {
		return fmt.Errorf("engine archive contains no %s", wantBin)
	}
	binDir := filepath.Dir(binary)

	if binDir != staging {
		err = filepath.WalkDir(staging, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Dir(path) == binDir {
				return err
			}
			if isSharedLib(d.Name()) {
				target := filepath.Join(binDir, d.Name())
				if _, statErr := os.Lstat(target); errors.Is(statErr, os.ErrNotExist) {
					if err := os.Rename(path, target); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	fmt.Println(styled(os.Stdout, cyan, tr("Verifying engine...", "正在校验引擎...")))
	if err := probeEngine(binary); err != nil {
		return err
	}
	dst := a.path("engines", id)
	if _, err := os.Lstat(dst); err == nil {
		if err := os.RemoveAll(dst); err != nil {
			return err
		}
	}
	if err := renameDirWithRetry(binDir, dst); err != nil {
		return err
	}
	for _, pkg := range downloads {
		if err := os.Remove(pkg.path); err != nil {
			warning(err.Error())
		}
	}
	return nil
}

func probeEngine(binary string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "--help")
	cmd.Dir = filepath.Dir(binary)
	cmd.Env = os.Environ()
	configureEngineEnv(cmd, binary)
	hideConsoleWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return engineLaunchError(binary, err)
	}
	for _, flag := range []string{"--models-dir", "--models-preset", "--models-max", "--api-key-file", "--fit", "--offline"} {
		if !strings.Contains(string(out), flag) {
			return fmt.Errorf("engine does not advertise %s", flag)
		}
	}
	return nil
}

func extractArchive(path, name, dst string) error {
	if strings.HasSuffix(strings.ToLower(name), ".tar.gz") || strings.HasSuffix(strings.ToLower(name), ".tgz") {
		return extractTarGz(path, dst)
	}
	return extractZip(path, dst)
}

func extractZip(path, dst string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	var remaining uint64 = 4 << 30
	for _, entry := range z.File {
		name := strings.TrimSuffix(entry.Name, "/")
		local, err := filepath.Localize(name)
		if err != nil || !filepath.IsLocal(local) || strings.ContainsAny(name, "\\:") {
			return fmt.Errorf("unsafe archive path %q", entry.Name)
		}
		target := filepath.Join(dst, local)
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > remaining {
			return errors.New("invalid archive entry or extracted size limit")
		}
		remaining -= entry.UncompressedSize64
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		if err := extractEntry(entry, target); err != nil {
			return err
		}
	}
	return nil
}

func extractEntry(entry *zip.File, path string) error {
	in, err := entry.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	mode := os.FileMode(0600)
	if entry.Mode()&0111 != 0 {
		mode = 0700
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, int64(entry.UncompressedSize64)+1))
	return errors.Join(err, out.Close())
}

func extractTarGz(path, dst string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var remaining int64 = 4 << 30
	absDst, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(strings.TrimSuffix(hdr.Name, "/"), "./")
		if name == "" || name == "." {
			continue
		}
		local, err := filepath.Localize(name)
		if err != nil || !filepath.IsLocal(local) || strings.ContainsAny(name, "\\:") {
			return fmt.Errorf("unsafe archive path %q", hdr.Name)
		}
		target := filepath.Join(dst, local)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || hdr.Size > remaining {
				return errors.New("invalid archive entry or extracted size limit")
			}
			remaining -= hdr.Size
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			mode := os.FileMode(0600)
			if hdr.Mode&0111 != 0 {
				mode = 0700
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, io.LimitReader(tr, hdr.Size+1))
			if err := errors.Join(copyErr, out.Close()); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if filepath.IsAbs(hdr.Linkname) {
				return fmt.Errorf("unsafe symlink target %q", hdr.Linkname)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(target), hdr.Linkname))
			absResolved, err := filepath.Abs(resolved)
			if err != nil || (absResolved != absDst && !strings.HasPrefix(absResolved, absDst+string(os.PathSeparator))) {
				return fmt.Errorf("unsafe symlink target %q", hdr.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		}
	}
	return nil
}

type packageDownload struct {
	artifact artifact
	path     string
	name     string
}

func fetchPackages(packages []packageDownload) error {
	const limit = 2
	if len(packages) == 0 {
		return errors.New("no release packages")
	}
	var total int64
	for _, pkg := range packages {
		total += pkg.artifact.Size
		fmt.Printf("  %s (%d MiB)\n", pkg.name, pkg.artifact.Size>>20)
	}
	fmt.Printf("Downloading %d package(s), up to %d at once\n", len(packages), min(len(packages), limit))
	meter := newTransferMeter(0, total)
	defer meter.finish()
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	jobs := make(chan packageDownload, len(packages))
	for _, pkg := range packages {
		jobs <- pkg
	}
	close(jobs)
	var workers sync.WaitGroup
	for range min(limit, len(packages)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for pkg := range jobs {
				if ctx.Err() != nil {
					return
				}
				if err := pkg.artifact.fetchWithMeter(ctx, pkg.path, meter); err != nil {
					cancel(fmt.Errorf("%s: %w", pkg.name, err))
					return
				}
			}
		}()
	}
	workers.Wait()
	return context.Cause(ctx)
}
