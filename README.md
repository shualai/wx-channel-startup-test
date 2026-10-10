# 视频号下载工作台

Windows 桌面视频号下载工作台，作者：耍赖。Go 负责业务和本地数据库，Vue 3 + Vite 负责页面交互。

## 使用

双击 `dist/workbench/视频号下载工作台.exe`。发送给其它电脑只需这一个文件；Vue 页面与下载引擎均已内置，程序自动准备运行文件并打开独立窗口。首次运行若出现 Windows 管理员权限提示，需要自行确认。请保持电脑版微信登录。

页面支持搜索视频、搜索作者、读取我的关注、解析分享链接、按最高可用画质批量下载、查看任务与下载记录、设置保存位置和查看运行日志。微信账号会话和可用的视频号页面仍是数据来源。

使用步骤见 [使用说明](desktop/USER_GUIDE.md)，开发接口见 [桌面宿主文档](desktop/README.md)。

## 前后端分工

- `frontend/src/`：Vue 组件、响应式状态和 HTTP 接口适配。
- `frontend/public/`：窗口图标和独立保活脚本。
- `desktop/`：Go 桌面宿主、进程生命周期、本地接口代理、文件夹选择与设置。
- `internal/api/`、`internal/handlers/`、`internal/services/`：微信数据接口、下载、解密和业务逻辑。
- `internal/database/`：SQLite 数据库及迁移。
- `internal/assets/`：注入微信页面的连接脚本与引擎资源。
- `pkg/`：下载引擎与底层依赖。
- `scripts/`、`build-support/`：构建、验证和依赖恢复工具。
- `dist/workbench/`：当前单文件版，仅包含可分发的工作台 EXE。

Vue 源码只在 `frontend/` 维护，生产资源由 Vite 生成到 `frontend/dist`，与下载引擎一同嵌入工作台 EXE。开发时 Vue 和 Go 分开运行，交付后不需要安装 Node.js。

## 数据

运行资料默认在 `%LOCALAPPDATA%\WxChannelStudio`。

- `Downloads/records.db`：浏览记录、下载记录、队列和业务设置等 SQLite 数据。
- `settings.json`：桌面工作台的保存位置设置。
- `backend-token`：本机后端连接凭证，由启动器管理。
- `runtime/`：程序自动准备的版本运行文件，包含内置下载引擎和页面；缓存损坏时会重新准备，更新不会覆盖正在使用的旧版本文件。
- 视频保存位置可在界面调整；已有视频和历史数据库不会随之移动。

## 开发与构建

前端开发、代理配置与测试见 [frontend/README.md](frontend/README.md)。

```powershell
cd frontend
npm ci
npm test
npm run build
```

从项目根目录构建完整 Windows 便携包：

```powershell
powershell -File scripts/build-workbench.ps1
```

输出为 `dist/workbench`。构建脚本不会启动采集后端。Go、C/C++ 编译器和嵌入资源的来源见 [build-support/README.md](build-support/README.md)，更多命令见 [构建说明](docs/BUILD.md)。

## 运行说明

微信连接沿用上游 SunnyNet 证书和网络组件机制；详情见桌面使用说明。工作台不修改 v2rayN 配置或开启 TUN。源视频标注的分辨率不保证能获取相应原片，下载使用微信实际返回的最高可用规格。

保留上游 MIT 许可，见 [LICENSE](LICENSE)。上游历史见 [CHANGELOG.md](CHANGELOG.md)。
