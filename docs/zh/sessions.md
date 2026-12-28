---
title: 会话与项目
description: Kero 如何按项目组织终端会话，并让它们在 kerod 中持续运行。
---

# 会话与项目

Kero 将你的工作分为两层：项目（文件夹）包含会话（任务），每个会话都在 kerod 中持续运行，直到你关闭它。

## 会话

**会话**是一个工作单元：一项任务、一个智能体、一个长期运行的进程。它包含一个或多个[窗格](./panes.md)，每个窗格运行一个 shell 或一个程序。

| 操作                       | 快捷键                                       |
| -------------------------- | -------------------------------------------- |
| 新建会话                   | <kbd>⌘</kbd> <kbd>T</kbd>                    |
| 在主目录新建会话           | <kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>T</kbd>       |
| 前往会话…                  | <kbd>⌘</kbd> <kbd>P</kbd>                    |
| 恢复对话…                  | <kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>O</kbd>       |
| 跳到需要你的会话           | <kbd>⌘</kbd> <kbd>J</kbd>                    |
| 下一个 / 上一个会话        | <kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>]</kbd> / <kbd>[</kbd> |
| 重命名会话                 | <kbd>⌘</kbd> <kbd>R</kbd>                    |
| 关闭会话                   | <kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>W</kbd>       |

双击边栏的空白处即可新建会话，与 <kbd>⌘</kbd> <kbd>T</kbd> 相同。

按任务给会话命名，比如 `fix-login-redirect` 或 `review-pr-42`，这样就能在边栏中找到它们，也能在[命令行](./cli.md)中指定它们。

<a id="new-session-dialog"></a>

### 新建会话对话框

边栏中项目名称旁的 **+**，以及项目菜单中的**新建会话**，会打开新建会话对话框。用鼠标或方向键选择会话要启动的内容，然后按 <kbd>Return</kbd>（<kbd>Enter</kbd>）启动：

- **智能体**（对话框打开时已选中）：一个已在运行智能体的终端，运行的是下方**智能体**中选中的那个。智能体是 `agent` 设置中的命令，在你的 shell 中运行，因此别名和参数都可用，如 `cc` 或 `codex --full-auto`；`default-agent` 是对话框打开时选中的那个。在**设置 › 智能体**中设置它们。
- **终端**：你的 shell。
- **新建文件**：在项目文件夹中打开新文件 `untitled.txt`（已有则为 `untitled-2.txt` 等）的编辑器，首次保存时创建该文件。
- **浏览器**：一个打开空白页的浏览器。

对于智能体和终端，打开**在工作树中**会在[专属的 git 工作树](./worktrees.md)中启动会话。**分支**是对话框打开时项目文件夹所在的分支：点击它可按从新到旧选择其他分支，输入一个尚无分支使用的名称则会创建该分支。git 只允许一个分支在一个工作树中检出，而项目文件夹已检出它自己的分支，所以选择已在别处检出的分支时，会询问会话的位置：**在该工作树中打开**，或在新工作树中**从该分支新建分支**，名称由 Kero 建议，你可以修改。

为智能体**新建分支**时，**任务**是智能体要着手的工作：Kero 会把它作为第一条提示词交给智能体；**分支名称**留空时，按下**开始**后，Kero 会用编写提交信息的命令（**设置 › Git**，未设置则快速运行 Claude Code 或 Codex）根据任务命名分支。点击名称旁的 ✨ 可立即命名，开始前你仍可修改。自己输入名称，Kero 就用你的。**设置 › Git › 工作树分支名称**决定前缀：由模型选择的工作类型，如 `feat/` 或 `fix/`；固定前缀，如 `kero/`；或完全按你自己的提示词。与已有分支同名时会在后面加上编号。

**现有工作树**按最近使用的顺序列出仓库的其他工作树，以及在每个工作树中工作的会话数。点击其中一个即可在那里启动会话。右键点击可删除该工作树，或连同其分支一起删除：Kero 会先说明删除会丢失什么，例如已更改的文件或不在任何远程上的提交。

### 新会话从哪里开始

`new-session-directory` 设置决定新会话所在的文件夹：

- `current`（默认）：你当前所在会话的目录
- `project`：项目的根目录
- `home`：你的主目录
- 你的某个文件夹，如 `new-session-directory = ~/Developer`，或在设置 › 通用中选 **自定义…**。文件夹不存在时从主目录开始。其他主机上的会话从其主目录开始。

<a id="how-an-unnamed-session-is-named"></a>
### 未命名的会话如何命名

在你或智能体为会话命名之前，`session-name` 设置（设置中的 **会话名称取自**）决定边栏显示什么：

- `focused`（默认）：你所在窗格中程序的标题。如果该窗格只运行着 shell，则改用最需要你处理的那个窗格。
- `lead`：最需要你处理的窗格中程序的标题，比如正在工作或在等你的智能体
- `folder`：第一个窗格所在的文件夹，不论其中运行着什么

[助手](./assistants.md)的会话不属于任何项目：它们显示在侧边栏的助手视图中，而助手启动的会话显示在各自的项目中。

<a id="projects"></a>

## 项目

**项目**就是一个文件夹。Kero 在边栏中将会话归到各自的项目下。用 <kbd>⌘</kbd> <kbd>O</kbd> 打开项目，或者让 `kero new` 根据会话的启动目录自动选择。

要调整项目的顺序，可以在边栏中上下拖动项目的标题，或使用其右键菜单中的**移动**：上移、下移、移到顶部或移到底部。顺序在重启后依然保留。

```sh
kero projects            # 按边栏的顺序列出项目
kero projects move my-app top   # 移动项目：top、bottom、up、down 或位置（1 为顶部）
kero new -p my-app       # 按名称在某个项目中新建会话
```

<a id="inactive-projects"></a>

<a id="additional-directories"></a>

### 附加目录

项目可以包含你从它自己的文件夹出发处理的其他仓库，例如在主仓库中借助其技能和 `AGENTS.md` 修改的库或服务。项目右键菜单中的 **添加目录…** 添加一个，**移除目录** 将其移除；在 shell 中用 `kero projects add-dir my-app ~/code/sdk` 和 `kero projects remove-dir my-app ~/code/sdk` 也可以。会话仍从项目自己的文件夹开始，但在附加目录中开始的会话会归入该项目，[评审标签页](./pull-requests.md#the-review-tab)也会列出附加目录的拉取请求。

### 不活跃项目

关闭最后一个会话后，项目仍在活跃项目列表中。只有在连续**超过七天**没有会话时，Kero 才会将项目移到边栏的“不活跃”分组。该分组默认折叠。如果首次升级到支持此功能的版本时，项目就已经没有会话，则从升级时开始计时。

不想等七天，可以直接把没有会话的项目拖入“不活跃”分组。要将它移回，展开分组，把项目拖回“活跃项目”即可，七天从此时重新计算。点击不活跃项目名称旁的 **+** 并新建会话，也会使项目回到活跃项目列表。

在终端中，运行 `kero projects --json`，查看 `canMarkInactive` 为 `true` 的候选项目。用 `kero projects inactive my-app` 移动一个空项目，用 `kero projects active my-app` 移回。也可以请 [Ama](./ama.md)“整理会话边栏”：它会列出符合条件的空项目，只移动你指定的那些，不会删除项目或关闭会话。

## kerod

会话运行在 **kerod** 中，这是一个由 app 按需启动的守护进程。Kero 只是 kerod 的一扇窗口：

- 退出 Kero 后，所有会话仍在运行。
- 再次打开 Kero，所有会话都保持原样，回滚缓冲也在。
- kerod 自身重启之后（比如重启电脑后），Kero 会在原来的目录中重新启动你的会话。设置 `restore-sessions = false` 可以关闭这一行为。
- 为某个智能体设置好 [Kero 的技能](./agents.md#install-the-skill)后，原先运行 Claude Code、Codex、CodeBuddy Code、Pi、OMP、PiG、OpenCode 或 Antigravity CLI 的窗格会接着之前的对话继续，效果与智能体自带的恢复选项相同。其他程序不会擅自重新启动：它们的窗格会回到 shell。设置 `resume-agents = false` 可以关闭这一行为。

```sh
kero daemon status       # kerod 是否在运行？
kero daemon restart      # 重启它（会话会重新启动）
kero daemon stop         # 停止它：窗格中的程序会结束
```

`kero daemon stop` 和 `restart` 会像重启电脑时那样先保存会话：kerod 再次启动时，会话也会随之重新启动，除非关闭了 `restore-sessions`。要彻底结束所有会话，请选择 **退出并结束所有会话…**：它位于 **Kero** 菜单中（在 Windows 和 Linux 上，位于侧边栏的**菜单**按钮中），也位于通知区域或菜单栏中 Kero 图标的菜单中；它会先询问。什么时候需要重启 kerod，参见[故障排除](./troubleshooting.md#restarting-kerod)。

<a id="past-conversations"></a>

## 过去的对话

为智能体设置好 [Kero 的技能](./agents.md#install-the-skill)后，Kero 会记住在它的窗格中运行过的 Claude Code、Codex、CodeBuddy Code、Pi、OMP、PiG、OpenCode 和 Antigravity CLI 对话，这样即使会话已经关闭，你也能接着继续。

- <kbd>⌘</kbd> <kbd>P</kbd> 在**最近的对话**下列出最近几个，输入时也能找到更早的。
- **会话 › 恢复对话…**（<kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>O</kbd>）列出全部。

选中一个，Kero 会在它当初运行的目录和项目中、用当时会话的名字启动一个会话，并像智能体自带的恢复选项那样接着对话。如果某个窗格仍在运行这个对话，则会跳到那个窗格。对话以会话的名字显示，没有名字时显示标题：Claude Code 自己的标题，或智能体显示为窗格标题的内容。要用你自己的启动器或参数恢复对话，请在“设置 › 智能体 › **恢复命令**”中设置该智能体的命令，如 `cc --yolo --resume {session}`：它在你的 shell 中运行，因此 shell 函数也能用。

kerod 在状态文件旁的 `conversations.json` 中保留最近 200 个对话，每台主机各自保留自己的。

```sh
kero history             # 所有对话，最近运行的在前
kero history login       # 与 “login” 匹配的对话
kero resume 13b9         # 用 ID、ID 的前缀或名字恢复
```

<a id="ended-sessions"></a>

### 在侧边栏中

在“设置 › 通用 › **会话历史**”中开启，或设置 `session-history = true`，侧边栏底部也会列出它们。**已结束**按从新到旧列出当前没有窗格在运行的对话：先显示最新的 5 个，然后是**显示全部**。其他主机的对话也在其中，带有主机名标签。点击标题即可展开。

- 点击其中一个即可恢复，与命令面板相同。
- 悬停并点击归档按钮，它会移到下方的**已归档**，在那里仍可恢复。再次运行时它会离开已归档。
- 右键点击其中一个，可以恢复、归档或还原它，复制它的 ID 或文件夹，显示文件夹，或删除它（只是让 Kero 忘记）。右键点击**已结束**可全部归档，右键点击**已归档**可全部删除。

<a id="search"></a>

### 搜索

侧边栏底部的**搜索对话**栏会像 [fast-resume](https://github.com/angristan/fast-resume) 一样，按对话内容查找对话。它搜索每台主机上 Claude Code、Codex 和 Pi 保存的所有对话，包括从未在 Kero 中运行过的对话，且不需要技能。**会话 › 搜索对话…**（<kbd>⌘</kbd> <kbd>⇧</kbd> <kbd>F</kbd>）会跳到这个栏。

找到的对话会代替会话显示，最匹配的在前：标题中的匹配权重最高，越新的对话越靠前。每个对话显示它的智能体、文件夹、你写的消息数、最后运行的时间，然后是标题。

- 点击一个对话，会显示含有搜索词的消息，并可**恢复**它。双击可立即恢复。
- <kbd>↑</kbd> <kbd>↓</kbd> 选择，<kbd>Enter</kbd> 恢复，<kbd>Esc</kbd> 清除搜索。
- 每个词都必须出现在对话中。可以用引号括起短语，如 `"login redirect"`，用 `-词` 排除含有该词的对话。
- `agent:codex` 或 `agent:claude,pi` 只保留这些智能体的对话，`agent:!pi` 或 `-agent:pi` 排除一个。`dir:kero` 只保留路径中含有 `kero` 的文件夹里的对话。
- `date:today`、`date:yesterday`、`date:week` 和 `date:month` 只保留较新的对话；`date:<2d` 是最近两天的，`date:>1w` 是一周以前的，单位为 `m`、`h`、`d`、`w`、`mo` 或 `y`。

由程序运行的对话（如 `claude -p`、`codex exec` 和子智能体）不在其中。OpenCode 把对话保存在 Kero 不读取的数据库中，因此不会被搜索。Antigravity CLI 的对话也不会被搜索，因为它的文件不说明所在文件夹，也不说明是否由程序运行。kerod 在第一次搜索时读取智能体的历史，并把读到的内容保存在状态旁边的 `search.gob` 中，之后只重新读取有变化的历史。
