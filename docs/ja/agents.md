---
title: コーディングエージェント
description: Claude Code、Codex などのエージェントに、自分の横で作業を動かし、Kero に進捗を報告することを教えます。
---

# コーディングエージェント

Kero で動くエージェントは、あなたと同じように `kero` コマンドを使えます: 下のペインで開発サーバーを起動し、2 つ目のエージェントにレビューを任せ、テストを待ち、行き詰まったらあなたに知らせます。

<a id="install-the-skill"></a>

## スキルをインストールする

```sh
kero skill setup
```

これで 2 つのものがインストールされます:

- エージェントに CLI を教える **スキル**。Claude Code は `~/.claude/skills/kero` から、CodeBuddy Code は `~/.codebuddy/skills/kero` から、Antigravity CLI（`agy`）は `~/.gemini/config/skills/kero` から、Codex、OpenCode などのエージェントは `~/.agents/skills/kero` から読み込みます。`SKILL.md` は短く、隣の `reference/` にある参照ファイルの一覧と、それぞれをいつ読むかだけを書いています。たとえば子セッションを始める前に `orchestrating.md`、オーケストレーターに報告する前に `reporting.md`、ハンドオフやマージの前に `worktrees-prs.md` です。エージェントはタスクに要るものだけを読みます。
- エージェントがセッションを始めるときに実行される **フック**。エージェントに、どの Kero セッションとペインにいるかを伝えるので、それを調べる手間が省けます。また、名前のないセッションに `fix-login-redirect` のようなタスクにちなんだ名前を付けさせるので、あなたが付ける必要はありません。さらに、エージェント自身のセッションを Kero に伝えるので、再起動のあとなど kerod が再起動したとき、エージェントは[会話を再開](./sessions.md#kerod)します。同じフックはエージェントが各ターンを終えるときにも実行され、ターンの終わりとその返答を Kero に伝えます。そのため[オーケストレーター](./orchestrators.md)は、子の画面がアイドルに見えたときではなく、ターンが終わったときにそれを知ります。このときフックは何も出力せず、バックグラウンドで実行されるので、エージェントを待たせません。

フックは、インストールされているエージェントごとに、それぞれが探す場所に置かれます:

| エージェント   | フックの場所                                                                                         |
| -------------- | ---------------------------------------------------------------------------------------------------- |
| Claude Code    | `~/.claude/settings.json` の `SessionStart`、`Stop`、`StopFailure`、`UserPromptSubmit` フック、`Bash` の `PreToolUse`、`PostToolUse`、`PostToolUseFailure` フックと、Kero のプラグイン `kero@kero` |
| CodeBuddy Code | `~/.codebuddy/settings.json` の `SessionStart` フック                                                |
| Codex          | `~/.codex/hooks.json` の `SessionStart`、`Stop`、`Interrupt` フックと、`Bash` の `PreToolUse`、`PostToolUse` フック |
| Pi             | 拡張機能 `~/.pi/agent/extensions/kero.ts`                                                            |
| OMP            | 拡張機能 `~/.omp/agent/extensions/kero.ts`                                                           |
| PiG            | 拡張機能 `~/.pig/agent/extensions/kero.ts`                                                           |
| OpenCode       | プラグイン `~/.config/opencode/plugins/kero`                                                         |
| Antigravity CLI | `~/.gemini/config/hooks.json` の `kero` という名前のフック（`SessionStart`、`PreInvocation`、`Stop`、`run_command` の `PreToolUse`、`PostToolUse`） |

Claude Code のプラグインは Kero 自身のフォルダーにあり、プラグインマーケットプレイス `kero` として提供されます。セットアップ時に Claude Code の `claude plugin` コマンドでマーケットプレイスを追加してインストールします。Claude Code は各セッションの開始時にそこから読み込むため、Kero の更新に追従します。

`CLAUDE_CONFIG_DIR`、`CODEBUDDY_CONFIG_DIR`、`CODEX_HOME`、`PI_CODING_AGENT_DIR`、`PI_CONFIG_DIR`、`PIG_CODING_AGENT_DIR`、`PIG_HOME`、`XDG_CONFIG_HOME` でエージェントのファイルの場所が変わっている場合、Kero はそれに従い、各設定ファイルのほかの部分はそのままにします。

1 つのエージェントだけをセットアップするには、`--agent` に `claude`、`codebuddy`、`codex`、`pi`、`omp`、`pig`、`opencode`、`agy` のいずれかを渡します。セットアップは一度だけです: スキルの各ファイルは Kero 自身のコピーへのリンク（Developer Mode でない Windows ではコピー）で、Kero のアップデートに合わせて更新され、新しいスキルが加えたファイルは追加され、なくなったファイルは削除されます。スキルのフォルダーに置いたあなた自身のファイルはそのまま残ります。Pi、OMP、PiG、OpenCode のプラグインも Kero が最新に保ちます。`kero skill status` で、各部分が最新かどうかがわかります。古い Kero が入れた Claude Code や Codex のフックは、ターン終了や[ビルド](#builds-and-tests)のフックがまだないため「outdated」と表示されます。`kero skill setup` をもう一度実行するか、**設定 › エージェント** の **アップデート** で追加されます。

```sh
kero skill status    # インストール済みのものと、それが最新かどうか
kero skill show      # SKILL.md を出力。kero skill show reporting は reference/reporting.md を出力
kero skill remove    # スキルとフックをアンインストール（あなた自身のファイルは残す）
```

フックが働くのはセットアップ後に始めたエージェントのセッションだけで、エージェントが先に確認を求めることもあります:

- **Claude Code** は、信頼したフォルダでのみフックを実行します。
- **Codex** は新しいフックの承認を求めます: `/hooks` で Kero のフックを承認してください。
- **OpenCode** は、バックグラウンドサービスの起動時にプラグインを読み込みます: 作業中のセッションがないときに、一度 `opencode service restart` を実行してください。

OpenCode はエージェントのコマンドをペインではなくバックグラウンドサービスで実行するので、`KERO_SESSION` と `KERO_PANE` がありません。代わりに Kero がエージェントにペインを伝え、エージェントはそれを対象として指定します。同じ理由で、OpenCode のエージェントからの `kero report` はそのペインに届きません。

Antigravity CLI は、起動時ではなく会話の最初のプロンプトでフックを実行します。それまで Kero は、ペインがどの会話のものかを知りません。また、フックが終わるのを待つので、ターンの始めと終わりに少し時間がかかります。

Kero の外では、フックは何もしません。

<a id="how-agents-get-keros-messages"></a>

## エージェントは Kero のメッセージをどう受け取るか

Kero はエージェントにメッセージを送ります: 子の報告を伝える[オーケストレーター](./orchestrators.md)、[PR の見守り](./pull-requests.md)、ページからの回答、**セッションに送る…** などです。それぞれ、エージェントがプロンプトに戻ったときに、そのエージェント独自の受け取り方法で一度だけ届きます。プロンプトであなたが入力中の内容には触れません:

| エージェント | メッセージの受け取り方 |
| ------------ | ---------------------- |
| Claude Code  | Kero のプラグインがセッション全体で `kero inbox` を実行し、Claude は各メッセージをイベントとして受け取ります。長いメッセージは冒頭が届き、Kero のフォルダーにあるファイルから全文を読めます。 |
| Codex        | Codex が独立したターンとして実行する `codex queue`。ターンを止めた後は、次のプロンプトまで Codex が保持します。 |
| OpenCode     | OpenCode のバックグラウンドサービスが、ターンの後にキューへ入れたプロンプトとして届けます。 |
| Pi、OMP      | Kero の拡張機能が独立したプロンプトとして、または進行中のターンの続きとして届けます。 |
| Antigravity CLI | ターンの終わりに Kero の `Stop` フックが渡し、エージェントはそのメッセージで作業を続けます。すでにプロンプトに戻っているときは受け取り方法がないため、プロンプトに入力されます。 |

あなた自身が送るもの（ページの回答、**セッションに送信…**、レビューの **エージェントに送信**）は、Claude Code にイベントとして届くことはありません。Claude はイベントをあなたの言葉とは受け取らず、あなたの回答どおりに動かないためです。代わりに、あなたの入力として Claude のプロンプトに入力されます。フックからのメッセージがあなたの言葉にならない Antigravity CLI でも同じです。

Claude Code は、バックグラウンドに送ったサブエージェントやシェルコマンドがまだ動いていても、ターンが終わればすぐにプロンプトに戻ります。そのときあなたも Kero も入力できます。エージェントはまだ作業中で、それらの結果は自分の次のターンで受け取るため、サイドバーと `kero wait` での状態は **working** のままです。Kero は、Claude Code の `Stop` フックでターンの終わりを知り、`UserPromptSubmit` フック、またはプロンプトを送る Enter で次のターンの始まりを知ります。まだ `Stop` フックがなかった Kero のフックのままだと、`kero skill setup` をもう一度実行するまで、メッセージはバックグラウンドの作業が終わるまで待ちます。

ほかのエージェントや、受け取りに失敗したエージェント（セットアップ前に起動したものなど）には、プロンプトにメッセージを入力して Enter を押します。その後あなたがペインに入力し始めると、Kero はそれ以上 Enter を押さないため、あなた自身の入力が送信されることはありません。

エージェントは `kero message <session> "<text>"`（`-` で標準入力から）で、ほかのセッションのエージェントに同じ方法でメッセージを送れます。受け取ったエージェントには「your orchestrator, session …」のように送り主が示されるので、`kero prompt` で送ったときのようにあなたの言葉と取り違えることはありません。`kero prompt` と `kero key` は、エージェントがプロンプトで尋ねる質問や許可に答えるために使います。Kero のメッセージはそれが済むまで待ちます。

メッセージが入力された理由を確かめるには: `kero status --json` では、Kero のリスナーがメッセージを受け取っている間、エージェントのペインに `"inbox": true` が表示されます。`kerod.log` には、メッセージごとに、待っているときとその理由（エージェントが作業中、または許可を待っている）、エージェントへの届き方、入力したものはその理由（リスナーがない、あなた自身の言葉、エージェントの受け取り方法の失敗）、届かないときはその理由（ペインが閉じたなど）が記録されます。ペインが閉じたことも、誰が閉じたか（アプリでのあなた、`kero close` とそれを実行したペイン、終了したペインのプログラム）とともに記録されます。kerod の起動直後は、Claude Code、Pi、OMP へのメッセージは、リスナーが戻るのを最大 15 秒待ってから入力されます。Windows で npm からインストールした Codex には、`codex.cmd` ではメッセージを渡せないため、パッケージに含まれる `codex.exe` を通して届けます。Codex の受け取りに失敗した場合は、5 分後に再び試します。

## エージェントにできること

自分の横で何かを動かす:

```sh
kero split --down -- npm run dev
kero new -n review -- claude
```

それを操作して結果を読む:

```sh
kero prompt review "review the changes in src/auth"
kero wait tests --for idle,error --timeout 10m
kero read tests -n 60
```

自分の横でテストを実行して、失敗した内容を読む:

```sh
pane=$(kero split --down -- go test ./...)
kero wait "$pane" --exit || kero read "$pane" -n 80
```

`git worktree list` にはない情報つきでリポジトリのワークツリーを見る（各ワークツリーのセッション、Kero が作ったか、削除で失うもの、自動クリーンアップがどうするか）。自分のセッションのワークツリー、セットアップ、プルリクエストを確かめる。自分のセッションを会話ごと git ワークツリー（新規でも既存でも）に移すか、メインのチェックアウトへ戻し、ターンの終わりにそこで続ける（[詳しく](./worktrees.md#moving-a-session-into-a-worktree)）:

```sh
kero worktree list
kero worktree status
kero worktree handoff fix-login --prompt "go on with the fix"
kero worktree handoff --main
```

プルリクエストを扱う: [レビューガイド](./pull-requests.md#review-guides)を書き、セッションにリンクされたプルリクエストを見ます。Kero はそれを見守り、チェックが失敗すると「Kero PR watch:」で始まるメッセージをエージェントのプロンプトに入力します。頼まれれば、マージ、更新、チェックアウトもします（[すべて](./cli.md)）:

```sh
kero pr guide stop src/queue.go:10-42 --title "The new queue" "Why it exists."
kero pr status                  # リンクされたプルリクエスト: チェック、コンフリクト
kero pr update-branch --rebase
kero pr stack update             # スタック: 各ブランチを下のブランチの上に戻す
kero pr merge --squash          # 頼まれたときだけ: マージは取り消せません
kero pr checkout 123 --worktree -- claude
```

状況をあなたに伝える:

```sh
kero report working "Migrating the database" --progress 40
kero report blocked "Approve the production deploy?"
kero report done "Deployed to staging"
```

`blocked` の報告でセッションは*待機中*になり、あなたに通知されます。エージェントがこれを使うのは、あなたなしでは続けられないときだけにしてください。スキルはエージェントに、この行を 7 語以内で最新に保つよう求めます: いま取り組んでいること、たどり着いた結果（「Done」ではなく「Fixed login redirect loop」）、または待っている質問です。

<a id="builds-and-tests"></a>

## ビルドとテスト

複数のエージェントが同時にビルドやテストを走らせると、セッションの数に関係なくマシン全体が重くなります。そこで Kero は、すべてのセッションを通して同時に走るビルドとテストを `heavy-slots` 個（デフォルトは 2、**設定 › エージェント › ビルドとテスト**）に抑えます:

- **Claude Code、Codex、Antigravity CLI** は何もしなくてかまいません: Kero の `PreToolUse` フックが、`go test`、`npm run build`、`cargo check`、`pytest`、`make` などのビルドやテストのシェルコマンドを、スロットが空くまで開始前に待たせ、`PostToolUse` フックが終了時にスロットを返します。待ち時間はコマンドの前にあるので、エージェントのコマンドのタイムアウトにもテスト自身のタイムアウトにも数えられません。待っている間、サイドバーのセッションの行に*ビルドのスロット待ち*と順番が表示され、エージェントにはどれだけ待ったかが伝えられます。
- **ほかのエージェントやスクリプト** はコマンドを包みます: `kero lock heavy -- go test ./...`。コマンドの実行中はスロットを持ち、どんな終わり方でも終了時に返します。その中の `kero lock heavy` はすぐに実行されます。

永遠に待つことも、スロットのせいで失敗することもありません: コマンドは最大 9 分（または `kero lock heavy --timeout`）待ち、その後はそのまま実行されます。スロットは、コマンドの終了、エージェントのターンの終了、ペインを閉じたとき、またはバックグラウンドに回されたビルドなら 30 分後に戻ります。開発サーバーやウォッチャー（`npm run dev`、`--watch`、`go run`）は数えません。自分のコマンドは `heavy-command` で追加し、`!` で外せます。`heavy-slots = 0` でオフになります。

Windows では、Kero はエージェントとそれが始めたすべてを通常より低い優先度でも実行します（`lower-agent-priority`）。ビルド中もデスクトップと Kero の反応が保たれます。WSL や Docker の中の作業は対象外です。

## ほかのエージェントを動かすエージェント

- [オーケストレーター](./orchestrators.md)は、作業を計画し、そのための子セッションを開始して見守るエージェントセッションです。あなたが話しかけるのはオーケストレーターだけです。
- [Ama](./ama.md) は Kero のヘルパーエージェントです。あなたの代わりにセッション、ワークツリー、プロジェクト、設定を開始・管理し、Kero についての質問に答えます。

<a id="remote-control"></a>

## リモート操作

**リモート操作** がオン（デフォルト、**設定 › エージェント**）なら、エージェントはアプリ自体も操作できます: `kero focus` でセッションを表示し、`kero do` でメニューのアクションを実行し、`kero browser` でブラウザペインを操作し、`kero pr review` でプルリクエストのレビューを始めます。エージェントを自分のセッションだけにとどめるには、`remote-control = false` でオフにします。[Ama](./ama.md#without-remote-control) には不要です。

## 環境変数

すべてのペインには次の変数があります:

| 変数           | 値                             |
| -------------- | ------------------------------ |
| `KERO_SESSION` | ペインのセッションの ID        |
| `KERO_PANE`    | ペインの ID                    |
| `KERO_SOCKET`  | kerod が待ち受ける場所。`kero` が kerod に接続するために使います |
| `TERM`、`COLORTERM` | `xterm-256color` と `truecolor` |
| `TERM_PROGRAM`、`TERM_PROGRAM_VERSION` | `ghostty` と Ghostty のバージョン。Kero のターミナルは Ghostty のものなので、Ghostty のキーや通知を知るプログラムはそれを使います |
| `LC_TERMINAL`、`LC_TERMINAL_VERSION` | `kero` と、そのプロトコルのバージョン |
| `SHELL`        | ペインのシェル。Windows では、bash のような POSIX シェルのときだけ |
| `LANG`         | kerod に `LANG`、`LC_ALL`、`LC_CTYPE` のどれもなかったときは `en_US.UTF-8` |
| `PATH`         | kerod のもので、末尾に `kero` のある Kero 自身の `bin` フォルダが付きます |

`env` 設定の変数はこれらの後に設定され、優先されます。ペインは、kerod が起動したときの環境（アプリの環境）の残りも受け取ります。ただし、`TMUX`、`VSCODE_*`、`GHOSTTY_*`、`CLAUDECODE`、`CLAUDE_CODE_*` のように、ほかのターミナルやエージェントのものは除きます。そのため、Kero は `NO_COLOR` のないシェルから起動してください。そうしないと、すべてのペインで色が出なくなります（[トラブルシューティング](./troubleshooting.md#panes-without-colors)）。[Ama](./ama.md) のペインには `KERO_AMA` も渡され、ワークツリーの[セットアップスクリプト](./worktrees.md#setup-scripts)には `KERO_WORKTREE_PATH`、`KERO_PROJECT_ROOT`、`KERO_WORKTREE_BRANCH` が渡されます。

スクリプトが Kero の中で動いているかどうかは、`$KERO_PANE` で確認できます。
