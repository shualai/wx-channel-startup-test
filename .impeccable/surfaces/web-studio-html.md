---
version: 1
slug: "web-studio-html"
primary_target: "web/studio.html"
related_targets: ["web/css/studio.css","web/js/studio.js"]
---

# 下载工作台 surface brief

## Scope and mode
目标：`web/studio.html`，关联 `web/css/studio.css` 和 `web/js/studio.js`。访客模式：Operate。
此文件记录已经落地的页面策略；系统视觉规则属于根 DESIGN.md。

## Audience and job
Windows 用户从独立应用窗口完成视频搜索、作者作品浏览、分享链接解析、选择和下载管理。主要动作是连接微信、查找内容、下载所选；连接仍依赖已登录微信及视频号页面桥接。

## Surface contract
- THESIS：一处完成查找到下载，保留可见连接状态及下一步动作。
- OWN-WORLD：继承绿色中文操作工具，使用系统中文字体、浅灰工作区、绿色动作与紧凑列表。
- STORY：连接 → 查找 → 选择 → 提交真实下载 → 查看任务及记录。
- FIRST VIEWPORT：左侧三个目的地；中央上方为三种查找入口、下方为结果或真实空状态；右侧为连接步骤和视频详情；右上为连接动作。
- FORM：结构候选第 3 项“左栏、中间列表、右检查器”；概念种子 `592d9764`。为既有视觉世界的结构延伸。
- FINISH：unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, and DESIGN.md

## Content and interaction
视频、作者、分享链接汇入统一的结果选择流程。查看作品进入作者作品列表，保留返回作者入口。多行分享链接解析后可批量选择。不支持的视频类型禁止勾选和下载并说明原因。

连接检查器显示本地服务、微信和视频号数据三个步骤。未就绪时保留搜索界面并禁用提交，空状态给出连接入口；连接中按实际状态提供恢复入口。选择后出现粘附下载栏，提交成功后进入任务页。任务展示服务返回的进度，支持批次暂停、继续和取消；记录显示真实本地文件信息。

可记忆交互是“左侧切工作、中央查找并选择、右侧查看当前连接与视频”，批量下载栏只在选择后出现。

## Responsive behavior
较窄窗口下检查器移至主区下方；手机宽度下导航变成横排。详情与批量下载保留，避免依靠行尾快捷图标完成唯一下载路径。

## Structural options recorded
1. 左栏、主结果、底部下载。
2. 顶部导航、左右下载。
3. 左栏、中间列表、右检查器（已实现）。
4. 单列、可折叠下载。
5. 分享链接收件箱分栏。
6. 水平工作区标签、状态侧栏。
7. 作者主从布局。

## Constraints and finish
没有真实数据时不展示假结果或假进度。连接依赖、登录失效后的处理和本地文件位置有明确文案。原控制台继续作为既有高级功能入口。

本次 finish reviewer verdict：ship；两项修复均已 resolved（主任务传入的审查结论）。此文档归纳未重新运行浏览器审查或检测器。未决视觉决策：无。
