package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

//go:embed recommendations.json
var bundledRecommendations []byte

var catalogURL = "https://raw.githubusercontent.com/caticat/llamactl/main/recommendations.json"
var catalogMaxAge = 7 * 24 * time.Hour
var autoRefreshTimeout = 3 * time.Second

const mib = 1 << 20

type modelCandidate struct {
	Repo  string `json:"repo"`
	File  string `json:"file"`
	Bytes uint64 `json:"bytes"`
	Tag   string `json:"tag,omitempty"`
}

func (m modelCandidate) category() (label, color string) {
	switch strings.ToLower(m.Tag) {
	case "reasoning":
		return "Reasoning", magenta
	case "coding":
		return "Coding", yellow
	default:
		return "General", green
	}
}

type modelCatalog struct {
	Schema   int              `json:"schema"`
	Revision int              `json:"revision"`
	Models   []modelCandidate `json:"models"`
}

func (catalog modelCatalog) validate() error {
	if catalog.Schema != 1 || catalog.Revision < 1 || len(catalog.Models) == 0 || len(catalog.Models) > 100 {
		return errors.New("unsupported or invalid recommendation catalog")
	}
	seen := make(map[string]bool)
	for _, model := range catalog.Models {
		id := strings.ToLower(model.Repo + "/" + model.File)
		if !repoPattern.MatchString(model.Repo) || !versionName.MatchString(model.File) ||
			validateFilename(model.File) != nil || model.Bytes < 1 || model.Bytes > 1<<40 || seen[id] {
			return errors.New("invalid or duplicate recommendation catalog entry")
		}
		seen[id] = true
	}
	return nil
}

func fetchCatalog(timeout time.Duration) (modelCatalog, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", catalogURL, nil)
	if err != nil {
		return modelCatalog{}, err
	}
	resp, err := transferClient.Do(req)
	if err != nil {
		return modelCatalog{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return modelCatalog{}, fmt.Errorf("%s: %s", req.URL.Host, resp.Status)
	}
	var remote modelCatalog
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&remote); err != nil {
		return modelCatalog{}, err
	}
	if err := remote.validate(); err != nil {
		return modelCatalog{}, err
	}
	return remote, nil
}

func (a app) catalog(refresh bool) (modelCatalog, error) {
	var current modelCatalog
	if err := json.Unmarshal(bundledRecommendations, &current); err != nil {
		return modelCatalog{}, err
	}
	if err := current.validate(); err != nil {
		return modelCatalog{}, err
	}
	path := a.path("cache", "recommendations.json")
	stale := true
	if info, statErr := os.Stat(path); statErr == nil {
		var cached modelCatalog
		err := readJSON(path, &cached)
		if err == nil {
			err = cached.validate()
		}
		if err == nil && cached.Revision >= current.Revision {
			current = cached
			stale = time.Since(info.ModTime()) >= catalogMaxAge
		} else if err != nil {
			warning("Using bundled recommendations because the cached catalog could not be read.")
		}
	}

	if !refresh {
		if stale {
			if remote, err := fetchCatalog(autoRefreshTimeout); err == nil && remote.Revision >= current.Revision {
				updated := remote.Revision > current.Revision
				current = remote
				if os.MkdirAll(a.path("cache"), 0700) == nil {
					_ = writeJSON(path, remote)
				}
				if updated {
					success(fmt.Sprintf("Updated recommendation catalog (revision %d)", remote.Revision))
				}
			}
		}
		return current, nil
	}
	remote, err := fetchCatalog(30 * time.Second)
	if err != nil {
		return modelCatalog{}, fmt.Errorf("catalog refresh failed: %w", err)
	}
	if remote.Revision < current.Revision {
		return modelCatalog{}, errors.New("remote recommendation catalog is older than the current catalog")
	}
	if err := os.MkdirAll(a.path("cache"), 0700); err != nil {
		return modelCatalog{}, err
	}
	if err := writeJSON(path, remote); err != nil {
		return modelCatalog{}, err
	}
	success(fmt.Sprintf("Updated recommendation catalog (revision %d)", remote.Revision))
	return remote, nil
}

type estimatedFit struct {
	model   modelCandidate
	needMiB uint64
}

func estimates(models []modelCandidate, free, reserve uint64) []estimatedFit {
	var matches []estimatedFit
	for _, model := range models {
		// Add 25% to on-disk size, round up, then reserve room for runtime memory.
		need := ((model.Bytes*5 + 4*mib - 1) / (4 * mib)) + reserve
		if need <= free {
			matches = append(matches, estimatedFit{model, need})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].needMiB > matches[j].needMiB })
	if len(matches) > 5 {
		matches = matches[:5]
	}
	return matches
}

func showEstimates(label string, sample memorySample, models []modelCandidate, reserve uint64, showCmd bool) []estimatedFit {
	heading(fmt.Sprintf("%s | %.1f GiB free (%s)", label, float64(sample.freeMiB)/1024, sample.source))
	matches := estimates(models, sample.freeMiB, reserve)
	if len(matches) == 0 {
		fmt.Println(styled(os.Stdout, dim, "  No catalog model fits the current estimate."))
		return matches
	}
	memUnit := "VRAM"
	if label == "CPU / RAM" {
		memUnit = "RAM"
	}
	maxName := 0
	for _, match := range matches {
		if len(match.model.File) > maxName {
			maxName = len(match.model.File)
		}
	}
	for _, match := range matches {
		cat, catColor := match.model.category()
		badge := styled(os.Stdout, catColor, fmt.Sprintf("%-11s", "["+cat+"]"))
		name := styled(os.Stdout, bold, match.model.File) + strings.Repeat(" ", maxName-len(match.model.File))
		dl := styled(os.Stdout, dim, fmt.Sprintf("%4.1f GiB dl", float64(match.model.Bytes)/(1<<30)))
		estText := fmt.Sprintf("~%.1f GiB %s", float64(match.needMiB)/1024, memUnit)
		estColor := green
		if sample.freeMiB > 0 && match.needMiB*100 >= sample.freeMiB*85 {
			estColor = yellow
			estText += " (tight)"
		}
		fmt.Printf("  %s %s  %s  %s\n", badge, name, dl, styled(os.Stdout, estColor, estText))
		if showCmd {
			fmt.Println(styled(os.Stdout, dim, fmt.Sprintf("              llamactl install %s %s", match.model.Repo, match.model.File)))
		}
	}
	return matches
}

func (a app) recommend(args []string, m *menu) ([]string, error) {
	f := flag.NewFlagSet("recommend", flag.ContinueOnError)
	refresh := f.Bool("refresh", false, "refresh the catalog from the public project")
	cpu := f.Bool("cpu", false, "show only RAM-based options")
	vram := f.Uint64("vram-mib", 0, "use this explicit GPU memory budget")
	if err := parse(f, args); err != nil {
		return nil, err
	}
	if *cpu && *vram != 0 {
		return nil, errors.New("--cpu and --vram-mib are mutually exclusive")
	}
	s, err := a.settings()
	if err != nil {
		return nil, err
	}
	catalog, err := a.catalog(*refresh)
	if err != nil {
		return nil, err
	}
	heading(fmt.Sprintf("Model recommendations | catalog %d | selected backend: %s", catalog.Revision, selectedBackend(s.Engine)))
	fmt.Println(styled(os.Stdout, dim, "Estimates use GGUF size + 25% plus headroom. Context, workload and drivers affect actual fit."))
	fmt.Println()
	var picks []modelCandidate
	seen := map[string]bool{}
	collect := func(matches []estimatedFit) {
		for _, match := range matches {
			key := strings.ToLower(match.model.Repo + "/" + match.model.File)
			if !seen[key] {
				seen[key] = true
				picks = append(picks, match.model)
			}
		}
	}
	backend := selectedBackend(s.Engine)
	gpuShown := false
	if !*cpu {
		gpu := memorySample{"GPU", "manual budget", *vram}
		if *vram == 0 {
			var driver string
			gpu, driver = a.gpuMemory()
			if driver != "" {
				fmt.Printf("NVIDIA driver: %s\n", driver)
			}
		}
		if gpu.freeMiB == 0 {
			if backend != "CPU" {
				warning("GPU memory unavailable. Install a compatible GPU engine or supply --vram-mib for an estimate.")
			}
		} else {
			gpuShown = true
			collect(showEstimates(gpu.name, gpu, catalog.Models, 1024, m == nil))
			if backend == "CPU" || backend == "none" {
				fmt.Println(styled(os.Stdout, yellow, "  GPU use requires a compatible Vulkan or CUDA engine."))
			}
		}
		fmt.Println()
	}
	showCPU := *cpu || !gpuShown || backend == "CPU" || backend == "none"
	if showCPU {
		ram := systemRAM()
		if ram.source == "" {
			warning("Windows did not report available system RAM.")
		} else {
			collect(showEstimates("CPU / RAM", ram, catalog.Models, 2048, m == nil))
		}
		fmt.Println()
	}
	if m != nil {
		options := make([]string, 0, len(picks)+1)
		for _, c := range picks {
			cat, _ := c.category()
			options = append(options, fmt.Sprintf("[%s] %s (%.1f GiB)", cat, c.File, float64(c.Bytes)/(1<<30)))
		}
		refreshIndex := -1
		if !*refresh {
			refreshIndex = len(options)
			options = append(options, "Refresh model catalog from GitHub")
		}
		if len(options) > 0 {
			index, err := m.choose("Next action (Enter returns to menu)", options, -1)
			if err != nil {
				if errors.Is(err, errCancelled) {
					return nil, nil
				}
				return nil, err
			}
			if index == refreshIndex {
				return a.recommend(append(append([]string{}, args...), "--refresh"), m)
			}
			chosen := picks[index]
			installArgs, err := m.modelAlias([]string{chosen.Repo, chosen.File})
			if err != nil {
				if errors.Is(err, errCancelled) {
					return nil, nil
				}
				return nil, err
			}
			return installArgs, nil
		}
		return nil, nil
	}
	fmt.Println("Review the model's license before use. Installing a model is a separate command.")
	return nil, nil
}
