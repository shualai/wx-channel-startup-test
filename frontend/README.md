# 视频号下载工作台前端

工作台使用 Vue 3 单文件组件和 Vite。`frontend/src` 是前端源码，`frontend/studio.html` 是入口。生产构建生成独立的 `frontend/dist`，正式发布时与下载引擎一同嵌入单个 EXE；Go 宿主自动准备并提供这些页面。用户使用时无需 Node.js 或 Vite 服务。

Go 业务后端保留搜索、微信连接、下载和历史 API；Vue 前端经桌面宿主的本机接口访问这些能力。界面源码只在 `frontend` 维护，不再需要原项目的 `web` 控制台。正式包中的 `web` 是 Vue 构建输出目录。微信注入脚本仍由 Go 从 `internal/assets` 嵌入，与 Vue 页面资源无关。

## 安装与构建

需要 Node.js 20.19+ 或 22.12+，推荐当前已配置的 Node.js 24。版本已锁定在 `package-lock.json`。

```powershell
cd E:\ai\research\wx_channel\frontend
npm ci
npm test
npm run build
```

Vite 每次清空并重新生成 `frontend/dist`。不要直接修改其中的 HTML、JS 或 CSS；修改 `src` 后重新构建。图标、manifest 和独立窗口保活脚本在 `public` 维护，并原样复制到构建产物。

## 开发

```powershell
npm run dev
```

页面位于 `http://127.0.0.1:5173/studio.html`。默认不连接任何已有本地服务。需要联调时，将桌面启动器实际打印的本机地址设置为 `WX_STUDIO_ORIGIN`；它是桌面宿主地址，并非微信下载后端端口。

```powershell
$env:WX_STUDIO_ORIGIN = 'http://127.0.0.1:实际桌面宿主端口'
npm run dev
```

也可以在不纳入版本控制的 `frontend/.env.local` 中配置。开发代理将 `/desktop`、`/api`、`/__wx_channels_api` 和 `/ws` 请求转发到该本机宿主，保留其会话及鉴权机制。没有配置代理时，界面显示服务不可用；Vite 不会启动微信抓取服务。

执行 `npm run build` 后，从仓库根目录或 `desktop` 目录运行 Go 启动器会自动寻找 `frontend/dist`。也可以显式指定 `--web-root ../frontend/dist`。单文件发布版默认使用 EXE 内置页面，不依赖当前工作目录或旁边的文件。

`npm run preview` 只用于查看生产构建静态页面，完整功能仍需要 Go 桌面宿主。

## Windows 打包

仓库的 `scripts/build-desktop.ps1` 每次都会先执行 `npm ci` 和 `npm run build`，复制最新的静态资源，并测试、编译启动器。可通过 `-NpmExe '完整路径\npm.cmd'` 指定 npm。`scripts/build-workbench.ps1` 同样支持该参数。

打包时只替换指定输出目录下的 `web` 生成资源，清理旧包遗留的控制台和旧 hash 文件；脚本会先校验绝对目标路径，并拒绝将仓库根目录当作发布目录，或通过符号链接、目录联接写入。用户运行资料与已下载的视频位于独立目录，不参与前端构建。

双击发布目录的 `视频号下载工作台.exe` 启动本地宿主和软件窗口；正常启动会自动连接下载后台。构建脚本本身不会启动后台、安装证书或操作微信。
