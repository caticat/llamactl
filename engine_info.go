package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func (a app) versions() error {
	s, err := a.settings()
	if err != nil {
		return err
	}
	fmt.Println(styled(os.Stdout, dim, "llamactl  "), styled(os.Stdout, bold, version))
	if s.Engine == "" {
		fmt.Println(styled(os.Stdout, dim, "llama.cpp "), styled(os.Stdout, yellow, "No engine selected"))
	} else {
		fmt.Println(styled(os.Stdout, dim, "Selected  "), styled(os.Stdout, green, s.Engine))
		executable, err := a.engine(s.Engine)
		if err != nil {
			return err
		}
		args := []string{"--version"}
		if s.Engine == strataEngine {
			args = append([]string{filepath.Join(s.Strata.Directory, "strata.py")}, args...)
		}
		output, err := readTool(executable, args...)
		if err != nil {
			return fmt.Errorf("cannot read selected engine version: %w", err)
		}
		if externalEngine(s.Engine) {
			fmt.Println(styled(os.Stdout, dim, "Engine    "), singleLine(strings.TrimSpace(output)))
		} else {
			reported := false
			for _, line := range strings.Split(output, "\n") {
				line = strings.TrimSpace(line)
				if value, ok := strings.CutPrefix(line, "version:"); ok {
					fmt.Println(styled(os.Stdout, dim, "llama.cpp "), singleLine(strings.TrimSpace(value)))
					reported = true
					break
				}
			}
			if !reported {
				return fmt.Errorf("selected llama-server did not report a version")
			}
		}
	}

	running, state, err := a.isRunning()
	if err != nil {
		return err
	}
	if running {
		fmt.Println(styled(os.Stdout, dim, "Running   "), styled(os.Stdout, cyan, state.Engine))
	}
	return nil
}

type memorySample struct {
	name, source string
	freeMiB      uint64
}

var deviceMemoryPattern = regexp.MustCompile(`^[ \t]+([^:]+): (.+) \(([0-9]+) MiB, ([0-9]+) MiB free\)$`)

func engineDevices(output string) memorySample {
	var best memorySample
	for _, line := range strings.Split(output, "\n") {
		groups := deviceMemoryPattern.FindStringSubmatch(strings.TrimRight(line, "\r "))
		if groups == nil {
			continue
		}
		total, _ := strconv.ParseUint(groups[3], 10, 64)
		free, _ := strconv.ParseUint(groups[4], 10, 64)
		if free > best.freeMiB && free <= total {
			best = memorySample{singleLine(groups[2]), "llama-server --list-devices", free}
		}
	}
	return best
}

func (a app) gpuMemory() (memorySample, string) {
	s, err := a.settings()
	if err == nil && s.Engine != "" && !externalEngine(s.Engine) && !strings.HasSuffix(s.Engine, "-cpu") {
		if executable, err := a.engine(s.Engine); err == nil {
			if output, err := readTool(executable, "--list-devices"); err == nil {
				if sample := engineDevices(output); sample.freeMiB != 0 {
					return sample, ""
				}
			}
		}
	}
	smi, err := exec.LookPath(toolName("nvidia-smi"))
	if err != nil {
		return memorySample{}, ""
	}
	output, err := readTool(smi, "--query-gpu=name,memory.free,driver_version", "--format=csv,noheader,nounits")
	if err != nil {
		return memorySample{}, ""
	}
	var best memorySample
	var driver string
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(line, ",")
		if len(fields) != 3 {
			continue
		}
		free, err := strconv.ParseUint(strings.TrimSpace(fields[1]), 10, 64)
		if err == nil && free > best.freeMiB {
			best = memorySample{singleLine(strings.TrimSpace(fields[0])), "nvidia-smi", free}
			driver = singleLine(strings.TrimSpace(fields[2]))
		}
	}
	return best, driver
}

func singleLine(value string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r >= 0x7f && r <= 0x9f {
			return -1
		}
		return r
	}, value)
}

var cudaVersionPattern = regexp.MustCompile(`CUDA Version:\s*([0-9]+)\.([0-9]+)`)
var cudaBackendPattern = regexp.MustCompile(`-cuda-[0-9]+\.[0-9]+$`)

func parseCUDAVersion(value string) ([2]int, bool) {
	majorText, minorText, ok := strings.Cut(value, ".")
	if !ok {
		return [2]int{}, false
	}
	major, err1 := strconv.Atoi(majorText)
	minor, err2 := strconv.Atoi(minorText)
	if err1 != nil || err2 != nil || major < 0 || minor < 0 {
		return [2]int{}, false
	}
	return [2]int{major, minor}, true
}

func cudaLessOrEqual(a, b [2]int) bool {
	return a[0] < b[0] || (a[0] == b[0] && a[1] <= b[1])
}

func parseDriverCUDA(output string) ([2]int, bool) {
	groups := cudaVersionPattern.FindStringSubmatch(output)
	if groups == nil {
		return [2]int{}, false
	}
	return parseCUDAVersion(groups[1] + "." + groups[2])
}

func driverCUDAVersion() ([2]int, bool) {
	smi, err := exec.LookPath(toolName("nvidia-smi"))
	if err != nil {
		return [2]int{}, false
	}
	output, err := readTool(smi)
	if err != nil {
		return [2]int{}, false
	}
	return parseDriverCUDA(output)
}

func selectedBackend(id string) string {
	switch {
	case id == strataEngine:
		return "Strata"
	case id == basaltEngine:
		return "Basalt / CUDA"
	case cudaBackendPattern.MatchString(id):
		return "CUDA"
	case strings.HasSuffix(id, "-vulkan"):
		return "Vulkan"
	case strings.HasSuffix(id, "-metal"):
		return "Metal"
	case strings.HasSuffix(id, "-cpu"):
		return "CPU"
	default:
		return "none"
	}
}

func githubCLIToken() string {
	gh, err := exec.LookPath(toolName("gh"))
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, gh, "auth", "token")
	hideConsoleWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func errorHint(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "GitHub API rate limit"):
		return tr(
			`Run "gh auth login" once (auto-detected), or set GH_TOKEN and retry. For initial setup without API limits, use "llamactl setup".`,
			`执行一次 "gh auth login"（程序会自动读取凭据），或设置 GH_TOKEN 环境变量后重试。首次安装引擎请直接用 "llamactl setup"（不限流）。`,
		)
	case strings.Contains(msg, "stop this Router first"):
		return tr(`Run "llamactl stop" first, then retry this command.`, `请先执行 "llamactl stop" 停止服务，再重试本操作。`)
	case strings.Contains(msg, "no engine selected"):
		return tr(`Run "llamactl setup" to prepare an engine.`, `请先运行 "llamactl setup" 准备推理引擎。`)
	case strings.Contains(msg, "Microsoft Visual C++ x64 runtime is missing"):
		return tr(`Install the x64 redistributable (not x86), restart Windows if prompted, then retry "llamactl setup".`, `请安装 x64 版本运行库（不要装成 x86），如提示重启请先重启电脑，再重试 "llamactl setup"。`)
	case strings.Contains(msg, "found no compatible GPU device"):
		return tr(`Update your GPU driver, or run "llamactl setup --backend cpu" to use CPU.`, `请更新显卡驱动，或运行 "llamactl setup --backend cpu" 改用 CPU。`)
	case strings.Contains(msg, "no CUDA") && strings.Contains(msg, "compatible with driver"):
		return tr(`Update your NVIDIA driver, or switch backend with "llamactl setup --backend vulkan" (or cpu).`, `请更新 NVIDIA 显卡驱动，或运行 "llamactl setup --backend vulkan"（或 cpu）切换后端。`)
	case strings.Contains(msg, "unavailable:") && strings.HasPrefix(msg, "port "):
		return tr(`Another program is using this port. Try "llamactl start --port 8081".`, `端口已被其他程序占用，请换一个端口启动，例如 "llamactl start --port 8081"。`)
	case strings.Contains(msg, "cannot lock data directory"):
		return tr(`Close any other running llamactl command using the same data directory and retry.`, `请等待或关闭正在使用同一数据目录的另一个 llamactl 终端后重试。`)
	case strings.Contains(msg, "Router exited") || strings.Contains(msg, "Router startup timed out") || strings.Contains(msg, "is running but not ready"):
		return tr(`Check data/logs/server.log for details. If memory/VRAM is tight, try a smaller model or switch backend with "llamactl setup".`, `请查看 data/logs/server.log 排查原因；若显存/内存紧张，可换更小的模型或用 "llamactl setup" 切换后端。`)
	case strings.Contains(msg, "no preceding engine"):
		return tr(`Rollback is available after switching or updating engines with "setup" or "update".`, `仅在执行过 "setup" 切换后端或 "update" 升级引擎后才能回滚。`)
	case strings.Contains(msg, "no registered models"):
		return tr(`Run "llamactl recommend" or "llamactl install" to add a model first.`, `请先运行 "llamactl recommend" 或 "llamactl install" 安装至少一个模型。`)
	case strings.Contains(msg, "model path already exists"):
		return tr(`Choose a different alias, or remove the existing model with "llamactl uninstall".`, `请指定另一个模型别名，或先用 "llamactl uninstall" 删除同名旧模型。`)
	case strings.Contains(msg, "split models and projectors are unsupported"):
		return tr(`Pick a single-file text .gguf quantization (e.g. Q4_K_M.gguf) without "-00001-of-" or "mmproj".`, `请选择单文件 .gguf 量化模型（如 Q4_K_M.gguf），暂不支持分片（-00001-of-）或 mmproj 文件。`)
	case strings.Contains(msg, "invalid server.key"):
		return tr(`Run "llamactl stop" then "llamactl key rotate" to generate a valid key.`, `请先执行 "llamactl stop"，再运行 "llamactl key rotate" 重新生成密钥。`)
	case strings.Contains(msg, "Basalt requires a Blackwell GPU") || strings.Contains(msg, "Basalt requires an NVIDIA Blackwell GPU"):
		return tr(`Basalt needs an NVIDIA RTX 50 (Blackwell) GPU. Run "llamactl setup" and choose llama.cpp or Strata instead.`, `Basalt 需要 NVIDIA RTX 50 系列（Blackwell）显卡；其他显卡请运行 "llamactl setup" 选择 llama.cpp 或 Strata。`)
	case strings.Contains(msg, "Strata could not validate the prepared profile"):
		return tr(`Re-run "llamactl setup" and prepare the Strata model profile again.`, `请重新运行 "llamactl setup" 并重新准备 Strata 模型配置。`)
	case strings.Contains(msg, "through its upstream release and register it again"):
		return tr(`Run "llamactl setup" to reconfigure or switch engines.`, `请运行 "llamactl setup" 重新配置或切换引擎。`)
	case strings.Contains(msg, "dial tcp") || strings.Contains(msg, "no such host") || strings.Contains(msg, "TLS handshake") || strings.Contains(msg, "context deadline exceeded"):
		return tr(`Check your internet connection or proxy settings and retry (interrupted downloads resume automatically).`, `请检查网络连接或代理设置后重试（中断的下载会自动断点续传）。`)
	default:
		return ""
	}
}

// Keep the plain output and its terminal color independent of the command result.
func printCommandError(err error) {
	fmt.Fprintln(os.Stderr, styled(os.Stderr, red, tr("Error:", "错误:")), singleLine(err.Error()))
	if hint := errorHint(err); hint != "" {
		fmt.Fprintln(os.Stderr, styled(os.Stderr, yellow, tr("Hint: ", "建议: ")), singleLine(hint))
	}
}
