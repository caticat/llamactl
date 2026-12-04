# llamactl

Windows 11 x64 上的 llama.cpp 管理器。由原版 llama.cpp Router 按请求中的模型 ID 加载、切换和卸载模型，客户端直接访问原生 API。Go 标准库实现，构建无需 cgo。

## 快速开始

构建需要 Go 1.24 或更新版本。在 PowerShell 运行：

```powershell
$env:CGO_ENABLED = '0'
go build -trimpath -o dist/llamactl.exe .
.\dist\llamactl.exe --help
.\dist\llamactl.exe import 'D:\models\example.gguf' example
.\dist\llamactl.exe start
.\dist\llamactl.exe key show
```

首次需要引擎时，`start` 会询问是否安装官方 CPU 版。客户端的 Base URL 为 `http://127.0.0.1:8080/v1`，API Key 从 `llamactl key show` 获取，模型 ID 使用 `llamactl list` 列出的别名。需要 GPU 时先运行 `llamactl update --backend vulkan` 或 `llamactl update --backend cuda`，再重启。CUDA 使用上游 12.4 x64 包和配套 DLL，仍需要兼容的 NVIDIA 驱动。

| 命令 | 用途 |
| --- | --- |
| `search QUERY` | 搜索 Hugging Face GGUF 仓库并显示文件列表入口 |
| `list` | 查看本地注册模型 |
| `install OWNER/REPO FILE [ALIAS]` | 安装公开仓库中的指定 GGUF 文件，FILE 支持仓库内子路径 |
| `import FILE [ALIAS]` | 复制并注册现有 GGUF，保留原件 |
| `uninstall ALIAS` | 删除当前数据目录内的已注册模型副本 |
| `update [--backend cpu|vulkan|cuda] [--tag TAG]` | 下载并选择官方引擎，保留历史版本 |
| `rollback` | 选择上一版引擎，下次启动生效 |
| `start [--yes] [--port PORT]` | 启动 Router，默认端口 8080 |
| `stop`、`restart`、`status` | 管理当前数据目录的 Router |
| `register`、`unregister` | 添加或移除 EXE 目录在当前用户 PATH 中的条目 |
| `key [show|rotate]` | 显示密钥文件位置、显式打印密钥、生成新密钥 |
| `version` | 显示 CLI 和所选引擎版本 |

安装、导入、卸载和密钥轮转前先停止当前数据目录的 Router。无参数显示帮助。若 GitHub 的匿名 API 配额耗尽，可稍后重试或临时向进程提供 `GH_TOKEN`。操作持久化数据的命令共用一把按目录的锁。

## 部署、备份与迁移

部署目录放置 `llamactl.exe`。默认的数据入口 `data/` 位于 EXE 旁，和执行命令时所在目录无关。`llamactl --data D:llama-data start` 可将全部数据独立存放，也可设置 `LLAMACTL_DATA`。两种方式均要求绝对路径，命令行优先。

备份或迁移时先停止 Router，复制 `config/` 和 `models/`。可选复制 `engines/`，或者在新位置重新运行 `update` 安装引擎。`config/` 含明文 API Key，请将数据存放在当前用户专用目录，并以相同权限保护备份。升级 CLI 时替换 EXE 即可。迁移旧部署可逐个 `import` 模型，再用新地址和密钥连接客户端。

实现约定、完整目录结构和支持范围见 [SPEC.md](SPEC.md)。本项目采用 [MIT 许可证](LICENSE)。
