# Windows 构建

当前应用由 Go 业务后端、Go 桌面宿主和 Vue 3 + Vite 前端组成。原 Web 控制台与旧的多版本打包脚本已移除。

## 完整便携包

从仓库根目录运行：

```powershell
powershell -File scripts/build-workbench.ps1
```

默认输出到 `dist/workbench`，交付目录只需一个 `视频号下载工作台.exe`。脚本恢复并校验必要的后端嵌入文件，编译 Go 后端，执行 Vue 生产构建及桌面宿主测试，并将后端、页面、说明及许可证打入单文件启动器。内部编译产物保存在 `build-support/build-records`。

简短使用说明来源为 `desktop/USER_GUIDE.md`。构建来源与校验 JSON 归档到 `build-support/build-records/<输出目录名>/`，不进入交付文件。

本机需要 Go（版本要求见 `go.mod`）、Node.js（要求见 `frontend/package.json`）、C/C++ 编译器及 windres。仓库已配置便携 w64devkit，详见 [依赖说明](../build-support/README.md)。可传入 `-GoExe`、`-CCompiler`、`-CppCompiler`、`-NpmExe` 和 `-OutputDir`。

## 仅更新桌面宿主和前端

```powershell
powershell -File scripts/build-desktop.ps1 -BackendPath 'C:\path\to\wx_channel.exe' -OutputDir 'dist\workbench' -SingleFile
```

`-LauncherOnly` 生成不带采集后端的文件夹形式界面预览包，不能与 `-SingleFile` 合用。完整构建脚本可加 `-FolderPackage` 生成开发用的分目录包。前端构建入口是 `scripts/build-frontend.ps1`。构建脚本不会启动采集后端。

## 验证

```powershell
cd frontend
npm test
cd ..
cd desktop
go test ./...
```

`scripts/test-studio.cjs` 使用 Playwright 检查生产版 Vue 页面。设置 `STUDIO_OFFLINE_FIXTURES=1` 后请求全部由测试数据提供，不启动微信或采集引擎；默认读取 `frontend/dist`，可通过 `STUDIO_WEB_ROOT` 指定安装包中的 `web`。

实际界面服务预览可使用 `--no-browser`；独立窗口预览使用 `--manual-connect`。普通双击默认自动启动后台。

## 清理生成文件

`scripts/clean-workbench.ps1` 默认仅列出过期工作台产物与测试临时文件；加 `-Apply` 才清理列出的文件。`-IncludeBuildCache` 同时清理仓库内的 Go 编译缓存。清理脚本保留当前 `dist/workbench`、ZIP、前端依赖和便携编译器；实际下载及数据库位于用户资料目录，不在清理范围内。
