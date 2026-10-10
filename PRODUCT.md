# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

个人 Windows 用户，希望在自己的软件窗口里寻找、选择和下载微信视频号视频，避免重复进入微信视频号页面操作。

## Product Purpose

将现有 wx_channel 的搜索、分享链接解析、下载及记录管理组合为可双击启动的独立下载工作台。用户已明确选择独立软件窗口，并要求在工作台查看自己已关注的视频号作者及其作品。

## Operating Context

本机 Windows、已登录的桌面微信。开发与界面预览使用独立的预览模式。

## Capabilities and Constraints

Go/SunnyNet 后端负责视频号连接、解析、Gopeed 下载和 SQLite 记录；Vue 3 + Vite 前端通过界面 API 展示数据并处理交互。独立窗口使用 Wails + WebView2，界面资源和 API 在进程内处理，Go 启动器管理窗口和后台进程。

微信登录态和有效视频号页面仍是采集前提。启动器协助打开页面，已有生命周期管理负责恢复；不能声称绕过微信或永远不需要处理微信登录。后台未连接时保留可用的界面与明确状态，不展示虚构搜索结果或下载进度。

## Evidence on Hand

前端源码在 frontend/src，业务接口在 internal/api 和 internal/handlers，数据库实现在 internal/database。页面默认展示真实空状态，测试数据仅在隔离测试中使用。

## Product Principles

- 一处操作：连接、查找、选择和下载在同一工作台完成。
- 显示真实状态，明确下一步动作。
- 普通双击会自动启动本地服务并连接微信；开发预览显式禁用自动连接。手动停止服务后由用户决定何时重启。
- 保留已有下载引擎与文件记录；独立窗口不控制用户的 VPN。
