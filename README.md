# llamactl

**English** | [简体中文](README.zh-CN.md)

> A clean, portable `llama.cpp` manager for **Windows 11 x64**, **Ubuntu LTS x64**, and **macOS (Apple Silicon & Intel)** — driving the official `llama.cpp` Router directly so running local LLMs feels as simple as it should be.

## Why llamactl

Running a local LLM cleanly on Windows shouldn't feel like a chore, yet it usually does:

- Hunting through GitHub Releases for the right CPU, Vulkan, or CUDA build, then guessing whether your driver and DLLs match;
- Staring at dozens of GGUF quantizations wondering what fits in your VRAM, only to run out of memory or lose progress mid-download;
- Juggling flags, ports, and API keys every time you swap models — or installing a heavy wrapper app that hides everything behind a black box and leaves clutter behind.

**`llamactl` removes the friction while keeping you completely in control.**

It is a single portable `llamactl.exe` — no forked inference engine, no background Windows services, no system clutter:

- **Official engine, automatically matched**: Picks the highest CUDA version compatible with your NVIDIA driver (or Vulkan / CPU) along with runtime DLLs, with resumable downloads, one-command updates, and instant rollback.
- **Hardware-aware model recommendations**: Reads your live free VRAM and RAM, recommends fitting General / Reasoning / Coding models across major families, and installs them with SHA-256 verification.
- **Ready-to-use native API**: Starts the official `llama.cpp` Router with an auto-generated API key and prints everything your OpenAI-compatible client needs; the Router switches models automatically by alias.
- **Portable in, clean out**: Everything lives in a sibling `data/` folder. Back up by copying the folder; uninstall by deleting it.

---

## Quick Start (3 Steps)

### 1. Download & Extract

Download the package for your platform from [GitHub Releases](https://github.com/caticat/llamactl/releases/latest) (no Go, Python, or Git required; internet access is needed for initial downloads):

- **Windows 11 x64**: `llamactl-vX.Y.Z-windows-x64.zip` → Right-click → **Extract All**
- **Ubuntu LTS x64**: `llamactl-vX.Y.Z-ubuntu-x64.tar.gz` → `tar -xzf llamactl-*-ubuntu-x64.tar.gz && cd llamactl`
- **macOS (Apple Silicon / Intel)**: `llamactl-vX.Y.Z-macos-arm64.tar.gz` (or `macos-x64`) → `tar -xzf llamactl-*-macos-*.tar.gz && cd llamactl`

### 2. Run the Interactive Menu

Open a terminal in the extracted folder and run:

```bash
# Windows (PowerShell)
.\llamactl.exe            # English menu (default)
.\llamactl.exe --lang zh  # Chinese menu

# Ubuntu LTS / macOS
./llamactl                # English menu (default)
./llamactl --lang zh      # Chinese menu
```

> Tip: Set `$env:LLAMACTL_LANG = 'zh'` to default to Chinese on every launch.

The top bar shows your engine, Router status, and model count. Follow the workflow in order:

1. **Set up engine (`setup`)**: Choose CPU, Vulkan, or CUDA. When an NVIDIA driver is detected on first run, pressing Enter selects CUDA and automatically matches the highest compatible CUDA package & DLLs for your driver (no CUDA Toolkit install needed); otherwise Enter selects CPU.
2. **Recommend & install a model (`Models` → `recommend`)**: Lists models tailored to your free VRAM/RAM with `[General]` / `[Reasoning]` / `[Coding]` tags — enter a number to install directly. You can also use `install` to browse Hugging Face or `import` for a local GGUF.
3. **Start the Router (`start`)**: Starts the server and prints your complete client connection details.

You can also run commands directly from PowerShell:

```powershell
.\llamactl.exe setup
.\llamactl.exe recommend
.\llamactl.exe install Qwen/Qwen3-8B-GGUF Qwen3-8B-Q4_K_M.gguf
.\llamactl.exe start
```

### 3. Connect Your Client

Both `start` and `status` print everything you need to paste into any OpenAI-compatible client:

- **Base URL**: `http://127.0.0.1:8080/v1` (default)
- **API Key**: Auto-generated on first run, stored in `data/config/server.key`
- **Model ID**: Any installed model alias — the Router loads and switches models automatically

> Optional: Run `.\llamactl.exe register` to add the folder to your user `PATH`, so you can run `llamactl` from any new terminal.

---

## Everyday Use

- **Start / Stop / Status**: Use `start`, `stop`, and `status`. Exiting the interactive menu leaves the background Router running.
- **Adding & Removing Models**:
  - `install` and `import` work **while the Router is running**; interactive mode offers to restart immediately so the new model is loaded (CLI mode reminds you to run `restart`).
  - `uninstall` in interactive mode automatically prompts to stop and restart the Router; non-interactive CLI requires `stop` first.
- **Updating & Switching Engines**:
  - `update` fetches the latest official release for your active engine (`llama.cpp`, `Strata`, or `Basalt`, matching your NVIDIA driver's CUDA capability for `llama.cpp`); `rollback` keeps **one** previous engine/version so you can switch back anytime, while older unreachable engine versions in `data/engines/` are automatically pruned to save disk space. Run `restart` for a running Router to pick up the change.
  - To switch between CPU / Vulkan / CUDA — or adopt a newer CUDA version after upgrading your NVIDIA driver — just run `setup` (or `update`) and `restart`. **No `unsetup` needed** (the previous engine stays available for `rollback`; only run `unsetup` if you want to reclaim disk space).
  - `self-update` (after `stop`) updates `llamactl.exe` from GitHub Releases and saves the previous binary as `llamactl.exe.previous`.
  - `recommend` bundles curated multi-family models (Qwen3, Qwen2.5-Coder, DeepSeek-R1-Distill, Gemma 3, Llama 3) and silently checks for catalog updates every 7 days (falling back seamlessly when offline); run `recommend --refresh` to refresh immediately.

---

## Command Reference

Running without arguments opens the interactive menu in a console, or prints help when piped/redirected. Pass explicit arguments for scripting.

| Group | Command | Description |
| --- | --- | --- |
| **Run & connect** | `start` / `restart [--port PORT] [--yes]` | Start or restart the Router (default port `8080`; `--yes` installs CPU if no engine exists) |
| | `stop` / `status` | Stop the Router, or show status and client connection details |
| | `key [show\|path\|rotate]` | Print API key, show key file path, or rotate key (`rotate` requires `stop` first) |
| **Models** | `recommend [--refresh] [--cpu \| --vram-mib N]` | Suggest models for your VRAM/RAM (pick by number to install in interactive mode) |
| | `install OWNER/REPO FILE [ALIAS]` | Download and register a single-file GGUF (default alias auto-sanitized) |
| | `list` / `import FILE [ALIAS]` / `uninstall ALIAS` | List local models, import a local GGUF, or remove a model |
| | `search [--limit N] [--urls] QUERY` | Search Hugging Face GGUF repos. In a terminal, use n/p for 20-result pages and select by number to install. Piped output streams all matches unless --limit sets a total cap. |
| **Engine (llama.cpp)** | `setup [--backend cpu\|vulkan\|cuda]` | Prepare or switch backend (direct baseline download, no GitHub API rate limit) |
| | `update [--tag TAG]` / `rollback` | Update `llama.cpp` for current backend, or roll back to the previous version |
| | `unsetup [--yes]` | Stop Router and remove engines/engine cache while keeping models and config |
| **Settings & updates** | `self-update` / `version` | Update `llamactl` itself, or display CLI and engine versions |
| | `register` / `unregister` | Add or remove the EXE folder from the current user's `PATH` |

> Global flags (before the command): `--data ABSOLUTE_PATH` (or `LLAMACTL_DATA`), `--lang en|zh` (or `LLAMACTL_LANG`), `NO_COLOR=1` to disable terminal colors.

---

## System Requirements & Troubleshooting

Most Windows 11 PCs already have the required runtimes and drivers. If an error occurs, `llamactl` prints an actionable `Hint:` right below it:

- **Missing `MSVCP140.dll` / `VCRUNTIME140.dll`**: Install or repair the [Microsoft Visual C++ x64 Redistributable](https://aka.ms/vc14/vc_redist.x64.exe) (x64 is required even if x86 is installed; [Microsoft docs](https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist)).
- **GPU not detected (Vulkan / CUDA only)**: Check **Device Manager → Display adapters** and install the vendor driver if needed ([NVIDIA](https://www.nvidia.com/en-us/drivers/) · [AMD](https://www.amd.com/en/support/download/drivers.html) · [Intel](https://www.intel.com/content/www/us/en/download-center/home.html)), then re-run `setup`. CUDA runtime DLLs are bundled automatically — no CUDA Toolkit required.
- **GitHub API rate limit**: Shared networks or proxies can exhaust GitHub's anonymous limit (60 req/hr) during `update` / `self-update`. `llamactl` automatically uses authenticated credentials (5,000 req/hr) in this order:
  1. `GH_TOKEN` or `GITHUB_TOKEN` environment variable (e.g. `$env:GH_TOKEN = 'your_token'`);
  2. Automatic fallback to local GitHub CLI credentials when rate-limited (run `gh auth login` once — no env var needed);
  3. Initial engine setup (`setup`) uses direct download URLs and never hits GitHub API rate limits.

---

## Data Directory, Backup & Uninstall

All runtime data is stored in `data/` next to `llamactl.exe` (independent of your current working directory):

| Path | Contents |
| --- | --- |
| `data/engines/` | Official `llama.cpp` binaries and DLLs per `<tag>-<backend>` (older versions kept for rollback) |
| `data/models/` | Registered GGUF model copies |
| `data/config/` | Engine selection, port, model registry, and plaintext API key (keep in a user-private folder) |
| `data/cache/` | Resumable download staging and isolated upstream caches (engine zips cleaned after install) |
| `data/logs/` | Router logs (`server.log`) for troubleshooting |
| `data/runtime/` | Process state, directory lock, and generated model preset |

| Goal | Steps |
| --- | --- |
| **Backup or migrate** | `stop` → copy `data/config/` and `data/models/` (`engines/` is optional; re-run `setup` on the new machine) |
| **Remove engines, keep models** | Run `unsetup` (stops Router automatically) |
| **Full data reset** | `stop` → delete `data/` (or external `--data`/`LLAMACTL_DATA` folder) → re-run `setup` |
| **Complete uninstall** | `stop` → `unregister` (if registered to PATH) → delete the extracted folder (and any external data folder) |

---

## Building from Source

Requires Go 1.24 or newer:

```powershell
$env:CGO_ENABLED = '0'
go build -trimpath -o dist/llamactl.exe .
```

[Specification](SPEC.md) · [Model Catalog](recommendations.json) · [MIT License](LICENSE)

## Experimental Engines on Windows x64 (Basalt & Strata)

In `setup` on Windows x64, you can choose **Strata** or **Basalt** alongside `llama.cpp`. All three engines share the same unified operational commands (`start`, `stop`, `restart`, `status`, `key`, `update [--tag TAG]`, `rollback`, `unsetup`) and the shared model registry (`list`, `import`, `uninstall`):

- **Strata**: Downloads the official Strata Terminal into `data/engines/`, launches its interactive model preparation menu (or reuses a registered alias / JSON profile), validates via `serve --plan`, and starts in loopback offline mode with `llamactl`'s API key. CLI equivalent: `setup --engine strata --dir PATH --model PATH`. See [Strata Terminal docs](https://github.com/Niko1221/Strata/blob/main/docs/TERMINAL.md).
- **Basalt** (requires NVIDIA Blackwell GPU, compute capability 12.0+): Downloads the official Basalt binary and sets up an isolated `uv` Python environment under `data/engines/`, then downloads or reuses a `.basalt` pack and serves on loopback with `llamactl`'s API key file. CLI equivalent: `setup --engine basalt --exe PATH --model PATH`. See [Basalt platform guide](https://github.com/jesdga95/basalt/blob/main/docs/platforms.md).

### Ecosystem Differences Across Engines

- **Unified lifecycle & updates**: `start` / `stop` / `status` / `key` / `update [--tag TAG]` / `rollback` / `unsetup` work identically across `llama.cpp`, `Strata`, and `Basalt` (`rollback` supports both switching back to the previous engine and rolling back to the previous version of the same engine).
- **Model management**: `import` accepts GGUF files, `.basalt` packs, and Strata JSON profiles; `install OWNER/REPO FILE` supports GGUF and `.basalt` packs from Hugging Face. Uninstalling external imported entries removes only the registration and preserves original files.
- `start` and `restart` wait up to 10 minutes for readiness. The terminal shows elapsed time and the API check. On Windows, Strata and Basalt also show cumulative process reads when available. Cached reads count, so the number can differ from model size. An engine exit is reported immediately.
- Run `engine` to inspect the selection. Stop the server and use `setup --engine auto` for a one-time choice based on NVIDIA compute capability and VRAM, or specify `llama.cpp`, `strata` or `basalt`. Prepare external models interactively on first use. Start and restart reuse the saved selection and automatically choose and report a free loopback port if needed.
- **Model discovery & multi-model routing**: `recommend` suggests models by hardware or explicit `--engine`. `search` targets public GGUF repositories for `llama.cpp`; Strata prepares models through its own built-in installer (`setup --engine strata`). `llama.cpp` automatically routes across multiple local models in one server, while `Basalt` and `Strata` serve one configured model/profile per run (switch via `setup` and `restart`). Run `setup` at any time to switch between engines.
