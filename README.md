# llamactl

Windows 11 x64 的 llama.cpp 管理器。使用原版 llama.cpp Router，客户端直接连接原生 API。

## 一台新机器怎么用

1. 从 [GitHub Releases](https://github.com/caticat/llamactl/releases/latest) 下载 Windows x64 ZIP，解压到准备长期存放的位置，在该目录打开 PowerShell。预编译的 EXE 无需 Go、Python 或 Git。首次下载引擎和模型需要联网。若缺少 [Microsoft Visual C++ x64 运行库](https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist)，请安装一次。Vulkan 和 CUDA 还需要兼容的显卡驱动。
2. 运行 `.\llamactl.exe` 打开编号菜单，依次选 `setup`、`recommend`（可选）、`install`、`start`。每次操作后返回主菜单，输入 `0` 可退出菜单。也可以在同一个 PowerShell 窗口逐条运行：

```powershell
.\llamactl.exe setup
.\llamactl.exe recommend
.\llamactl.exe install
.\llamactl.exe start
```

| 步骤 | 需要做什么 |
| --- | --- |
| `setup` | 选择 CPU、Vulkan 或 CUDA。首次 Enter 选 CPU，之后 Enter 选当前后端。引擎和配套 DLL 自动下载、校验、解压。同后端已有引擎时复用。 |
| `recommend`（可选） | 按当前空闲显存和可用内存查看候选。已经选好模型时可以跳过。已有本地 GGUF 时可用 `import` 代替 `install`。 |
| `install` | 输入模型名或 Hugging Face 仓库 ID，选仓库和 GGUF 文件，按提示设置别名。 |
| `start` | 启动 Router。客户端的 Base URL 默认是 `http://127.0.0.1:8080/v1`，API Key 用 `key` 菜单查看，模型 ID 用 `list` 查看。 |
| `register`（可选） | 需要从任意目录运行时，用 `.\llamactl.exe register` 将 EXE 目录添加到当前用户 PATH。新开终端后可直接用 `llamactl`。解压位置确定后随时可做。 |

## 日常使用

- 开始使用时运行 `start`，用完运行 `stop`。可以用 `status` 查询状态。退出命令菜单后，后台 Router 继续运行。
- 加装、导入或删除模型时，按 `stop` → `install` / `import` / `uninstall` → `start` 操作。客户端在请求里使用模型别名，由 Router 自动切换模型。
- 更新引擎用 `update`，需要切回上一版本时用 `rollback`。运行中的 Router 需 `restart` 才会使用新选择的引擎。

## 卸载与彻底删除

| 目标 | 操作顺序 |
| --- | --- |
| 只删除一个模型 | `stop` → `uninstall` → 选择模型。要继续使用其他模型，再运行 `start`。 |
| 卸下引擎，保留模型和配置 | `unsetup` → 确认。它会先停止 Router，再删除引擎和受管引擎缓存。模型、配置、密钥和日志仍在，之后运行 `setup` 可重新准备引擎。 |
| 清空数据，但保留 EXE | `stop` → 删除 `data/`。这会一并清掉引擎、模型、配置、密钥、日志和下载进度。 |
| 彻底移除便携版 | `stop` → 曾注册 PATH 才执行 `unregister` → 删除整个解压目录。`unsetup` 可跳过，目录删除已经包括引擎。 |

使用了 `--data` 或 `LLAMACTL_DATA` 的部署，先用同一数据路径执行 `stop`。确认备份和删除范围后，还要单独删除那个外部数据目录。若曾手动设置 `LLAMACTL_DATA` 环境变量，彻底移除时可以一并清除。

## 命令参考

交互终端无参数时打开菜单，重定向或管道下无参数时显示帮助。可以直接提供参数跳过询问，适合脚本。

| 命令 | 用途 |
| --- | --- |
| `search [--limit N] [--urls] QUERY` | 搜索 Hugging Face GGUF 仓库，默认显示 10 个仓库 ID |
| `recommend [--refresh] [--cpu]` | 按当前可用显存和系统内存估算适合的模型 |
| `list` | 查看本地注册模型 |
| `install OWNER/REPO FILE [ALIAS]` | 安装公开仓库中的指定 GGUF 文件，FILE 支持仓库内子路径 |
| `import FILE [ALIAS]` | 复制并注册现有 GGUF，保留原件 |
| `uninstall ALIAS` | 删除当前数据目录内的已注册模型副本 |
| `setup [--backend cpu|vulkan|cuda]` | 准备引擎和随包依赖，可重复运行 |
| `unsetup [--yes]` | 停止 Router 并卸下引擎，保留模型、设置和密钥 |
| `update [--backend cpu|vulkan|cuda] [--tag TAG]` | 下载并选择官方引擎，保留历史版本 |
| `rollback` | 选择上一版引擎，下次启动生效 |
| `start [--yes] [--port PORT]` | 启动 Router，默认端口 8080 |
| `stop`、`restart`、`status` | 管理当前数据目录的 Router |
| `register`、`unregister` | 添加或移除 EXE 目录在当前用户 PATH 中的条目 |
| `key [path|show|rotate]` | 查看密钥文件位置、打印密钥或停止 Router 后轮转密钥 |
| `version` | 显示 CLI 版本、引擎标签和 llama.cpp 报告的版本 |

## 数据、备份与迁移

默认的 `data/` 在 EXE 旁，与终端当前目录无关。可用 `llamactl --data 'D:\llama-data' start` 或 `LLAMACTL_DATA` 指向独立的绝对路径，命令行优先。

备份或迁移前先停止 Router，复制 `config/` 和 `models/`。可选复制 `engines/`，也可以在新位置运行 `setup` 重新准备引擎。`config/` 含明文 API Key，请用当前用户专用目录保存数据和备份。升级 CLI 时先停止 Router，再替换 EXE。

## 推荐、输出与构建

- `recommend` 根据当前空闲显存和可用物理内存估算。可在菜单输入指定显存预算，或选择刷新目录。目录也可用 `recommend --refresh` 从公网更新，刷新后可离线查询。[模型目录](recommendations.json)
- 搜索默认只显示仓库 ID。`search --urls qwen` 可查看链接。终端中青色为标题、绿色为成功、黄色为提示、红色为错误。`NO_COLOR=1` 可关闭颜色。
- 若更新引擎时 GitHub 匿名 API 配额耗尽，可稍后重试或临时提供 `GH_TOKEN`。显卡驱动及系统运行库由用户维护。
- 源码构建需要 Go 1.24 或更新版本。在 PowerShell 设置 `$env:CGO_ENABLED = '0'`，再运行 `go build -trimpath -o dist/llamactl.exe .`。

[实现规格](SPEC.md) · [MIT 许可证](LICENSE)
