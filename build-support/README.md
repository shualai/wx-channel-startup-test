# Windows 源码构建记录

构建依赖来源及 SHA-256 见 `dependency-sources.json`。构建后端只执行 `go build`，不启动程序、不执行导入后端包的测试，不安装证书或驱动。

## 本地工具

- Go：`C:\Users\admin\Tools\go1.26.4\go\bin\go.exe`
- C/C++：本目录 `toolchain/w64devkit/bin` 下的 GCC/G++ 16.2.0，来自 w64devkit 2.10.0 官方发行品。原始自解压压缩包 SHA-256 已和 GitHub 官方发布元数据核对；仅提取至工作区。
- 所有编译环境变量只作用于当前构建进程，并由构建脚本还原；未写系统 PATH。

## 修复内容

1. 补齐上游仓库遗漏、`go:embed` 所需的两个 `nfapi.dll`。来源固定为 SunnyNet 官方提交；四个现有驱动文件均与该提交完全一致。DLL 并未安装到系统。
2. 去掉 `SunnyNet.go` 的 `init()` 自动调用 `SetNetworkConnectNumber()`，防止仅启动程序就通过 `netsh` 改写全局 TCP 动态端口范围。显式函数保留。
3. 为 `iphlpapi` 私有结构体和函数指针加独立名称，避免与现代 MinGW Windows 头文件重名。结构体布局保持不变。
4. GCC 16 默认采用 C23，但 `go-libutp` 旧依赖把 `bool` 用作 typedef；以 `-std=gnu11` 编译 C 代码解决此兼容问题。
5. Gopeed 的 torrent 依赖和主程序同时带入两个 SQLite C 实现，会造成链接符号重名。使用上游支持的 `nosqlite` 构建标签，仅令 torrent 的片段完成状态改用其 BoltDB 实现；主程序的 `mattn/go-sqlite3` 数据库保持启用。

## 构建命令及验证

从项目根目录运行 `powershell -ExecutionPolicy Bypass -File scripts/build-workbench.ps1`，默认构建至 `dist/workbench`，交付一个内置下载引擎和 Vue 页面的 EXE。中间后端保存在 `build-records`。可用 `-GoExe`、`-CCompiler`、`-CppCompiler` 指定编译器路径；`-SkipDesktop` 只编译后端及复制网页资源，`-FolderPackage` 用于开发时生成分目录包。

缺失的 SunnyNet DLL 和便携 C 编译器由固定 URL 下载，并先验证固定 SHA-256。源码依赖使用 Go 的 `go.sum` 校验。本机没有安装 w64devkit 到系统，也没有改系统环境变量。

已成功构建 64 位 Windows 后端（约 44 MB），PE 导入表仅包含 `KERNEL32.dll`、`msvcrt.dll`、`WS2_32.dll`；无需额外携带 GCC 的运行时 DLL。构建信息保存在 `build-support/build-records/<输出目录名>/`，不随用户软件包交付。没有采用官方发行版 EXE 替代源码构建。

已静态比对两个官方 `nfapi.dll` 的 PE 导出表：均包含当前 SunnyNet 代码使用的全部 46 个 `nf_*` 符号。该检查没有加载 DLL、注册驱动或执行网络抓取。

新增批量进度状态后的两项回归测试通过：`go test -tags nosqlite ./internal/handlers -run '^TestBatchProgress' -count=1 -v`。执行前已检查两项测试只构造内存任务并检查快照/JSON，不创建应用、不启用抓取；导致全局网络修改的 SunnyNet 包初始化调用已移除。完整工作台构建同时通过独立 desktop 模块测试。

## 包初始化检查

已读查 SunnyNet 的 Go `init()` 和主要包级初始化：其余初始化注册回调、加载 Windows 系统 DLL 函数指针、设置字节序/内存证书和启动清理协程。驱动注册发生在显式 `NFapi.ApiInit()`，证书安装发生在显式 `InstallCert()`。此检查并不代替运行时验证；构建产物尚未启动抓取。

实际使用抓取功能时，原有后端仍可能安装根证书和启用网络过滤驱动。源码构建成功与微信抓取、账号搜索、视频下载的现场可用性是不同检查项。
