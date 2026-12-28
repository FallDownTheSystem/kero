---
title: 配置
description: Kero 的配置文件、配置项及其默认值。
---

# 配置

Kero 把所有设置放在一个纯文本文件里。设置窗口（<kbd>⌘</kbd> <kbd>,</kbd>）会替你修改它，并保留你的注释和顺序；你手动编辑后，Kero 也会自动重新加载。

## 配置文件

Kero 按以下优先顺序读取：

1. `$KERO_CONFIG`
2. `$XDG_CONFIG_HOME/kero/config`
3. `~/.config/kero/config`

在 Windows 上，配置文件同样是 `~/.config/kero/config`，即 `C:\Users\<you>\.config\kero\config`；`kero config path` 会打印它的位置。它旁边是 `agents.toml`（[你自己的智能体](./status.md#your-own-agents)）和 `ama`（[Ama 的文件夹](./ama.md#its-folder)）。Kero 的其他文件，如日志和会话，位于它的数据文件夹中（[故障排除](./troubleshooting.md#where-kero-keeps-things)）。

它采用 Ghostty 的语法：每行一个 `key = value`，`#` 开头为注释，列表类的配置项写成多行重复。凡是含义与 Ghostty 相同的配置项，都沿用 Ghostty 的名字。

```ini
# ~/.config/kero/config
font-size = 14
theme = light:GitHub Light Default,dark:Catppuccin Mocha
cursor-style = bar

env = EDITOR=nvim
env = HOMEBREW_NO_AUTO_UPDATE=1

keybind = cmd+shift+d=pane.split.down
```

文件里只需写你要改的项，其余都保持默认。

```sh
kero config edit              # 在 $VISUAL 中打开，否则在 $EDITOR 中，再否则用系统的文本编辑器
kero config show              # 列出所有配置项及其当前值，并说明每项的作用
kero config show --defaults   # 列出所有配置项的默认值
kero config get font-size     # 某个配置项的值
kero config set font-size 14  # 像设置窗口那样设置某一项；不给值则恢复默认
kero config check             # 报告未知的配置项、无效的值和 agents.toml 的问题
kero config get --default pr-review-prompt > prompt.md            # Kero 自己的提示词，按原样分行
kero config set --repo acme/web --file prompt.md review-prompt   # 一个仓库的提示词
```

[CLI 参考](cli.md)介绍了 `--text`、`--default`、`--file` 和 `--repo` 选项。

**设置 › 高级 › 重置所有设置** 会把每个配置项恢复为默认值，包括键盘快捷键；你的会话会保留。设置窗口的搜索框可以按名称或配置项查找设置。

## 通用

| 配置项                  | 默认值    | 说明                                                          |
| ----------------------- | --------- | ------------------------------------------------------------- |
| `new-session-directory` | `current` | 新会话的起始目录：`current`、`project`、`home`，或 `~/Developer` 这样的文件夹 |
| `session-name`          | `focused` | 未手动命名的会话如何取名：`focused`、`lead` 或 `folder`（[详情](./sessions.md#how-an-unnamed-session-is-named)） |
| `sidebar-rows`          | `detailed` | 侧边栏如何显示会话：`detailed` 在第二行显示状态消息，没有时显示分支和改动；`compact` 只占一行 |
| `sidebar-session-count` | `true`    | 在侧边栏的项目名称旁显示其包含的会话数量 |
| `focus-follows-mouse`   | `false`   | 指针移入哪个窗格，就聚焦哪个窗格                              |
| `confirm-close`         | `true`    | 关闭仍有程序在运行的窗格前先确认                              |
| `restore-sessions`      | `true`    | kerod 重启后（例如开机后）重新启动之前的会话                   |
| `resume-agents`         | `true`    | 会话重新启动时，恢复每个窗格中智能体的对话                    |
| `session-history`       | `false`   | 在侧边栏中列出智能体已结束的对话，可恢复或归档（[详情](./sessions.md#ended-sessions)） |
| `macos-show-app-icon`   | `dock-and-menubar` | 在 macOS 上显示 Kero 图标的位置：`dock-and-menubar`、`dock` 或 `menubar`。图标显示在菜单栏时，关闭窗口后 Kero 会继续在那里运行。Windows 和 Linux 上始终显示在通知区域，关闭窗口后同样会继续运行 |
| `keep-computer-awake`   | `off`              | 阻止电脑睡眠：`off`；`on`，Kero 运行期间一直保持；`agents`，本机有智能体工作时保持。也可以在命令面板或菜单栏、通知区域的 Kero 图标菜单中选择。合上 Mac 的盖子仍会让它睡眠 |

## 外观

| 配置项               | 默认值   | 说明                                                            |
| -------------------- | -------- | --------------------------------------------------------------- |
| `window-theme`       | `system` | 应用外观：`system`、`light` 或 `dark`                            |
| `language`           | `system` | 应用语言：`system`、`en`、`ja` 或 `zh-Hans`                      |
| `window-translucent` | `true`   | 让桌面透过窗口显示出来                                          |
| `app-font`           | （空）   | 应用自身文本的字体，不是终端的：留空为系统字体。Kero 自带 Inter、Geist、Mona Sans、Public Sans、IBM Plex Sans、Plus Jakarta Sans、Manrope、Figtree、DM Serif Display 和 Playfair Display；任何已安装的字体都可以 |
| `sessions-sidebar`   | `left`   | 会话边栏所在的窗口一侧：`left` 或 `right`；右侧边栏和查看器位于另一侧 |
| `pane-folder`        | `fit`    | 窗格标题栏如何显示其文件夹：`hidden`、`folder`（名称）、`full`（路径），或 `fit`，在放得下的范围内尽量多显示 |
| `explorer-folder`    | `fit`    | 查看器的标题栏如何显示其文件夹，取值同 `pane-folder` |
| `dim-unfocused-terminals` | `true` | 会话有多个窗格时，淡化未聚焦的终端 |
| `dim-unfocused-files` | `false` | 会话有多个窗格时，淡化未聚焦的编辑器窗格 |
| `dim-unfocused-web` | `false` | 会话有多个窗格时，淡化未聚焦的浏览器窗格 |
| `dim-unfocused-explorer` | `false` | 你不在查看器中时，淡化它 |

## 终端

| 配置项                | 默认值  | 说明                                                                     |
| --------------------- | ------- | ------------------------------------------------------------------------ |
| `theme`               | `paper` | 窗口、窗格和终端的主题：Kero 主题（`petal`、`mist`、`meadow`、`dusk`、`tide`、`apricot`、`aurora`、`dune`、`paper` 或 `plain`）、任意 Ghostty 主题，或按外观分别设置，如 `light:paper,dark:dusk` |
| `file-theme`          | `terminal` | 编辑器窗格和查看器中代码的配色：`terminal` 表示使用终端的主题，否则写法同 `theme` |
| `font-family`         |         | 留空则使用 Kero 自带的 JetBrains Mono Nerd Font；设为 `monospace` 则使用系统等宽字体；也可以填任何已安装的字体族 |
| `font-size`           | `13`    | 单位为磅                                                                 |
| `font-weight`         | `400`   | `100` 到 `900`                                                           |
| `line-height`         | `1.22`  | 字体默认行高的倍数                                                       |
| `cell-width`          | `1`     | 单元格宽度，字体宽度的倍数，`0.8` 到 `2`；文字大小不变                   |
| `font-ligatures`      | `true`  | 按字体的设计连写字符                                                     |
| `font-feature`        |         | 字体的 OpenType 特性，同 Ghostty：`ss01` 开启一项，`-calt` 关闭一项，`cv05=2` 选择一种替代字形。用逗号分隔或写成多行，在 `font-ligatures` 之后应用 |
| `font-thicken`        | `false` | 加粗笔画，同 Ghostty                                                     |
| `minimum-contrast`    | `3`     | 文字与背景之间保持的最低对比度，从 `1`（不限制）到 `21`，让为深色背景设计的颜色在浅色背景上也清晰可读，同 Ghostty |
| `window-padding-color` | `extend` | 终端文字周围的留白显示什么：`background` 为终端背景；`extend` 为相邻单元格的颜色（保持背景色的行除外）；`extend-always` 总是相邻单元格的颜色，同 Ghostty。设为 `background` 时，程序底部的栏保持一行高 |
| `cursor-style`        | `block` | `block`、`bar` 或 `underline`；程序可以更改它                            |
| `cursor-style-blink`  | `true`  | 光标闪烁                                                                 |
| `macos-option-as-alt` | `false` | Option 键向程序发送 Alt（Meta）                                          |
| `copy-on-select`      | `false` | 选中内容即复制到剪贴板                                                   |
| `font-zoom`           | `true`  | 按住 Command 滚动滚轮、Command+= / - 调整字号                            |
| `clipboard-read`      | `ask`   | 程序读取剪贴板（OSC 52）时：`ask`、`allow` 或 `deny`                     |
| `right-click-action`  | `context-menu` | `context-menu`、`paste` 或 `copy-or-paste`                        |
| `mouse-scroll-multiplier` | `precision:1,discrete:3` | 滚动的幅度，同 Ghostty：`precision:` 是触控板滚动的倍数，`discrete:` 是鼠标滚轮每一格滚动的行数（Windows 上指系统设为 3 行时的一格）；只写一个数字则同时设置两者，范围 `0.01` 到 `10000` |

`cell-width = 1.03` 会让字符之间稍微宽松一些，`0.95` 则稍微紧凑一些；小于 `1` 时，
较宽的字母可能相互贴住。单元格宽度取整到像素，所以相近的数值可能看起来一样，
也可能相差一个像素。

你自己的主题是 Ghostty 主题文件夹中 Ghostty 格式的文件：设置了 `$XDG_CONFIG_HOME` 时为 `$XDG_CONFIG_HOME/ghostty/themes`，否则在 Windows 上为 `%LOCALAPPDATA%\ghostty\themes`，在其他系统上为 `~/.config/ghostty/themes`。在“设置 › 外观”中，将指针移到 Ghostty 主题菜单中的主题上，即可在窗口中预览；使用“自定主题”可编辑当前主题的每种颜色，并将结果作为你自己的主题存储在该文件夹中。除非你另选颜色，Kero 自己的主题颜色会跟随主题的其他颜色：

- **背景颜色**：在卡片下方从上到下混合的 2 至 4 种颜色，如 Aurora；否则为主题背景的两种深浅。
- **背景光晕**：从右上角照亮窗口的颜色；否则为高亮背景。
- **高亮**：图标、轮廓、链接、焦点环和所选行的淡色；否则为主题的光标颜色（光标为灰色时为主题的蓝色）。
- **高亮背景**：主要按钮、高亮菜单项和标签的底色，文字为白色或近黑色中更易读的一种；否则为高亮。光标可以明亮而按钮保持柔和。

Kero 将它们存储在 `# kero-wash:`、`# kero-glow:`、`# kero-highlight:` 和 `# kero-highlight-bg:` 行中，Ghostty 会把这些行当作注释；带有 `# kero-accent:` 行的主题会将其用作两种高亮。“导出”将正在编辑的主题（包括这些行）作为其文件的文本复制；“导入…”将粘贴的此类文本载入正在编辑的主题，只有点按“保存”时才会保存。

文件主题为编辑器窗格和查看器配色，其中的代码使用文件主题的 16 种颜色：关键字为品红色，字符串为绿色，类型为黄色，函数为蓝色，注释为明亮的黑色。在“设置 › 外观 › 文件颜色”中选择文件主题，默认与终端相同。

## Shell

| 配置项             | 默认值  | 说明                                                           |
| ------------------ | ------- | -------------------------------------------------------------- |
| `command`          |         | 新窗格使用的 shell；留空则使用你的登录 shell                    |
| `env`              |         | 以 `NAME=value` 形式加入每个窗格的环境变量；可重复多行          |
| `scrollback-limit` | `4`     | 每个窗格保留的回滚缓冲大小，单位 MB；`0` 表示不保留             |

## 通知

| 配置项              | 默认值  | 说明                                           |
| ------------------- | ------- | ---------------------------------------------- |
| `notify-on-waiting` | `true`  | 会话需要你时                                   |
| `notify-on-done`    | `true`  | 智能体完成时                                   |
| `notify-on-error`   | `true`  | 程序报告失败时                                 |
| `notify-sound`      | `false` | 通知时播放提示音                               |
| `dock-badge`        | `waiting` | Dock 图标标记统计什么: `waiting`、`waiting-and-unread` 或 `off` |
| `dock-bounce`       | `false` | 有会话开始需要你时，Dock 图标跳动一次          |
| `notify-children`   | `false` | 也通知[编排器](./orchestrators.md)的子会话；关闭时只有编排器自己的等待和错误会通知 |

## 智能体

| 配置项           | 默认值  | 说明                                                |
| ---------------- | ------- | --------------------------------------------------- |
| `remote-control` | `true`  | 允许智能体操控应用：`kero do`、`kero focus`、`kero browser` 和 `kero pr review`（[详情](./agents.md#remote-control)） |
| `agent`          | `claude` | [新建会话对话框](./sessions.md#new-session-dialog)的智能体会话可启动的命令，像你自己的命令和函数一样在你的 shell 中运行，如 `cc` 或 `codex --full-auto`。每个智能体写一行 |
| `default-agent`  | `claude` | 新建会话对话框打开时选中的智能体 |
| `orchestrator-prompt` |  | 编排器的角色提示词，即其智能体收到的第一条消息，行间用 `\n`；其中 `{goal}` 是目标，`{agent}` 是 `default-agent`；为空则使用 Kero 的 |
| `orchestrator-max-children` | `0` | 一个编排器同时可运行的子会话数：超过时 `kero new` 会拒绝；`0` 表示不限 |
| `heavy-slots` | `2` | 智能体在整台机器上可同时运行的构建和测试数量；超出的会在开始前等待，直到有一个结束（[详情](./agents.md#builds-and-tests)）；`0` 表示不限 |
| `heavy-command` |  | 在 `heavy-slots` 中算作构建或测试的命令开头，如 `just build`；前面加 `!` 则永不计入，如 `!make help`。每条写一行 |
| `lower-agent-priority` | `true` | 以低于正常的优先级运行智能体及其启动的构建，让桌面保持流畅（Windows） |
| `orchestrator-agent-args` |  | 无论用哪个智能体，加在编排器的智能体命令之后的参数，例如 `--model opus`，按 shell 的读法传入；恢复时也会加上 |
| `ama-agent` |  | [Ama](./ama.md) 从下一次对话起运行的智能体命令；为空时用 `default-agent` 的 |
| `ama-agent-args` |  | 无论用哪个智能体，加在 Ama 的智能体命令之后的参数，例如 `--model sonnet`；恢复时也会加上 |
| `ama-prompt` |  | Ama 的角色提示词，Kero 会写入其文件夹中的 `CLAUDE.md` 和 `AGENTS.md`，行间用 `\n`；为空时用 Kero 的 |
| `ama-font-size` | `0` | Ama 窗口中文字的大小（磅）；`0` 表示比 `font-size` 小 1 磅 |
| `ama-hide-status-line` | `true` | 仅对 Ama 隐藏 Claude Code 的状态栏（在 Ama 文件夹的 `.claude/settings.json` 中写一个空的）；你自己的 Claude Code 设置保持不变 |
| `resume-command-claude` |  | 恢复 Claude Code 对话的命令，用于恢复、[搜索](./sessions.md#search)和恢复会话，像你自己的命令和函数一样在你的 shell 中运行，如 `cc --yolo --resume {session}`；其中的 `{session}` 会换成对话的 ID，没有时 ID 加在末尾；留空则为 `claude --resume {session}` |
| `resume-command-codex` |  | Codex 的同类命令；留空则为 `codex resume {session}` |
| `resume-command-pi` |  | Pi 的同类命令；留空则为 `pi --session {session}` |
| `resume-command-opencode` |  | OpenCode 的同类命令；留空则为 `opencode --session {session}` |
| `resume-command-agy` |  | Antigravity CLI 的同类命令；留空则为 `agy --conversation {session}` |

## 主机

应用会显示这些机器上的会话，`kero -H` 也能连到它们。参见[远程主机](./remote.md)。

| 配置项         | 默认值  | 说明 |
| -------------- | ------- | ---- |
| `host`         |         | 一台主机，写作 `name=address`：通过 SSH 连接时用 `me@devbox` 或 `ssh://…`，WSL 用 `wsl://distro`，kerod 的 tailnet 监听地址用 `http(s)://…`。在后面加上 ` remote-control` 可允许它的程序操控应用，加上 ` color=teal`（red、orange、amber、green、teal、blue、purple 或 pink）可为它的会话标色。每台主机写一行 |
| `listen`       |         | 允许其他机器上的 Kero 连接本机：`tailnet://:7373` 监听本机的 Tailscale 地址，`tailnet-serve://` 使用 Tailscale Serve。每个地址写一行 |
| `listen-allow` |         | 除本机所有者外还允许谁连接：某个 tailnet 登录账号、`tag:name`，或用 `*` 允许 tailnet 上的所有人。每项写一行 |
| `remote-updates` | `false` | 允许你其他机器上的 Kero 把这里的 Kero 应用更新到它的版本，应用会随之重新启动 |

## Git

| 配置项        | 默认值  | 说明                                                                                              |
| ------------- | ------- | ------------------------------------------------------------------------------------------------- |
| `git-status`  | `true`  | 显示每个会话的分支和[改动](./changes.md)                                                          |
| `diff-layout` | `auto`  | 改动标签页中的 diff 布局：`unified`、`split`（左右对照）或 `auto`（够宽时左右对照）               |
| `wrap-lines`  | `false` | diff 和从文件标签页打开的文件中的长行自动换行，而不是横向滚动                                       |
| `branch-max-age` | `0` | 在分支切换器中隐藏那么多周没有提交的分支，除非筛选找到它们；`0` 表示不隐藏 |
| `worktree-base` | `default` | [会话专属工作树](./worktrees.md)中你命名的新分支的起点：`default` 为仓库的默认分支，`current` 为项目文件夹所在的分支 |
| `worktree-dir` |        | 会话专属工作树的存放位置，各自放在仓库名之下；留空则放在仓库内的 `.kero/worktrees` |
| `worktree-from-origin` | `true` | 创建会话专属工作树前先获取基础分支，并从远程的分支创建；获取失败时（如离线），或本地分支有远程没有的提交时，从本地分支创建 |
| `worktree-branch-prefix` | `semantic` | Kero [根据新工作树的任务](./sessions.md#new-session-dialog)命名的分支前缀：`semantic` 为工作类型，如 `feat/` 或 `fix/`；`static` 为 `worktree-branch-static-prefix`；`custom` 则按 `worktree-branch-prompt` 的要求 |
| `worktree-branch-static-prefix` | `kero/` | `worktree-branch-prefix` 为 `static` 时的前缀；其中的 `{type}` 是工作类型 |
| `worktree-branch-prompt` |        | 如何根据任务为新工作树的分支命名，替代 Kero 自带的，行之间用 `\n` |
| `worktree-cleanup-enabled` | `false` | 在 Kero 启动时和每小时一次，按下方任一规则[删除 Kero 创建的工作树](./worktrees.md#cleaning-up-worktrees) |
| `worktree-cleanup-inactive-days` | `30` | 删除这么多天里没有提交、检出或会话的工作树；`0` 表示从不 |
| `worktree-cleanup-merged` | `true` | 分支在 GitHub 上的拉取请求按工作树所在的提交合并后，删除该工作树 |
| `worktree-cleanup-unchanged` | `false` | 删除没有默认分支之外提交的工作树 |
| `worktree-cleanup-closed` | `false` | 删除已没有会话的工作树 |
| `worktree-cleanup-project` |  | 项目自己的清理，按文件夹：`<文件夹>=off`，或 `<文件夹>=` 加上逗号分隔的 `inactive:<天数>`、`merged`、`unchanged`、`closed`；可重复 |
| `commit-message-command` |  | 为已暂存的改动[撰写提交信息](./changes.md#committing)的命令，在你的 shell 中运行，提示通过标准输入传入，如 `llm -m gpt-5`；其中的 `{session}` 会换成要分叉的窗格中智能体对话的 ID，如 `cc -p --resume {session} --fork-session`；留空则分叉窗格中智能体的对话，没有对话时新运行 Claude Code 或 Codex |
| `commit-message-prompt` |  | 智能体撰写提交信息的方式：放在最近的提交和已暂存的差异之前的说明；留空则用 Kero 自己的（显示在 设置 › Git 中）。换行写作 `\n` |
| `pr-message-prompt` |  | 智能体撰写[拉取请求](./pull-requests.md#new-pull-request)标题和描述的方式，同 `commit-message-prompt` |
| `pr-notify` | `review` | 项目所在 GitHub 仓库的哪些新拉取请求会[通知你](./pull-requests.md#pull-request-notifications)：`review`，请求你审查的；`all`，别人打开的每一个；`off`，都不通知，此时也停止检查 |
| `pr-poll-interval` | `5` | Kero 检查新拉取请求的间隔，单位为分钟 |
| `pr-watch-wake` | `all` | [会话的拉取请求](./pull-requests.md#a-session-s-pull-request)的哪些情况会唤醒会话中的智能体：`all`，检查失败和通过、他人的评论和审查、合并冲突；`failures`，检查失败和合并冲突；`off`，什么也不做，并停止关注 |
| `review-command` |  | [审查](./pull-requests.md#reviewing-with-an-agent)仓库拉取请求的智能体命令，如 `owner/name=codex --full-auto`；留空则为 `claude`。智能体把提示词作为一个参数收到，放在 `{prompt}` 处，否则放在命令之后；其中也可使用拉取请求的占位符。每个仓库重复一行 |
| `review-prompt` |  | 交给审查智能体的提示词，如 `owner/name=/code-review {ticket} #{number}`；留空则用 Kero 自己的。换行写作 `\n`。每个仓库重复一行 |
| `pr-review-prompt` |  | 没有自己的 `review-prompt` 的仓库中，交给[审查](./pull-requests.md#reviewing-with-an-agent)智能体的提示词；留空则用 Kero 自己的。换行写作 `\n` |
| `pr-guide-prompt` |  | 交给编写拉取请求[审查导览](./pull-requests.md#review-guides)的智能体的提示词；留空则用 Kero 自己的。换行写作 `\n` |
| `repo-commit-message-prompt` |  | 仓库自己的 `commit-message-prompt`，如 `owner/name=Write in Finnish`。每个仓库重复一行 |
| `repo-pr-message-prompt` |  | 仓库自己的 `pr-message-prompt`，同 `repo-commit-message-prompt` |
| `repo-merge-method` |  | 仓库拉取请求默认的[合并](./pull-requests.md#merging-and-other-actions)方式，例如 `owner/name=rebase`：`merge`、`squash` 或 `rebase`。未设置时，使用仓库允许的压缩、合并、变基中的第一个 |

## 文件

| 键       | 默认值 | 说明                                                                                                                  |
| -------- | ------ | --------------------------------------------------------------------------------------------------------------------- |
| `editor` | 空     | **在编辑器中打开**运行的命令，后接文件路径，如 `code`、`zed` 或 `"C:\Tools\editor.exe" -n`；留空则用系统打开该文件的应用打开文件，用系统打开文本文件的应用打开文件夹 |
| `files-hidden` | `true` | 在文件标签页中显示点文件 |

<a id="browser"></a>

## 浏览器

| 配置项                | 默认值                     | 说明                                                                                |
| --------------------- | -------------------------- | ----------------------------------------------------------------------------------- |
| `browser-block-ads`   | `true`                     | 在浏览器窗格中[拦截广告和跟踪器](./panes.md#blocking-ads)                            |
| `browser-filter-list` | `easylist`、`easyprivacy`  | 用于拦截的过滤列表。每个列表写一行；留空则不使用任何列表                            |
| `browser-devtools`    | `false`                    | Kero 启动时在 `127.0.0.1` 上为 Playwright 和 chrome-devtools-mcp 打开 [DevTools 端口](./panes.md#driving-panes-with-devtools-tools)。仅限 Windows |
| `browser-devtools-port` | `9222`                   | `browser-devtools` 打开的端口；`0` 表示由浏览器选择，`kero browser devtools` 会打印它 |

`browser-filter-list` 可以填 Kero 内置列表的名称，也可以填任意 Adblock Plus 语法列表的 `https://` URL：

| 名称               | 列表                                                                |
| ------------------ | ------------------------------------------------------------------- |
| `easylist`         | EasyList：广告                                                      |
| `easyprivacy`      | EasyPrivacy：跟踪器和统计分析                                       |
| `peter-lowe`       | Peter Lowe 列表：广告和跟踪服务器                                   |
| `easylist-china`   | EasyList China：中文网站上的广告                                    |
| `fanboy-cookie`    | EasyList Cookie List：Cookie 提示和同意横幅                         |
| `fanboy-social`    | Fanboy's Social Blocking List：社交媒体按钮和嵌入内容               |
| `fanboy-annoyance` | Fanboy's Annoyance List：弹窗和提示，并包含上面两个列表             |

```ini
browser-filter-list = easylist
browser-filter-list = easyprivacy
browser-filter-list = fanboy-cookie
browser-filter-list = https://example.com/my-filters.txt
```

<a id="keyboard"></a>

## 键盘

`keybind` 用于重新绑定操作，格式为 `<keys>=<action>`。每个绑定写一行。把操作设为 `unbind` 即可释放对应按键。

按键由修饰键和一个键用 `+` 连接而成。`cmd`（或 `super`、`command`）在 macOS 上是 ⌘，在 Windows 和 Linux 上是 <kbd>Ctrl</kbd>；`ctrl`（`control`）是 <kbd>Ctrl</kbd>；`alt`（`opt`、`option`）是 <kbd>Alt</kbd> 或 <kbd>⌥</kbd>；还有 `shift`。键可以是字母、数字或标点符号，也可以是 `enter`（`return`）、`tab`、`space`、`backspace`、`delete`、`escape`（`esc`）、`up`、`down`、`left`、`right`、`home`、`end`、`pageup`、`pagedown`，以及表示 <kbd>+</kbd> 的 `plus`。因此下面的 `cmd+shift+d` 在 Windows 上是 <kbd>Ctrl</kbd> <kbd>Shift</kbd> <kbd>D</kbd>。

```ini
keybind = cmd+shift+d=pane.split.down
keybind = cmd+k=palette.open
keybind = cmd+b=unbind
```

运行 `kero actions` 查看所有操作 id，默认快捷键见[键盘快捷键](./shortcuts.md)。
