# llamactl

Windows 11 x64 的 llama.cpp 管理器。使用原版 llama.cpp Router，客户端直接连接原生 API。

## 一台新机器怎么用

### 1. 检查并安装系统依赖

**Visual C++ x64 运行库（所有后端）**

1. 打开 **设置 → 应用 → 已安装的应用**，搜索 `Microsoft Visual C++`。已有 v14 系列的 **x64** Redistributable 且 `setup` 能正常运行，可以跳过安装。
2. 缺少时，下载并运行 [Microsoft 官方 x64 安装程序](https://aka.ms/vc14/vc_redist.x64.exe)。接受许可条款，点击 **安装**，按提示授权。完成后关闭安装程序，若提示重启则先重启。只有 x86 版本时仍需安装 x64。若 `setup` 报缺少 `MSVCP140.dll` 或 `VCRUNTIME140.dll`，安装或修复 x64 运行库后再试。[Microsoft 版本和下载说明](https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist)

**显卡驱动（仅 Vulkan / CUDA）**

1. 打开 **设备管理器 → 显示适配器**，确认显卡型号。CUDA 选 NVIDIA 显卡，Vulkan 需要该显卡及驱动支持 Vulkan。仅使用 CPU 时跳过本节。[Microsoft 查看显卡型号的步骤](https://support.microsoft.com/en-us/windows/hardware/display-graphics/troubleshoot-external-monitor-connections-in-windows)
2. 驱动已安装且兼容时可以直接使用。如果只显示 **Microsoft 基本显示适配器**，或 `setup` 提示找不到兼容的 GPU，请按笔记本或整机型号到电脑厂商支持页下载驱动，或按显卡型号和 Windows 11 x64 到显卡厂商下载。运行安装程序，按提示完成，要求重启时先重启。[NVIDIA 驱动](https://www.nvidia.com/en-us/drivers/) · [AMD 驱动](https://www.amd.com/en/support/download/drivers.html) · [Intel 驱动](https://www.intel.com/content/www/us/en/download-center/home.html)
3. 回到 `setup`，重新选择 Vulkan 或 CUDA。显示 `Engine ready` 后即可继续。CUDA 后端的配套 DLL 由 llamactl 下载，无需另装完整的 CUDA Toolkit。

### 2. 解压并运行 llamactl

1. 从 [GitHub Releases](https://github.com/caticat/llamactl/releases/latest) 下载 Windows x64 ZIP，在资源管理器中右键 ZIP，选择 **全部解压缩**。把解压后的文件夹放在准备长期存放的位置，在含 `.llamactl.exe` 的目录打开 PowerShell。预编译的 EXE 无需 Go、Python 或 Git。首次下载引擎和模型需要联网。
2. 运行 `.llamactl.exe` 打开编号菜单，依次选 `setup`、`recommend`（可选）、`install`、`start`。每次操作后返回主菜单，输入 `0` 可退出菜单。也可以在同一个 PowerShell 窗口逐条运行：

```powershell
.\llamactl.exe setup
.\llamactl.exe recommend
.\llamactl.exe install
.\llamactl.exe start
```

| 步骤 | 需要做什么 |
| --- | --- |
| `setup` | 选择 CPU、Vulkan 或 CUDA。首次交互选择会检测 NVIDIA 驱动，检测成功时 Enter 选 CUDA，否则选 CPU。之后 Enter 选当前后端。CUDA 的引擎包与运行库包并行下载，最多同时下载两个文件，进度和速度按总量显示。引擎和模型下载均显示进度、百分比、已下载大小和传输速度。引擎和配套 DLL 自动下载、校验、解压。同后端已有引擎时复用。 |
| `recommend`（可选） | 按当前空闲显存和可用内存查看候选。已经选好模型时可以跳过。已有本地 GGUF 时可用 `import` 代替 `install`。 |
| `install` | 输入模型名或 Hugging Face 仓库 ID，选仓库和 GGUF 文件，按提示设置别名。 |
| `start` | 启动 Router。客户端的 Base URL 默认是 `http://127.0.0.1:8080/v1`，API Key 用 `key` 菜单查看，模型 ID 用 `list` 查看。 |
| `register`（可选） | 需要从任意目录运行时，用 `.\llamactl.exe register` 将 EXE 目录添加到当前用户 PATH。新开终端后可直接用 `llamactl`。解压位置确定后随时可做。 |

## 日常使用

- 开始使用时运行 `start`，用完运行 `stop`。可以用 `status` 查询状态。退出命令菜单后，后台 Router 继续运行。
- 加装、导入或删除模型时，按 `stop` → `install` / `import` / `uninstall` → `start` 操作。客户端在请求里使用模型别名，由 Router 自动切换模型。
- 想换 CPU、Vulkan 或 CUDA 时重新运行 `setup` 选择。直接输入 `update` 更新当前后端的 llama.cpp，无需参数，需要切回上一版本时用 `rollback`。运行中的 Router 需 `restart` 才会使用新选择的引擎。

## 卸载与彻底删除

| 目标 | 操作顺序 |
| --- | --- |
| 只删除一个模型 | `stop` → `uninstall` → 选择模型。要继续使用其他模型，再运行 `start`。 |
| 卸下引擎，保留模型和配置 | `unsetup` → 确认。它会先停止 Router，再删除引擎和受管引擎缓存。模型、配置、密钥和日志仍在，之后运行 `setup` 可重新准备引擎。 |
| 清空数据，但保留 EXE | `stop` → 删除 `data/`。详见[完整重置运行数据](#完整重置运行数据)。 |
| 彻底移除便携版 | `stop` → 曾注册 PATH 才执行 `unregister` → 删除整个解压目录。`unsetup` 可跳过，目录删除已经包括引擎。 |

使用了 `--data` 或 `LLAMACTL_DATA` 的部署，先用同一数据路径执行 `stop`。确认备份和删除范围后，还要单独删除那个外部数据目录。若曾手动设置 `LLAMACTL_DATA` 环境变量，彻底移除时可以一并清除。

### 完整重置运行数据

1. 使用原数据路径执行 `stop`，然后退出菜单。
2. 保留 `llamactl.exe`，删除 EXE 旁的 `data/`。如果原来通过 `--data` 或 `LLAMACTL_DATA` 指向外部目录，就删除那个数据目录。需要留存旧模型或密钥时，可以把数据目录整体移到别处。
3. 运行 `setup`，程序会创建新的数据目录。引擎和模型可重新下载或导入。

删除数据目录会清掉引擎、模型、配置、API 密钥、缓存、下载进度和日志。这一流程可以跳过 `unsetup`。显卡驱动、Visual C++ 运行库和用户 PATH 由 Windows 单独管理。

## 命令参考

交互终端无参数时打开菜单，重定向或管道下无参数时显示帮助。可以直接提供参数跳过询问，适合脚本。

| 任务 | 命令 | 用途 |
| --- | --- | --- |
| 准备与选模型 | `setup` | 下载并准备 llama.cpp 引擎及运行库。 |
| | `recommend` | 按当前可用显存和内存推荐模型。 |
| | `search` | 搜索 Hugging Face GGUF 仓库。 |
| | `install` / `import` | 下载模型，或复制现有 GGUF，并注册模型别名。 |
| | `list` | 查看本地模型及别名。 |
| 启停与连接 | `start` / `status` / `stop` / `restart` | 启动、检查、停止或重启 Router。status 显示选中的后端，Router 运行时也显示正在使用的后端。 |
| | `key` | 查看 API Key、文件位置或更换密钥。 |
| 更新与维护 | `update` | 更新 llama.cpp。日常直接运行，沿用当前后端。 |
| | `self-update` | 先停止 Router，再用本命令从 GitHub 更新 llamactl 本身。 |
| | `rollback` | 选回上一版 llama.cpp，下次启动生效。 |
| | `version` | 查看 llamactl 和 llama.cpp 版本。 |
| | `uninstall` / `unsetup` | 删除选定模型，或移除引擎并保留模型。 |
| | `register` / `unregister` | 添加或移除当前用户 PATH 中的 EXE 目录。 |
| | `help` / `--help` | 查看终端命令帮助。 |

### 参数说明

直接运行 setup、install、recommend、key 等命令时，终端会按需显示菜单。update、start、stop、status、list、version、self-update 等命令可以直接运行。以下参数供需要指定行为时使用。

| 命令 | 参数用途 |
| --- | --- |
| 全局 --data ABSOLUTE_PATH | 放在命令前，为本次操作指定绝对数据目录。 |
| search | QUERY 是搜索词，--limit N 限制结果条数，--urls 输出完整仓库链接。 |
| recommend | --refresh 获取新版推荐目录，--cpu 只看 CPU 建议，--vram-mib N 用给定的可用显存 MiB 估算。 |
| install | OWNER/REPO 是 Hugging Face 仓库，FILE 是仓库里的 GGUF 路径，ALIAS 是可选的本地模型名。 |
| import / uninstall | import 的 FILE 是本地 GGUF 路径，可选 ALIAS。uninstall 的 ALIAS 是 list 显示的模型名。 |
| setup | --backend 可直接选择 cpu、vulkan 或 cuda，省略时用终端菜单。 |
| update | 省略参数即可更新当前后端，首次没有后端时使用 CPU。--tag 用于指定当前后端的 llama.cpp 发布标签，例如 b12974。切换后端请重新运行 setup。 |
| start / restart | --port PORT 指定本机监听端口，默认沿用设置，新安装默认 8080。--yes 在未安装引擎时直接准备 CPU 引擎。 |
| unsetup | --yes 跳过卸下引擎的确认。 |
| key | path 显示密钥文件路径，show 显示密钥，rotate 替换密钥。具体操作见下文。 |

## 更新哪些组件

llama.cpp 是本项目的推理引擎。这里的后端指 llama.cpp 执行推理的方式。直接运行 update 会沿用当前的 CPU、Vulkan 或 CUDA。要换运行方式，重新运行 setup 并选择 CPU、Vulkan 或 CUDA。setup 会复用所选后端的已有引擎，或准备该后端的引擎。正在运行的 Router 可用 restart 切换。

| 组件 | 更新方式 |
| --- | --- |
| llama.cpp 引擎 | `update` 从官方 llama.cpp 发布版下载所选后端的 Windows x64 程序及配套 DLL。之前选中的引擎版本可用 `rollback` 切回。运行中的 Router 要 `restart` 才会切换。 |
| llamactl 本身 | v0.4.3 起，先 `stop`，再执行 `self-update`，或从主菜单选择 Update llamactl itself。完成后重新打开程序。旧版本可从 [llamactl Releases](https://github.com/caticat/llamactl/releases) 下载 ZIP，解压并替换原来的 EXE。 |
| 模型文件 | 用 `install` 下载或用 `import` 导入。可以给新版取新别名并与旧版并存，再按需用 `uninstall` 移除旧版。 |
| 模型推荐目录 | 用 `recommend --refresh` 刷新候选目录。 |
| 显卡驱动和 VC++ 运行库 | 由用户通过厂商或 Microsoft 的安装程序更新。 |

自更新从 GitHub Release 下载便携 ZIP，校验 SHA-256 后替换 EXE，并把上一版保存在 llamactl.exe.previous。若 GitHub API 提示限流，可以稍后重试。

## Router API 密钥

每个数据目录有一把当前有效的 API Key，所有连接到该 Router 的客户端共用，模型之间也共用。默认保存在 EXE 旁的 `data/config/server.key`。首次启动或首次查看密钥时，如果文件还不存在，程序会自动生成。

| 命令 | 行为 |
| --- | --- |
| `key path` | 显示密钥文件的绝对路径。 |
| `key show` | 显示当前密钥明文，复制到客户端的 API Key 字段。 |
| `key rotate` | 先执行 `stop`，再用此命令生成新密钥并覆盖旧密钥。之后用 `key show` 复制新密钥，更新客户端，再执行 `start`。旧密钥随之失效。 |

## 数据、备份与迁移

### 运行目录与下载位置

setup 下载的 ZIP 暂存在 data/cache/engines/，中断后可续传。校验通过后解压到 data/engines/<版本>-<后端>/，安装成功后清理 ZIP 暂存。默认 data/ 位于 EXE 旁，指定 --data 或 LLAMACTL_DATA 后，这些子目录随数据根目录移动。

便携版解压后，运行目录顶层只有 `llamactl.exe`；首次准备引擎或安装模型时会建立 `data/`。从源码构建时，项目里的 `dist/` 就是这个运行目录。

| EXE 旁的路径 | 存放内容 | 何时使用 |
| --- | --- | --- |
| `data/engines/` | 按版本和后端分开的 llama.cpp 程序、DLL | setup、update 将校验通过的包解压到这里，旧版本可用于回滚 |
| `data/models/` | 已安装或导入的 GGUF 模型副本 | Router 加载模型；备份时与 config 一起复制 |
| `data/config/` | 引擎选择、端口、模型注册信息和 API 密钥 | 重启或更换 EXE 后继续使用 |
| `data/cache/` | 下载暂存和可重建的缓存 | 引擎压缩包在 engines 子目录中续传，安装成功后移除；模型下载暂存也在 cache 内 |
| `data/logs/` | Router 日志 | 启动或推理失败时排查 |
| `data/runtime/` | 进程状态、目录锁和生成的模型配置 | 管理本次运行的 Router |

发布 ZIP 和打包用的 `package/` 属于开发产物。本地保留时放在项目的 `artifacts/releases/<版本>/`，与 `dist/` 分开。下载便携版的用户只需解压 ZIP。

要从零重测，可按[完整重置运行数据](#完整重置运行数据)操作。


默认的 `data/` 在 EXE 旁，与终端当前目录无关。可用 `llamactl --data 'D:\llama-data' start` 或 `LLAMACTL_DATA` 指向独立的绝对路径，命令行优先。

备份或迁移前先停止 Router，复制 `config/` 和 `models/`。可选复制 `engines/`，也可以在新位置运行 `setup` 重新准备引擎。`config/` 含明文 API Key，请用当前用户专用目录保存数据和备份。升级 CLI 时先停止 Router，再替换 EXE。

## 推荐、输出与构建

- `recommend` 根据当前空闲显存和可用物理内存估算。可在菜单输入指定显存预算，或选择刷新目录。目录也可用 `recommend --refresh` 从公网更新，刷新后可离线查询。[模型目录](recommendations.json)
- 搜索默认只显示仓库 ID。`search --urls qwen` 可查看链接。终端中青色为标题、绿色为成功、黄色为提示、红色为错误。`NO_COLOR=1` 可关闭颜色。
- 若更新引擎时 GitHub 匿名 API 配额耗尽，可稍后重试或临时提供 `GH_TOKEN`。显卡驱动及系统运行库由用户维护。
- 源码构建需要 Go 1.24 或更新版本。在 PowerShell 设置 `$env:CGO_ENABLED = '0'`，再运行 `go build -trimpath -o dist/llamactl.exe .`。

[实现规格](SPEC.md) · [MIT 许可证](LICENSE)
