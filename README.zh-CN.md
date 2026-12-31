# llamactl

[English](README.md) | **简体中文**

> 一个干净、绿色便携的 `llama.cpp` 管理器（支持 **Windows 11 x64**、**Ubuntu LTS x64**、**macOS Apple Silicon / Intel**）——直接驱动原版 `llama.cpp` Router，让本地跑大模型回到“本来就该这么简单”的状态。

## 为什么做 llamactl

想在自己的 Windows 电脑上安安静静跑一个本地大模型，原本是一件很折腾的事：

- 翻 GitHub Releases 挑 CPU / Vulkan / CUDA 版本，还要操心驱动支不支持、DLL 齐不齐；
- 面对满屏的 GGUF 量化文件不知道自己的显卡能装多大，动辄下载几个 GB 一不小心就爆显存或断网重来；
- 每次换模型都要改启动参数、记端口、配密钥；而装一个重型桌面套壳工具，又总觉得臃肿、黑盒、卸载留一堆残留。

**`llamactl` 就是为了把这些琐碎全部省掉，同时把控制权完整留给你。**

它只有一个绿色单文件 `llamactl.exe`，不魔改推理引擎、不捆绑后台常驻服务、不往系统里乱写垃圾：

- **自动配好原版引擎**：按你的 NVIDIA 驱动自动匹配兼容的 CUDA（或 Vulkan / CPU）版本与配套 DLL，支持断点续传、一键更新和随时回滚；
- **看显存推荐模型**：实时读取剩余显存与内存，直接推荐合适大小的通用 / 推理 / 代码模型，选中即可下载校验并注册；
- **开箱即用原生 API**：一键启动原版 `llama.cpp` Router，自动生成密钥并展示完整连接信息，客户端按模型别名无缝自动切换；
- **干净来、干净走**：所有数据默认收在同级 `data/` 目录里，备份只需拷走文件夹，不用了删掉目录就一干二净。

---

## 快速开始（3 步跑起来）

### 1. 下载并解压

从 [GitHub Releases](https://github.com/caticat/llamactl/releases/latest) 下载对应系统的压缩包（无需 Go、Python 或 Git；首次下载引擎和模型需联网）：

- **Windows 11 x64**：`llamactl-vX.Y.Z-windows-x64.zip` → 右键 **全部解压缩**
- **Ubuntu LTS x64**：`llamactl-vX.Y.Z-ubuntu-x64.tar.gz` → `tar -xzf llamactl-*-ubuntu-x64.tar.gz && cd llamactl`
- **macOS（Apple Silicon / Intel）**：`llamactl-vX.Y.Z-macos-arm64.tar.gz`（或 `macos-x64`）→ `tar -xzf llamactl-*-macos-*.tar.gz && cd llamactl`

### 2. 打开菜单完成初始化

在解压目录打开终端运行：

```bash
# Windows (PowerShell)
.\llamactl.exe --lang zh   # 中文交互界面（省略 --lang 默认为英文）

# Ubuntu LTS / macOS
./llamactl --lang zh       # 中文交互界面
```

> 也可设置环境变量 `$env:LLAMACTL_LANG = 'zh'` 让每次启动默认使用中文。

主菜单顶部会显示当前引擎、Router 状态和模型数量，按功能分为 **启停 / Models / Engine / Connection & API key / Settings & updates**，首次使用按顺序操作即可：

1. **准备引擎（`setup`）**：选择 CPU、Vulkan 或 CUDA。首次运行若检测到 NVIDIA 驱动，按 Enter 默认选 CUDA，并根据本机驱动支持的最高 CUDA 版本自动匹配兼容的 CUDA 包与配套 DLL（无需装 CUDA Toolkit）；否则默认选 CPU。
2. **推荐并安装模型（`Models` → `recommend`）**：按当前空闲显存和内存列出多系列推荐模型（标注 `[通用]` / `[推理]` / `[代码]`），可直接按编号一键安装；也可以选 `install` 搜索 Hugging Face 仓库，或选 `import` 导入本地 GGUF。
3. **启动服务（`start`）**：启动 Router 后会自动显示完整的客户端连接信息。

也可以在 PowerShell 直接逐条运行命令行：

```powershell
.\llamactl.exe setup
.\llamactl.exe recommend
.\llamactl.exe install Qwen/Qwen3-8B-GGUF Qwen3-8B-Q4_K_M.gguf
.\llamactl.exe start
```

### 3. 连接客户端

`start` 和 `status` 会直接输出连接所需的全部信息，复制到任意 OpenAI 兼容客户端即可：

- **Base URL**：默认 `http://127.0.0.1:8080/v1`
- **API Key**：首次启动自动生成，保存在 `data/config/server.key`
- **Model ID**：已安装的模型别名，由 Router 自动切换加载

> 可选：在解压目录确定后，运行 `.\llamactl.exe register` 可将其加入当前用户 PATH，新开终端后即可在任意目录直接输入 `llamactl`。

---

## 日常使用

- **启停与查看**：`start` 启动、`stop` 停止、`status` 查看运行状态与连接信息。退出交互菜单后，后台 Router 继续运行。
- **增删模型**：
  - 安装（`install`）或导入（`import`）新模型时**无需先停服**；若 Router 正在运行，交互模式会询问是否立即重启以加载新模型，命令行模式运行 `restart` 生效。
  - 删除模型（`uninstall`）在交互模式下会自动提示停止并重启 Router；命令行模式需先 `stop`。
- **更新与切换引擎**：
  - `update` 升级当前激活的引擎（`llama.cpp`、`Strata` 或 `Basalt`，其中 `llama.cpp` CUDA 会按驱动自动匹配兼容的最高版本）；`rollback` 只保留**最近一份**上一引擎/版本用于回退，更早的旧版本会自动从 `data/engines/` 清理，避免长期占用大量磁盘空间。运行中的服务需 `restart` 生效。
  - 切换 CPU / Vulkan / CUDA，或在升级 NVIDIA 驱动后想启用更高版本 CUDA，直接重新运行 `setup`（或 `update`）再 `restart` 即可，**无需先 `unsetup`**（旧版引擎会保留用于 `rollback`；如需释放旧引擎磁盘空间再执行 `unsetup` 后重跑 `setup`）。
  - `self-update`（需先 `stop`）自动从 GitHub Releases 更新 `llamactl.exe`，旧版保留为 `llamactl.exe.previous`。
  - `recommend` 内置多系列主流模型（Qwen3、Qwen2.5-Coder、DeepSeek-R1-Distill、Gemma 3、Llama 3），并在本地缓存超过 7 天时自动静默检查更新（离线自动回退）；也可随时用 `recommend --refresh` 手动刷新。

---

## 命令速查

交互终端无参数打开菜单，非交互或重定向下无参数显示帮助；提供参数即可跳过交互，适合脚本。

| 分类 | 命令 | 说明 |
| --- | --- | --- |
| **启停与连接** | `start` / `restart [--port PORT] [--yes]` | 启动或重启 Router（默认端口 8080，`--yes` 缺引擎时自动装 CPU） |
| | `stop` / `status` | 停止 Router，或查看运行状态与完整连接信息 |
| | `key [show\|path\|rotate]` | 显示 API Key、密钥文件路径或更换密钥（`rotate` 需先 `stop`） |
| **模型管理** | `recommend [--refresh] [--cpu \| --vram-mib N]` | 按当前空闲显存/内存推荐模型（交互模式可直接一键安装） |
| | `install OWNER/REPO FILE [ALIAS]` | 下载并注册单文件 GGUF（默认别名自动规范化） |
| | `list` / `import FILE [ALIAS]` / `uninstall ALIAS` | 查看、导入本地 GGUF 或删除本地模型 |
| | `search [--limit N] [--urls] QUERY` | 搜索 Hugging Face GGUF 仓库。终端每页 20 条，n/p 翻页，按编号安装。管道或重定向自动输出全部匹配结果，可用 --limit 限制总条数。 |
| **引擎管理** | `setup [--backend cpu\|vulkan\|cuda]` | 准备或切换 llama.cpp 后端（直链基线包，免 GitHub API 限流） |
| | `update [--tag TAG]` / `rollback` | 升级当前后端的 llama.cpp 或回滚到上一版本 |
| | `unsetup [--yes]` | 停止服务并移除引擎与引擎缓存，保留模型和配置 |
| **工具与设置** | `self-update` / `version` | 更新 llamactl 本身，或查看 CLI 与引擎版本 |
| | `register` / `unregister` | 添加或移除当前用户 PATH |

> 全局参数：`--data ABSOLUTE_PATH` 指定独立数据目录（或环境变量 `LLAMACTL_DATA`）；`--lang zh` 切换中文交互界面与帮助（或环境变量 `LLAMACTL_LANG=zh`）；`NO_COLOR=1` 关闭终端颜色。

---

## 系统依赖与常见问题

大多数 Windows 11 机器已自带所需运行库和驱动，遇到报错再按以下排查：

- **缺少 `MSVCP140.dll` / `VCRUNTIME140.dll`**：安装或修复 [Microsoft Visual C++ x64 运行库](https://aka.ms/vc14/vc_redist.x64.exe)（仅装了 x86 不够，需要 x64；详见 [Microsoft 说明](https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist)）。
- **GPU 不可用（仅 Vulkan / CUDA）**：在 **设备管理器 → 显示适配器** 确认显卡与驱动正常（若只显示 Microsoft 基本显示适配器，请安装厂商驱动：[NVIDIA](https://www.nvidia.com/en-us/drivers/) · [AMD](https://www.amd.com/en/support/download/drivers.html) · [Intel](https://www.intel.com/content/www/us/en/download-center/home.html)），完成后重新运行 `setup`。CUDA 配套 DLL 由 llamactl 自动管理，无需安装完整 CUDA Toolkit。
- **GitHub API 限流**：公共网络或共享代理节点容易耗尽 GitHub 匿名 API 额度（每小时 60 次），导致 `update` / `self-update` 报错。`llamactl` 会按以下顺序自动使用认证凭据（额度提升至每小时 5000 次）：
  1. 环境变量 `GH_TOKEN` 或 `GITHUB_TOKEN`（PowerShell 临时设置：`$env:GH_TOKEN = '你的Token'`）；
  2. 若未设置环境变量且触发限流，自动尝试读取本机 GitHub CLI 凭据（安装并执行一次 `gh auth login` 后即可自动生效，无需再手动配环境变量）。
  3. 仅首次初始化引擎时请用 `setup`（走官方直链，不消耗 GitHub API 额度）。

---

## 数据目录、备份与卸载

所有运行数据默认存放在 `llamactl.exe` 同级的 `data/` 目录（便携设计，与终端当前工作目录无关）：

| 目录 | 内容 |
| --- | --- |
| `data/engines/` | 按 `<版本>-<后端>` 存放的 llama.cpp 与 DLL（旧版用于回滚） |
| `data/models/` | 已安装/导入的 GGUF 模型副本 |
| `data/config/` | 引擎选择、端口、模型注册表与 API Key（含明文密钥，注意目录权限） |
| `data/cache/` | 支持断点续传的下载暂存与隔离缓存（引擎包安装后自动清理） |
| `data/logs/` | Router 日志（排查启动或推理失败） |
| `data/runtime/` | 进程状态、目录锁与临时模型配置 |

| 常见维护目标 | 操作步骤 |
| --- | --- |
| **备份或迁移** | 先 `stop`，复制 `data/config/` 和 `data/models/`（`engines/` 可选，也可在新位置重新 `setup`） |
| **卸下引擎，保留模型** | 运行 `unsetup`（会自动先停服） |
| **完整重置运行数据** | `stop` → 删除 `data/`（或外部 `--data`/`LLAMACTL_DATA` 目录）→ 重新 `setup` |
| **彻底卸载便携版** | `stop` → 如曾注册 PATH 则执行 `unregister` → 删除整个解压目录（如用了外部数据目录也一并删除） |

---

## 源码构建

需要 Go 1.24 或更高版本：

```powershell
$env:CGO_ENABLED = '0'
go build -trimpath -o dist/llamactl.exe .
```

[实现规格](SPEC.md) · [模型推荐目录](recommendations.json) · [MIT 许可证](LICENSE)

## Windows x64 上的实验性引擎（Basalt 与 Strata）

在 Windows x64 运行 `setup` 时，除 `llama.cpp` 外还可以选择 **Strata** 或 **Basalt**。三者共用同一套运维命令（`start`、`stop`、`restart`、`status`、`key`、`update [--tag TAG]`、`rollback`、`unsetup`）及统一模型清单（`list`、`import`、`uninstall`）：

- **Strata**：自动下载官方 Strata Terminal 到 `data/engines/`，进入模型准备界面（或复用已登记别名 / JSON 配置），通过 `serve --plan` 预检后以本机监听与离线模式启动，自动使用 `llamactl` 的 API 密钥。命令行等价：`setup --engine strata --dir PATH --model PATH`。详见 [Strata Terminal 文档](https://github.com/Niko1221/Strata/blob/main/docs/TERMINAL.md)。
- **Basalt**（需要 NVIDIA Blackwell 50 系显卡，计算能力 12.0+）：自动下载官方 Basalt 程序并在 `data/engines/` 下建立隔离的 `uv` Python 环境，下载或复用 `.basalt` 模型包后监听本机并使用 `llamactl` 的密钥文件。命令行等价：`setup --engine basalt --exe PATH --model PATH`。详见 [Basalt 平台说明](https://github.com/jesdga95/basalt/blob/main/docs/platforms.md)。

### 三种引擎的生态差异说明

- **完全统一的运维与升级**：`start` / `stop` / `status` / `key` / `update [--tag TAG]` / `rollback` / `unsetup` 在三者上体验一致（`rollback` 同时支持跨引擎切回与同引擎版本回滚）。
- **模型管理**：`import` 统一支持 GGUF、`.basalt` 模型包与 Strata JSON 配置；`install OWNER/REPO FILE` 支持 Hugging Face 上的 GGUF 与 `.basalt` 包；`uninstall` 外部导入条目时仅移除登记、保留原文件。
- `start` 和 `restart` 最多等待 10 分钟。终端显示经过时间和接口检查阶段，Windows 上的 Strata、Basalt 还会显示进程累计读取量（含缓存读取，可能与模型大小不同）。引擎提前退出会立即报错。
- `engine` 查看当前引擎和硬件推荐。停止服务后，运行 `setup --engine auto` 按 NVIDIA 算力和显存选择一次并保存。也可指定 `llama.cpp`、`strata` 或 `basalt`。首次配置外部引擎时在终端中选择模型。`start` 和 `restart` 沿用已保存的引擎，端口不可用时自动分配空闲端口并显示实际地址。
- **模型发现与多模型切换**：`recommend` 根据硬件推荐引擎和模型，也可用 `--engine` 指定。`search` 面向 `llama.cpp` 的 GGUF 生态；Strata 通过自带安装器准备模型（在 `setup` 中选择）。`llama.cpp` 支持单次启动自动按别名切换多模型，而 `Basalt` 和 `Strata` 每次启动绑定单个模型/配置（需通过 `setup` 切换后 `restart` 生效）。随时运行 `setup` 即可在三种引擎间切换。
