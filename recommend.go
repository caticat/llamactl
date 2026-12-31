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
	"strconv"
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
		return tr("Reasoning", "推理"), magenta
	case "coding":
		return tr("Coding", "代码"), yellow
	default:
		return tr("General", "通用"), green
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

func showEstimates(label string, sample memorySample, models []modelCandidate, reserve uint64, interactive bool, picks *[]modelCandidate, seen map[string]bool) {
	heading(fmt.Sprintf(tr("%s | %.1f GiB free (%s)", "%s | 可用 %.1f GiB (%s)"), label, float64(sample.freeMiB)/1024, sample.source))
	matches := estimates(models, sample.freeMiB, reserve)
	if len(matches) == 0 {
		fmt.Println(styled(os.Stdout, dim, tr("  No catalog model fits the current estimate.", "  当前目录中没有适合此内存预算的模型。")))
		return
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
	badgeWidth := 11
	if isZH() {
		badgeWidth = 6
	}
	for _, match := range matches {
		cat, catColor := match.model.category()
		badgeText := "[" + cat + "]"
		pad := max(0, badgeWidth-len([]rune(badgeText)))
		badge := styled(os.Stdout, catColor, badgeText) + strings.Repeat(" ", pad)
		name := styled(os.Stdout, bold, match.model.File) + strings.Repeat(" ", maxName-len(match.model.File))
		dl := styled(os.Stdout, dim, fmt.Sprintf(tr("%4.1f GiB dl", "下载 %4.1f GiB"), float64(match.model.Bytes)/(1<<30)))
		estText := fmt.Sprintf("~%.1f GiB %s", float64(match.needMiB)/1024, memUnit)
		estColor := green
		if sample.freeMiB > 0 && match.needMiB*100 >= sample.freeMiB*85 {
			estColor = yellow
			estText += tr(" (tight)", " (偏紧)")
		}
		if interactive {
			key := strings.ToLower(match.model.Repo + "/" + match.model.File)
			num := 0
			if !seen[key] {
				seen[key] = true
				*picks = append(*picks, match.model)
				num = len(*picks)
			} else {
				for i, p := range *picks {
					if strings.EqualFold(p.Repo+"/"+p.File, key) {
						num = i + 1
						break
					}
				}
			}
			prefix := styled(os.Stdout, cyan, fmt.Sprintf("%2d.", num))
			fmt.Printf(" %s %s %s  %s  %s\n", prefix, badge, name, dl, styled(os.Stdout, estColor, estText))
		} else {
			fmt.Printf("  %s %s  %s  %s\n", badge, name, dl, styled(os.Stdout, estColor, estText))
			fmt.Println(styled(os.Stdout, dim, fmt.Sprintf("              llamactl install %s %s", match.model.Repo, match.model.File)))
		}
	}
}

func (a app) recommend(args []string, m *menu) ([]string, error) {
	f := flag.NewFlagSet("recommend", flag.ContinueOnError)
	family := f.String("engine", "auto", "auto, llama.cpp, strata or basalt")
	refresh := f.Bool("refresh", false, "refresh the catalog from the public project")
	cpu := f.Bool("cpu", false, "show only RAM-based options")
	vram := f.Uint64("vram-mib", 0, "use this explicit GPU memory budget")
	if err := parse(f, args); err != nil {
		return nil, err
	}
	if *cpu && *vram != 0 {
		return nil, errors.New("--cpu and --vram-mib are mutually exclusive")
	}
	if *family != "auto" && *family != llamaEngine && !externalEngine(*family) {
		return nil, errors.New("unknown recommendation engine")
	}
	if (*cpu || *vram != 0) && externalEngine(*family) {
		return nil, errors.New("--cpu and --vram-mib apply to llama.cpp only")
	}
	s, err := a.settings()
	if err != nil {
		return nil, err
	}
	if !*cpu && *vram == 0 && *family != llamaEngine {
		h := hardwareAdvice()
		if *family != "auto" {
			h.family = *family
		}
		if h.family == basaltEngine {
			if _, err := basaltGPU(); err != nil {
				return nil, err
			}
		}
		if externalEngine(h.family) {
			fmt.Printf(tr("Recommended for %s (%.1f GiB VRAM)\n", "%s 模型推荐（显存 %.1f GiB）\n"), h.family, float64(h.totalMiB)/1024)
			fmt.Println(h.modelHint())
			fmt.Println("llamactl setup --engine " + h.family)
			if m != nil && !*refresh {
				choice, err := m.choose(tr("Prepare model", "准备模型"), []string{
					h.family + tr(" setup wizard (stop Router first)", " 安装向导（需先停止服务）"),
					tr("Browse llama.cpp GGUF models", "浏览 llama.cpp GGUF 模型"),
				}, -1)
				if err != nil {
					return nil, err
				}
				if choice == 0 {
					return nil, a.dispatch("", m, []string{"setup", "--engine", h.family})
				}
			}
			if *family != "auto" && m == nil {
				return nil, nil
			}
			fmt.Println("\nllama.cpp / GGUF")
		}
	}
	catalog, err := a.catalog(*refresh)
	if err != nil {
		return nil, err
	}
	heading(fmt.Sprintf(tr("Model recommendations | catalog %d | selected backend: %s", "模型推荐 | 目录 v%d | 当前后端: %s"), catalog.Revision, selectedBackend(s.Engine)))
	fmt.Println(styled(os.Stdout, dim, tr(
		"Estimates use GGUF size + 25% plus headroom. Context, workload and drivers affect actual fit.",
		"估算方式：模型体积 × 1.25 + 预留空间；实际占用会随上下文长度和驱动浮动。",
	)))
	fmt.Println()
	var picks []modelCandidate
	seen := map[string]bool{}
	backend := selectedBackend(s.Engine)
	gpuShown := false
	if !*cpu {
		gpu := memorySample{"GPU", tr("manual budget", "手动指定"), *vram}
		if *vram == 0 {
			var driver string
			gpu, driver = a.gpuMemory()
			if driver != "" {
				fmt.Printf(tr("NVIDIA driver: %s\n", "NVIDIA 驱动版本: %s\n"), driver)
			}
		}
		if gpu.freeMiB == 0 {
			if backend != "CPU" {
				warning(tr(
					"GPU memory unavailable. Install a compatible GPU engine or supply --vram-mib for an estimate.",
					"未检测到可用显存。请先配置 GPU 引擎，或使用 --vram-mib 手动指定显存。",
				))
			}
		} else {
			gpuShown = true
			showEstimates(gpu.name, gpu, catalog.Models, 1024, m != nil, &picks, seen)
			if backend == "CPU" || backend == "none" {
				fmt.Println(styled(os.Stdout, yellow, tr("  GPU use requires a compatible Vulkan or CUDA engine.", "  使用 GPU 需先通过 setup 配置 CUDA 或 Vulkan 引擎。")))
			}
		}
		fmt.Println()
	}
	showCPU := *cpu || !gpuShown || backend == "CPU" || backend == "none"
	if showCPU {
		ram := systemRAM()
		if ram.source == "" {
			warning(tr("Windows did not report available system RAM.", "Windows 未返回可用系统内存信息。"))
		} else {
			showEstimates("CPU / RAM", ram, catalog.Models, 2048, m != nil, &picks, seen)
		}
		fmt.Println()
	}
	if m != nil {
		if !*refresh {
			fmt.Fprintln(m.out, styled(os.Stderr, dim, tr("  r. Refresh model catalog from GitHub", "  r. 从 GitHub 刷新推荐目录")))
		}
		fmt.Fprintln(m.out, styled(os.Stderr, dim, tr("  0. Cancel", "  0. 返回主菜单")))
		for {
			prompt := tr("Choose (Enter returns): ", "请选择（直接回车返回）: ")
			if len(picks) > 0 {
				prompt = fmt.Sprintf(tr("Install [1-%d] (Enter returns): ", "输入编号直接安装 [1-%d]（直接回车返回）: "), len(picks))
			}
			value, err := m.input(prompt)
			if err != nil {
				if errors.Is(err, errCancelled) {
					return nil, nil
				}
				return nil, err
			}
			switch strings.ToLower(value) {
			case "", "0", "q":
				return nil, nil
			case "r":
				if !*refresh {
					return a.recommend(append(append([]string{}, args...), "--refresh"), m)
				}
			default:
				index, err := strconv.Atoi(value)
				if err == nil && index >= 1 && index <= len(picks) {
					chosen := picks[index-1]
					installArgs, err := m.modelAlias([]string{chosen.Repo, chosen.File})
					if err != nil {
						if errors.Is(err, errCancelled) {
							return nil, nil
						}
						return nil, err
					}
					return installArgs, nil
				}
			}
			fmt.Fprintln(m.out, tr("Choose one of the listed options.", "请输入列表中的有效编号。"))
		}
	}
	fmt.Println(styled(os.Stdout, dim, tr("Review the model's license before use. Installing a model is a separate command.", "使用前请确认模型许可证；运行上面的 install 命令即可安装。")))
	return nil, nil
}
