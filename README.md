# llamactl

Windows 11 x64 上的 llama.cpp 管理器。由原版 llama.cpp Router 按请求中的模型 ID 加载、切换和卸载模型，客户端直接访问原生 API。Go 标准库实现，构建无需 cgo。

## 快速开始

从 [GitHub Releases](https://github.com/caticat/llamactl/releases/latest) 下载 Windows x64 ZIP，解压后在文件夹内打开 PowerShell。直接运行 `.\llamactl.exe`，输入编号即可完成引擎准备、模型安装和启动。输入 0 取消。也可以直接运行单项命令：

```powershell
.\llamactl.exe setup
.\llamactl.exe install
.\llamactl.exe start
.\llamactl.exe key
```

- `setup` 会列出 CPU、Vulkan、CUDA。首次 Enter 选择 CPU，之后 Enter 选择当前后端。相同后端的现有引擎会复用，不重新下载。下载完成后自动解压、检查和启用，CUDA 包括配套 DLL。
- Windows 11 x64 需要联网下载引擎和模型。官方引擎依赖 Microsoft Visual C++ x64 运行库，若缺失，用户需从 [Microsoft](https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist) 安装一次。用 GPU 时还需要兼容驱动，CPU 模式不依赖 GPU 驱动。预编译的 EXE 无需安装 Go、Python 或 Git。
- 客户端 Base URL 为 http://127.0.0.1:8080/v1，API Key 在 `key` 菜单中查看，模型 ID 在 `list` 查看。首次 `start` 如果还没有引擎，也会让你选择后端。
- 源码构建需要 Go 1.24 或更新版本。设置 CGO_ENABLED=0 后，运行 go build -trimpath -o dist/llamactl.exe .。

| 命令 | 用途 |
| --- | --- |
| `search [--limit N] [--urls] QUERY` | 搜索 Hugging Face GGUF 仓库，默认显示 10 个仓库 ID |
| `recommend [--refresh] [--cpu]` | 按当前可用显存和系统内存估算适合的模型 |
| `list` | 查看本地注册模型 |
| `install OWNER/REPO FILE [ALIAS]` | 安装公开仓库中的指定 GGUF 文件，FILE 支持仓库内子路径 |
| `import FILE [ALIAS]` | 复制并注册现有 GGUF，保留原件 |
| `uninstall ALIAS` | 删除当前数据目录内的已注册模型副本 |
| `setup [--backend cpu\|vulkan\|cuda]` | 准备引擎和随包依赖，可重复运行 |
| `unsetup [--yes]` | 停止 Router 并卸下引擎，保留模型、设置和密钥 |
| `update [--backend cpu\|vulkan\|cuda] [--tag TAG]` | 下载并选择官方引擎，保留历史版本 |
| `rollback` | 选择上一版引擎，下次启动生效 |
| `start [--yes] [--port PORT]` | 启动 Router，默认端口 8080 |
| `stop`、`restart`、`status` | 管理当前数据目录的 Router |
| `register`、`unregister` | 添加或移除 EXE 目录在当前用户 PATH 中的条目 |
| `key [show\|rotate]` | 显示密钥文件位置、显式打印密钥、生成新密钥 |
| `version` | 显示 CLI 版本、所选引擎标签及二进制报告的 llama.cpp 版本，服务运行时显示所用引擎标签 |

安装、导入、卸载模型和轮转密钥前先停止当前数据目录的 Router。交互终端无参数时打开菜单，重定向或管道下无参数仍显示帮助。可显式指定选项跳过询问，例如 `setup --backend vulkan`、`install OWNER/REPO FILE [ALIAS]`、`unsetup --yes`。非交互的空参数 setup 沿用当前后端，首次默认 CPU。若 GitHub 的匿名 API 配额耗尽，可稍后重试或临时向进程提供 `GH_TOKEN`。操作持久化数据的命令共用一把按目录的锁。

## 输出和硬件推荐

- 搜索默认只显示仓库 ID，每行一条。需要直接打开的链接时用 `search --urls qwen`。彩色终端中，青色是标题，绿色是操作成功，黄色是提示，红色是错误。设置 `NO_COLOR=1` 可关闭颜色。重定向和管道输出使用纯文本。
- `llamactl recommend` 按空闲显存和可用物理内存分别列出候选；用 `--cpu` 只看内存候选，或用 `--vram-mib 8192` 模拟指定的可用显存。候选显示下载大小、估算内存和安装命令。模型由你自行安装。
- 内置目录可离线查询。维护者更新 GitHub 上的 [模型目录](recommendations.json) 后，运行 `llamactl recommend --refresh` 可把新数据下载到当前数据目录。显存和内存每次运行时重新检测。详情见 [SPEC.md](SPEC.md)。
- `update` 只更新 llama.cpp 和所需的随包运行库。若 GPU 后端提示驱动不兼容，用户自行更新驱动，或选择 CPU。CLI 不安装、更新或回滚显卡驱动。

## 部署、备份与迁移

部署目录放置 `llamactl.exe`。默认的数据入口 `data/` 位于 EXE 旁，和执行命令时所在目录无关。`llamactl --data D:llama-data start` 可将全部数据独立存放，也可设置 `LLAMACTL_DATA`。两种方式均要求绝对路径，命令行优先。

完全移除时，先执行 stop，再删除整个解压目录。使用过 `register` 的，删除 EXE 前先执行 `unregister`；使用过独立 --data 或 LLAMACTL_DATA 的，其指向的数据目录单独处理。unsetup 清除引擎、引擎下载暂存和 llamactl 的 CUDA 缓存，保留模型、模型下载进度、设置、API Key 和日志。重新 setup 即可继续使用。

备份或迁移时先停止 Router，复制 `config/` 和 `models/`。可选复制 `engines/`，或者在新位置重新运行 `update` 安装引擎。`config/` 含明文 API Key，请将数据存放在当前用户专用目录，并以相同权限保护备份。升级 CLI 时替换 EXE 即可。迁移旧部署可逐个 `import` 模型，再用新地址和密钥连接客户端。

实现约定、完整目录结构和支持范围见 [SPEC.md](SPEC.md)。本项目采用 [MIT 许可证](LICENSE)。
