---
name: "视频号下载工作台"
description: "沿用 wx_channel 绿色中文工具界面的本地下载工作台"
colors:
  accent: "#15804b"
  accent-hover: "#10643b"
  accent-light: "#eaf5ee"
  ink: "#202923"
  muted: "#626e67"
  line: "#e1e7e2"
  canvas: "#f7f9f7"
  surface: "#fff"
  danger: "#b53434"
typography:
  headline:
    fontFamily: '"Segoe UI", "Microsoft YaHei", system-ui, sans-serif'
    fontSize: "25px"
    fontWeight: 650
    lineHeight: 1.35
    letterSpacing: "-0.02em"
  title:
    fontFamily: '"Segoe UI", "Microsoft YaHei", system-ui, sans-serif'
    fontSize: "15px"
    fontWeight: 650
  body:
    fontFamily: '"Segoe UI", "Microsoft YaHei", system-ui, sans-serif'
    fontSize: "14px"
    fontWeight: 400
  label:
    fontFamily: '"Segoe UI", "Microsoft YaHei", system-ui, sans-serif'
    fontSize: "12px"
    fontWeight: 600
    lineHeight: 1.3
  supporting:
    fontFamily: '"Segoe UI", "Microsoft YaHei", system-ui, sans-serif'
    fontSize: "11px"
    fontWeight: 400
rounded:
  badge: "4px"
  control: "7px"
  navigation: "8px"
  selection: "10px"
  surface: "12px"
spacing:
  compact: "7px"
  field: "11px"
  control: "12px"
  inset: "15px"
  panel: "20px"
  section: "28px"
components:
  button-primary:
    backgroundColor: "{colors.accent}"
    textColor: "{colors.surface}"
    typography: "{typography.label}"
    rounded: "{rounded.control}"
    padding: "9px 15px"
  button-primary-hover:
    backgroundColor: "{colors.accent-hover}"
  button-secondary:
    backgroundColor: "{colors.surface}"
    typography: "{typography.label}"
    rounded: "{rounded.control}"
    padding: "9px 15px"
  button-text:
    textColor: "{colors.muted}"
    padding: "5px 2px"
  search-input:
    textColor: "{colors.ink}"
    padding: "8px 0"
    height: "39px"
  navigation-active:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.accent}"
    rounded: "{rounded.navigation}"
    padding: "12px"
  status-ready:
    backgroundColor: "{colors.accent-light}"
    textColor: "{colors.accent}"
    rounded: "{rounded.badge}"
    padding: "4px 6px"
  search-surface:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.surface}"
---

# Design System: 视频号下载工作台

## Overview

**Creative North Star: "绿色中文操作工作台"**

延续 wx_channel 已有的中文系统字体、浅色中性背景和绿色操作语言。界面以紧凑、清晰的工作区域承载查找、选择和文件任务，让当前状态与下一步操作容易找到。

视觉密度由列表、分隔线和留白控制。内容来自真实连接与数据；没有数据时，使用简短空状态说明和可执行的下一步。图片只用于实际视频封面和作者头像，缺失时保留线性图标占位。

**Key Characteristics:**

- 中文系统字体与紧凑层级。
- 浅灰工作区、白色操作面、绿色主动作。
- 列表承载内容，边界和色面组织区域。
- 状态同时具有文字与视觉提示。
- 键盘焦点可见，窄窗口保留主要操作。

## Colors

采用中性底色配一个绿色动作色；错误与提醒使用语义色，不构成第二套品牌强调色。前置 tokens 来自 `frontend/src/styles/studio.css`，是本工作台的规范值。

### Primary

- **工作绿**（`accent`）：连接、搜索、下载的主按钮，已就绪状态，活动标签和勾选框。
- **深工作绿**（`accent-hover`）：可操作主按钮的悬停反馈。
- **浅绿状态底**（`accent-light`）：已就绪徽标、任务计数、轻量图标底。

### Neutral

- **深墨绿文字**（`ink`）：标题和主要内容。
- **灰绿辅助文字**（`muted`）：说明、作者、时间和次级操作。
- **浅灰绿分界**（`line`）：导航、搜索面板和列表分隔。
- **浅灰工作底**（`canvas`）：主工作区域。
- **白色操作面**（`surface`）：顶栏、搜索面、结果行和次级按钮。
- **错误红**（`danger`，语义例外）：失败状态、错误说明和取消操作。

**The State With Words Rule.** 颜色必须伴随文字或图标说明；连接是否就绪和任务是否失败不能只靠颜色判断。

## Typography

**Body Font:** Segoe UI、Microsoft YaHei、system-ui、sans-serif。标题、正文与控件沿用同一系统字体栈，不加载展示字体。

文字以操作和阅读为目的。字号层级紧凑，主要靠字重、间距和位置区分任务、标题与辅助信息。

### Hierarchy

- **Headline**：页面标题，窄窗口缩至（22px）。
- **Title**：默认二级标题；结果区与检查器标题使用更紧凑的（13px）。
- **Body**：基础正文与输入内容；段落行高为（1.7）。
- **Label**：按钮文本；导航活动项用较重字重区分。
- **Supporting**：作者、日期、提示文字；状态徽标和文件路径可缩至（10px）。
- 视频结果标题为两行截断；详情标题和路径允许换行。时长采用等宽数字。

## Layout

工作区域采用可伸缩主内容与固定辅助区域。桌面左导航（192px），主区与检查器按 `minmax(360px, 1fr) 260px` 分配；主区内边距为（27px 30px 80px）。顶栏将当前任务与连接动作分置两端，底栏显示状态和下载位置。

断点根据可用宽度逐步调整：

- 宽度至少（1550px）：检查器扩至（290px），主区左右留白增至（44px）。
- 宽度不超过（1180px）：导航缩至（174px），检查器缩至（228px），工具栏可纵向排列。
- 宽度不超过（960px）：导航为（164px），检查器移至主区下方；连接与详情各占一列。
- 宽度不超过（640px）：导航移至顶部横排；主区左右留白为（16px），检查器继续位于下方，结果缩略图改为方形，行尾快捷下载隐藏，批量栏和详情下载保留。

紧密元素使用小间距，区域之间使用更大留白。结果保持逐行排列，长标题、错误和路径可折行。具体入口与阅读顺序见 `.impeccable/surfaces/` 中的工作台 brief；该页面结构不规定其他未来页面必须采用相同列数。

## Elevation & Depth

以浅色面和细边界建立层级。搜索面、列表和检查器保持平面感。阴影用于活动导航项和覆盖在内容之上的操作反馈。

### Shadow Vocabulary

- **活动导航轻浮层**：`0 2px 6px #22352708`，区分当前目的地。
- **批量选择操作层**：`0 8px 24px #17362125`，使粘附选择栏与列表分离。
- **短时反馈层**：`0 5px 20px #12251625`，用于顶部 toast。

搜索输入焦点以底部绿色线表示；其他交互元素使用绿色轮廓（2px）与轮廓偏移（4px）。焦点属于可操作状态，不是装饰阴影。

## Shapes

大面板采用柔和圆角，按钮和导航采用更小圆角；状态徽标更紧凑。列表本身以水平细线连接，不为每条结果增加独立大卡片。

默认视频缩略图为（4:3），作者头像为圆形。图标采用无填充、圆端线性笔画，常规尺寸（20px），按钮内（16px）。图片加载失败时保留原有占位，不生成替代内容。

## Components

### Buttons

主按钮实心绿底白字，次按钮白底细边界，文字按钮承载较低优先级操作。通用按钮最小高度（38px），使用 frontmatter 中的内边距和圆角。

悬停背景过渡为（150ms ease）。禁用按钮半透明且显示不可用光标；请求期间按钮文字说明当前动作，避免重复提交。取消未完成任务使用错误红文字，相关确认由现有交互处理。

### Inputs / Fields

搜索输入置于统一白色搜索面中，以轻量无独立边框样式呈现，焦点显示绿色底线。分享链接切换为可纵向调整的多行输入，高度范围（82–220px）。提示说明放在输入下方。

三种查找方式采用标签页：绿色文本与下划线表达选中项。标签支持左右方向键、Home、End；输入有可访问标签，分享链接支持 Ctrl/Command + Enter。

### Navigation

桌面纵向导航使用图标与中文名称。活动项白底、绿色文字并带轻阴影；悬停使用浅灰绿底。当前页通过 `aria-current` 表达，未完成任务计数仅在有任务时显示。窄窗口改为顶部横向导航。

### Chips / Status

连接徽标为紧凑圆角矩形；就绪态使用浅绿底与绿色文字。连接步骤配合圆形指示器、勾选图标与文字，区分本地服务、微信运行及视频号数据。启动中的状态点有呼吸动画，减少动态效果偏好下关闭。

### Cards / Containers

搜索面是主要圆角容器，内部由细线分隔标签与输入。结果是白色连续列表，悬停轻微变亮、当前详情行使用浅绿底。视频行包含勾选、真实封面、两行标题和作者/时间；作者行包含头像与“查看作品”。

### Selection Bar

只有选中视频后才出现深色粘附操作栏，左侧显示已选数量与清空动作，右侧提供高对比的“下载所选”。桌面距离窗口底部（24px），窄窗口为（12px）。勾选与查看详情分别承担批量选择和内容检查。

### Tasks, Feedback and Empty States

任务使用标题、明确状态、数量信息和细进度条；进度来自服务数据，进度变化使用（250ms ease-out）过渡。错误文本在对应任务内显示。下载记录沿用紧凑列表，可读取本机路径并分页。

未连接、未查找、无结果、加载中和读取失败分别提供对应文案。全局提示可关闭；toast 短暂提示操作结果；空状态仅在确有下一步时给按钮。跳转主内容链接、实时状态区域及可见焦点支持键盘和辅助技术。所有动画与过渡在 `prefers-reduced-motion: reduce` 下关闭。

## Do's and Don'ts

### Do:

- **Do** 沿用系统中文字体、绿色主动作与浅色工作区域。
- **Do** 在状态颜色旁提供清楚的文字，让连接与下载状态可读。
- **Do** 为连接、查找和下载提供真实的等待、空、错误和禁用状态。
- **Do** 保持键盘焦点可见，让长标题、错误和路径安全换行。
- **Do** 在窗口变窄时重排导航和检查器，保留主要任务操作。

### Don't:

- **Don't** 用虚构结果、假进度或示例媒体填充实际工作台。
- **Don't** 用装饰渐变、大展示标题或自动播放打断操作任务。
- **Don't** 让颜色成为表达成功、失败或连接状态的唯一方式。
- **Don't** 将本次三列页面结构变成所有未来页面的强制模板。
