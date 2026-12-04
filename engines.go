package main

import (
	"archive/zip"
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

func (r release) packages(backend string) []releaseAsset {
	var selected []releaseAsset
	for _, asset := range r.Assets {
		if asset.Name == "llama-"+r.Tag+"-bin-win-"+backend+"-x64.zip" {
			selected = append(selected, asset)
			break
		}
	}
	if strings.HasPrefix(backend, "cuda-") && len(selected) > 0 {
		for _, asset := range r.Assets {
			if asset.Name == "cudart-llama-bin-win-"+backend+"-x64.zip" {
				return append(selected, asset)
			}
		}
		return nil
	}
	return selected
}

type cudaCandidate struct {
	backend string
	version [2]int
	assets  []releaseAsset
}

func (r release) cudaCandidates() []cudaCandidate {
	prefix := "llama-" + r.Tag + "-bin-win-cuda-"
	const suffix = "-x64.zip"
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
		assets := r.packages(backend)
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

func (r release) resolveBackend(family string, maxCUDA [2]int, hasMaxCUDA bool) (string, []releaseAsset, []string) {
	if family != "cuda" {
		return family, r.packages(family), nil
	}
	candidates := r.cudaCandidates()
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

func (a app) engine(id string) (string, error) {
	if !versionName.MatchString(id) {
		return "", errors.New("invalid engine version")
	}
	path := a.path("engines", id, "llama-server.exe")
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("engine %s: %w", id, err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("invalid llama-server.exe")
	}
	return path, nil
}

func (a app) update(tag string) error {
	if runtime.GOARCH != "amd64" {
		return errors.New("managed engine packages require Windows x64")
	}
	s, err := a.settings()
	if err != nil {
		return err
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
	return errors.New("no matching official Windows x64 release assets found")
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
	fmt.Println(styled(os.Stdout, cyan, "Extracting engine..."))
	for _, pkg := range downloads {
		if err := extractZip(pkg.path, staging); err != nil {
			return err
		}
	}
	// Some releases wrap their binaries in one directory.
	var binary string
	err = filepath.WalkDir(staging, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), "llama-server.exe") {
			if binary != "" {
				return errors.New("engine archive contains multiple llama-server.exe files")
			}
			binary = path
		}
		return nil
	})
	if err != nil {
		return err
	}
	if binary == "" {
		return errors.New("engine archive contains no llama-server.exe")
	}
	binDir := filepath.Dir(binary)

	if binDir != staging {
		entries, err := os.ReadDir(staging)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if strings.EqualFold(filepath.Ext(entry.Name()), ".dll") {
				if err := os.Rename(filepath.Join(staging, entry.Name()), filepath.Join(binDir, entry.Name())); err != nil {
					return err
				}
			}
		}
	}
	fmt.Println(styled(os.Stdout, cyan, "Verifying engine..."))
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
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, int64(entry.UncompressedSize64)+1))
	return errors.Join(err, out.Close())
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
