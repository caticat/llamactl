# llamactl 0.4 规格

## 运行结构

```text
deployment/
  llamactl.exe
  data/
    engines/    官方引擎，<tag>-<backend> 分版本
    models/     已注册的 GGUF 副本
    config/     settings.json、models.json、server.key
    cache/      可续传下载、导入暂存和隔离的上游缓存
    logs/       server.log
    runtime/    目录锁、Router 状态和生成的临时模型 preset
```

源代码和部署数据分开，编译到 `dist/`。EXE 旁 `data/` 是默认数据入口，也支持在其他盘独立存放。配置和模型备份需要一起复制。配置文件通过同目录暂存、同步和 Windows 替换操作写入。模型注册先写元数据再发布完整文件，中断后的缺失条目对 Router 和 list 不可见。配置中保存相对身份，模型路径在每次启动时由当前数据目录生成。

## 引擎与服务

setup 使用内置校验值下载验证过的官方构建 b12974，直接下载上游资产，不依赖 GitHub API 配额。已选且可用的同后端引擎会复用。GPU setup 验证所选引擎能枚举 GPU，再切换所选版本。unsetup 先停止当前数据目录的 Router，清除引擎选择并移除 engines/、cache/engines/ 和 cache/cuda/。保留模型和模型下载进度、配置、端口、密钥及日志。旧版把下载暂存混在根缓存，unsetup 仅删除能用内置引擎校验值识别的旧暂存文件。install 只安装模型。默认模式下，管理器创建的引擎、模型、设置、日志和缓存均在 EXE 旁的 data/ 内，显卡驱动及 VC++ 系统运行库由用户维护。

引擎更新读取 ggml-org/llama.cpp 官方 GitHub Releases，选择最近发布且包含所需 Windows x64 资产的构建，可显式指定 tag。CUDA 后端动态发现发布包中所有成对的 `llama-*-win-cuda-<ver>-x64.zip` 与 `cudart-llama-bin-win-cuda-<ver>-x64.zip`，根据 `nvidia-smi` 报告的驱动最高支持 CUDA 版本自动选择兼容的最高版本（无法读取驱动版本时回退到最低可用版本）；若驱动过旧不兼容任何可用版本则提示更新驱动。稳定版可能仅提供指向构建的索引。交互首次安装检测到 NVIDIA 驱动时推荐 CUDA，其余情况以及非交互首次安装默认 CPU，Vulkan 或 CUDA 由用户显式选择，update 沿用已选择的后端，重新运行 setup 可以切换后端或按新驱动升级 CUDA 版本。校验成功后解压到独立暂存目录，检查原版服务端参数并切换版本指针。旧引擎留在磁盘，通过 rollback 切回之前的选择。更新和回滚后重启才能切换运行实例。

Router 以 `--models-preset`、`--models-max 1`、`--fit on` 和 `--offline` 启动。模型切换由上游实现。GPU 内存适配由引擎使用后端运行时设备内存数据，CLI 不根据显卡型号推断 VRAM。Router 监听 `127.0.0.1`，启动检查原生健康和模型接口，就绪后输出 Base URL、API Key 与模型别名列表。密钥由系统随机源生成 32 字节，以十六进制写入密钥文件，交给原生密钥文件选项。停止由 Windows Job Object 结束当前监督进程的 Router 树。PID 和创建时间在同一进程句柄上验证，运行记录绑定当前数据目录。自更新替换可执行文件时使用原子替换操作，覆盖已有的 `llamactl.exe.previous` 备份。

## 下载与支持范围

下载以 SHA-256 为暂存文件身份，使用 HTTP Range 续传并核对 Content-Range、完整长度和 SHA-256。远程模型固定到 Hugging Face 提供的提交 SHA，校验值来自仓库的 LFS 元数据。导入验证 GGUF 文件头，具体模型兼容性由 llama.cpp 加载时校验。未指定别名时，默认别名自动将文件名规范化为小写字母、数字、下划线和连字符（例如 `.` 转为 `-`）。`install` 与 `import` 允许在 Router 运行时执行，完成后提示或交互询问重启生效；`uninstall` 需停止 Router（交互模式可自动停服并重启）。当前支持公开仓库中的单文件小端 GGUF v2/v3 和本地同格式文件，暂未覆盖分片、独立多模态投影文件和需要认证的仓库。模型文件列表可通过 search --urls 返回的仓库链接查看。

注册 PATH 使用当前用户配置，供新启动的终端使用。卸载只操作当前数据目录注册的副本。部署迁移不接管旧服务，也不删除原文件。CLI 未实现 Windows 服务或开机自启。GPU 后端实际可用性取决于驱动和官方发布包。

首次联调基线为官方构建 [b12974](https://github.com/ggml-org/llama.cpp/releases/tag/b12974)。上游参数和 API 见 [llama.cpp Server](https://github.com/ggml-org/llama.cpp/blob/b12974/tools/server/README.md)。本项目采用 MIT 许可证。

## 模型推荐

模型目录以 recommendations.json 纳入版本管理和可执行文件，收录多系列主流单文件文本 GGUF（含 Qwen3、Qwen2.5-Coder、DeepSeek-R1-Distill、Gemma 3、Llama 3）。目录记录仓库、文件和 Hugging Face 文件大小。维护者更新目录并递增 revision；本地缓存不存在或超过 7 天时，运行 `recommend` 会静默尝试从项目 main 分支拉取最新目录（超时或离线时无缝回退本地），也可用 `recommend --refresh` 立即手动刷新。刷新失败时原缓存保留。推荐本身只使用本机显存与内存，目录刷新不上传硬件信息，也不下载模型。

显存优先读取所选 GPU 引擎的 --list-devices，NVIDIA 机器可用 nvidia-smi 作为后备。多卡以可用显存最多的单张卡为准。内存使用 Windows 报告的可用物理内存。大小估算按 GGUF 文件字节数的 125% 向上取整，GPU 额外预留 1 GiB，CPU 额外预留 2 GiB。每组按体积显示最多五个落在预算内的候选。这个估算不包含逐模型基准测试，实际上下文、KV 缓存、运行数据和驱动会改变内存用量，加载时仍由 llama.cpp 的 --fit 决定。显卡驱动由用户维护，随引擎分发的 CUDA DLL 放在该引擎目录。

## 交互和脚本

在 Windows 控制台运行 CLI 且输入输出未重定向时，无参数进入分组主菜单，顶部显示引擎、Router 状态和模型数量摘要，首位按状态显示核心动作（未初始化时为 `setup`，停止时为 `start`，运行时为 `stop`/`restart`），其余入口统一归为 `Models`、`Engine (llama.cpp)`、`Connection & API key`、`Settings & updates` 四个子菜单，与 `--help` 帮助分组保持一致。`recommend` 在交互模式下支持直接从推荐结果中选择并安装模型。需要输入的命令可以选择后端、仓库、GGUF 文件、本地模型或密钥动作；直接提供操作所需参数时调用相同逻辑。只读命令和有固定动作的命令直接执行。批处理继续使用显式参数，非交互环境无参数输出帮助。交互取消不修改所选目标。
