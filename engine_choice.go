package main

import (
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

const llamaEngine = "llama.cpp"

type engineAdvice struct {
	family, backend string
	totalMiB        uint64
}

// Rank by installed capacity, not free memory: the running model may occupy most VRAM.
// These are conservative setup defaults, not guarantees for individual models.
func rankGPU(output string) engineAdvice {
	best := engineAdvice{family: llamaEngine}
	for _, line := range strings.Split(output, "\n") {
		cap, mem, ok := strings.Cut(line, ",")
		ver, valid := parseCUDAVersion(strings.TrimSpace(cap))
		total, err := strconv.ParseUint(strings.TrimSpace(mem), 10, 64)
		if !ok || !valid || err != nil || total == 0 {
			continue
		}
		family := llamaEngine
		switch {
		case ver[0] >= 12 && total >= 23*1024:
			family = basaltEngine
		case ver[0] >= 8 && total >= 7*1024:
			family = strataEngine
		}
		if best.family == basaltEngine && family != basaltEngine {
			continue
		}
		if family == best.family && total <= best.totalMiB || family == llamaEngine && best.family != llamaEngine {
			continue
		}
		best = engineAdvice{family, "cuda", total}
	}
	return best
}

func hardwareAdvice() engineAdvice {
	if runtime.GOOS == "windows" && runtime.GOARCH == "amd64" {
		if smi, err := exec.LookPath("nvidia-smi.exe"); err == nil {
			if out, err := readTool(smi, "--query-gpu=compute_cap,memory.total", "--format=csv,noheader,nounits"); err == nil {
				return rankGPU(out)
			}
		}
	}
	return engineAdvice{family: llamaEngine}
}

func (h engineAdvice) modelHint() string {
	switch h.family {
	case basaltEngine:
		return "Qwen4-35B-A3B-NVFP4.basalt · https://huggingface.co/jesdga/Qwen4-35B-A3B-Basalt"
	case strataEngine:
		tier := ""
		switch {
		case h.totalMiB >= 23*1024:
			tier = "24gb-vram-32gb-ram"
		case h.totalMiB >= 15*1024:
			tier = "16gb-vram-32gb-ram-fast"
		case h.totalMiB >= 7*1024:
			tier = "8gb-vram-32gb-ram"
		}
		if tier != "" {
			return "Qwen4-35B-A3B · " + tier + " · " + tr("optional low-refusal pack (32 GB RAM, download the whole folder)", "可选低拒答版（需 32 GB 内存，下载整个目录）") + "\nhttps://huggingface.co/Jaython/Qwen4-35B-A3B-Uncensored-Strata/tree/main/" + tier
		}
		return tr("Use Strata's model picker to check available VRAM and RAM.", "用 Strata 安装器按可用显存和内存选择模型。")
	}
	return ""
}

func (a app) showAdvice(h engineAdvice) error {
	s, err := a.settings()
	if err != nil {
		return err
	}
	current := selectedBackend(s.Engine)
	if !externalEngine(s.Engine) && s.Engine != "" {
		current = "llama.cpp / " + current
	}
	fmt.Printf(tr("Selected: %s | Hardware recommendation: %s\n", "当前配置：%s | 硬件推荐：%s\n"), current, h.family)
	if h.totalMiB > 0 {
		fmt.Printf("VRAM: %.1f GiB\n", float64(h.totalMiB)/1024)
	}
	fmt.Println("llamactl setup --engine auto")
	return nil
}
