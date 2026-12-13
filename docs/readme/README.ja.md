<p align="center"><img src="../../assets/icon/automan-macos-1024.png" width="112" alt=""></p>
<h1 align="center">Automan</h1>
<p align="center"><b>AI エージェントに iPhone や Android スマホを使わせる。あなたは見守り、承認し、引き継ぐ。</b></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/blob/main/LICENSE"><img src="https://img.shields.io/github/license/zero-agentic/automan?style=flat-square&color=orange" alt="License"></a> <a href="https://github.com/zero-agentic/automan/releases/latest"><img src="https://img.shields.io/github/v/release/zero-agentic/automan?style=flat-square&color=orange" alt="Release"></a> <a href="https://github.com/zero-agentic/automan/releases"><img src="https://img.shields.io/github/downloads/zero-agentic/automan/total?style=flat-square&color=brightgreen" alt="Downloads"></a> <a href="https://github.com/zero-agentic/automan/releases/latest"><img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey?style=flat-square" alt="Platform: macOS, Windows, Linux"></a></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/releases/latest">ダウンロード</a> · <a href="#はじめに">はじめに</a> · <a href="#よくある質問">よくある質問</a></p>
<p align="center"><a href="../../README.md">English</a> · <a href="../../README.zh-CN.md">简体中文</a> · 日本語 · <a href="README.tr.md">Türkçe</a> · <a href="README.vi.md">Tiếng Việt</a></p>
<p align="center"><sub>この README はコミュニティによる翻訳です。最新の内容は英語版の <a href="../../README.md">README.md</a> を参照してください。</sub></p>
<p align="center"><img src="../../assets/readme/demo-ja.gif" width="760" alt="「Automan に任せる」がショップアプリでコーヒーの注文を支払う。Automan は「許可」がクリックされるまで “Pay $8.50” のタップを保留し、そのあと注文が通る"><br><sub>架空のショップを入れた Android エミュレータ。支払いは「許可」を待ちます。</sub></p>

Claude Code、Codex、Cursor など、どの MCP エージェントでも Automan を通して本物のスマホを操作できます。危険な操作はあなたの承認を待ち、それを強制するのはエージェントへの指示ではなく Automan です。エージェントがない？ Automan があなたの選んだモデルで自分でタスクをこなします。

- **すべてのプラットフォーム。** macOS、Windows、Linux。Android 10〜17、iOS 16 以降の iPhone と iPad。
- **どのエージェントもワンクリック。** 「設定 › エージェント」がパソコン上のエージェントを接続します。
- **スマホの Automan。** Android と iPhone で、自分のモデルでタスク。パソコンは要りません。
- **たくさんのスマホ。** 1 つのタスクをたくさんのスマホで、1 台にスプレッドシートの 1 行ずつ。
- **ロックされたスマホ？** PIN を保存すれば、パソコンからロックを解除できます。「フルアクセス」では自動で。PIN は `~/.automan` 内のファイルに保存され、このパソコンのプログラムやエージェントも読めます。
- **小さくてネイティブ。** 16〜22 MB、[MyGo](https://github.com/egoist/mygo) が GPU で描画。Electron は使いません。
- **無料でオープンソース。** Apache-2.0。アカウント不要。

<table>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/card-approval-ja.jpg" width="100%" alt="Automan がエージェントの “Pay $8.50” のタップを保留し、メッセージ欄の上の「承認が必要です」カードが「拒否」と「許可」で「支払い：“Pay $8.50”？」と尋ねている"><br><b>大事なことはあなたが承認。</b> 支払いは、エージェントが何を指示されていても、あなたのクリックを待ちます。10 言語で見分けます。</td>
<td width="50%" valign="top"><img src="../../assets/readme/card-modes-ja.jpg" width="100%" alt="メッセージ欄の「権限モード」メニューと、デフォルトのモードが「自動」の「設定 › 安全」"><br><b>どこまで任せるかはあなたが決める。</b> 「読み取り専用」「ルール」「自動」「フルアクセス」を、チャットごとかエージェントごとに（<a href="#権限モード">モード</a>）。銀行、ウォレット、パスワードのアプリはどのモードでも隠れたままです。</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/card-second-screen-ja.jpg" width="100%" alt="Claude Code はバックグラウンドの自分の画面で作業し、スマホ自体の画面はロックされたまま"><br><b>スマホはあなたのもの。</b> Android 13 以降では、エージェントは隠れた 2 つ目の画面で作業し、スマホはロックされたままです。</td>
<td width="50%" valign="top"><img src="../../assets/readme/card-take-over-ja.jpg" width="100%" alt="いまはあなたが操作中：あなたがメッセージを使っている間 Automan は一時停止し、ページの上部と会話の下に「返す」がある"><br><b>いつでも引き継げる。</b> 画面に触れると、エージェントは「返す」まで一時停止します。「すべて停止」：⌥⌘.（Windows と Linux では Ctrl+Alt+.）。</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/card-recording-ja.jpg" width="100%" alt="アクティビティ：終わったタスクの手順と画面録画。許可した支払いのところで一時停止している"><br><b>すべての実行を記録。</b> 手順、スクリーンショット、画面録画。HTML で書き出せます。パソコンに保存されます。</td>
<td width="50%" valign="top"><img src="../../assets/readme/card-ask-automan-ja.jpg" width="100%" alt="「Automan に任せる」がコーヒーの注文を支払った：ショップアプリの Order placed 画面、タスク、手順、Automan の返答"><br><b>Automan に任せることも。</b> スマホの横にタスクを入力します。ルールは同じです（<a href="#automan-に任せる">Automan に任せる</a>）。</td>
</tr>
</table>

**ステータス：** pre-alpha。実機の Android スマホと iPhone で、Claude Code によってエンドツーエンドでテストしています。

## はじめに

### 必要なもの

| | 必要なもの |
| --- | --- |
| **Mac** | macOS 13 以降 |
| **Windows** | Windows 10 または 11、x64 |
| **Linux** | x86-64、glibc 2.29 以降と GTK 4.14 以降（Ubuntu 24.04、Debian 13 以降） |
| **Android スマホ** | Android 10〜17 と USB ケーブル。adb は Automan に入っています。HarmonyOS 5 以降の Huawei のスマホは Android が動かないので使えません |
| **iPhone または iPad** | iOS 16 以降と USB ケーブル（[iPhone](#iphone)） |
| **または仮想スマホ** | iOS シミュレータ（Xcode のある Mac）か Android エミュレータ（Android Studio） |
| **エージェント** | どの MCP エージェントでも、なくても。[Automan に任せる](#automan-に任せる) はあなたのモデルを使います |

### 1. Automan をインストールする

[最新のリリース](https://github.com/zero-agentic/automan/releases/latest)から：

- **Mac：** `automan-<version>-arm64.dmg`（Apple silicon）か `automan-<version>-amd64.dmg`（Intel）。Automan を「アプリケーション」にドラッグします。
- **Windows：** `automan-setup-<version>-amd64.exe`。管理者権限は要りません。まだ署名されていないので、SmartScreen に止められたら「詳細情報」、次に「実行」を選びます。ポータブル版：`automan-<version>-windows-amd64.zip`。
- **Linux：** Debian と Ubuntu では `sudo apt install ./automan_<version>_amd64.deb`。または `automan-<version>-linux-amd64.tar.gz` を専用のフォルダーに展開して `automan` を実行します。

### 2. スマートフォンを接続する

Automan を開いて「スマホを追加」を選びます。「チェック」（スマホの下の ⋯）が、何が動いているかと、残りの直し方を示します。

<table>
<tr>
<td width="50%" valign="top"><img src="../../assets/readme/add-android-ja.png" width="100%" alt="「スマホを追加 › Android」で Xiaomi を選んだところ：開発者向けオプションと USB デバッグのスイッチの場所"><br><sub>「スマホを追加 › Android」、Xiaomi を選んだところ。</sub></td>
<td width="50%" valign="top"><img src="../../assets/readme/checkup-ja.png" width="100%" alt="Pixel の「チェック」：adb、接続、デバッグ、タップと入力は問題なし。スマホの Automan はインストールが必要"><br><sub>Pixel（エミュレータ）の「チェック」。直すところが 1 つあります。</sub></td>
</tr>
</table>

#### Android

「スマホを追加 › Android」が、メーカーごとの手順を示します（Xiaomi、OPPO、vivo、HONOR、HUAWEI、Samsung、Pixel など）：

1. スマホで「開発者向けオプション」と「USBデバッグ」をオンにします。
2. ケーブルでつなぎ、スマホで「許可」をタップします。Android 11 以降では「Wi-Fi でペアリング」もできます。Android 10 では、つないでから「Wi-Fi 接続に切り替え…」を選びます。
3. Automan にアプリをスマホへインストールさせます：画面の読み取りが 2 秒から約 70 ms になり、どの言語でも入力できます。

Windows ではメーカーの USB ドライバーが、Linux では Android の udev ルール（Debian と Ubuntu では `android-sdk-platform-tools-common`）が要るスマホもあります。どれが要るかは Automan が伝えます。

#### iPhone

「スマホを追加 › iPhone」が案内します：つないで「信頼」をタップし、デベロッパモードをオンにします。Windows では「Apple デバイス」が、Linux では `usbmuxd` が必要です。

| iOS | 必要なこと |
| --- | --- |
| 27 以降 | スマホでは何も要りません |
| 17.4〜26 | Xcode のある Mac から「iPhone の Automan をインストール」を一度（無料の Apple ID では 7 日ごとにやり直しが必要です。Automan が知らせます） |
| 16〜17.3 | USB 経由の WebDriverAgent。Xcode で準備します |

Apple のデベロッパディスクイメージは Xcode に付属しているほか、Automan が提案するサードパーティのミラーからも手に入ります。iOS 17.4 以降では、iPhone と iPad は Wi-Fi でも使えます（「設定 › スマホ › Wi-Fi で iPhone と iPad を使う」）。

### 3. エージェントに Automan を追加する

「設定 › エージェント › 接続」で、Automan を Claude Code、Claude Desktop、Codex、Cursor、VS Code、Copilot CLI、Windsurf、Gemini CLI に追加します。エージェント向けのガイド [SKILL.md](../SKILL.md) も一緒です。

<p align="center"><img src="../../assets/readme/agents-ja.png" width="620" alt="「設定 › エージェント › エージェントを接続」：Claude Code、Codex、VS Code に「接続」がある"></p>

ほかのエージェント：「エージェントを手動で追加」がコマンドを表示します。Linux のパッケージでは：

```json
{ "mcpServers": { "automan": { "command": "automanctl", "args": ["mcp"] } } }
```

Mac では：`/Applications/Automan.app/Contents/MacOS/Automan mcp`。別のパソコンやコンテナの中のエージェントは [HTTP](../mcp.md#over-http) で接続します。

### 4. 試してみる

エージェントに頼んでみましょう：「スマホでメッセージを開いて、Sam に遅れると伝えて。」初回は、Automan がそのエージェントを許可するかと、使ってよいアプリを尋ねます。

手元にスマホがない？ 「スマホを追加 › 仮想スマホ」を使うか、2 台のデモ用スマホで Automan を起動します：`/Applications/Automan.app/Contents/MacOS/Automan --fake`（Mac）、`automanctl --fake`（Linux）、`& "$env:LOCALAPPDATA\Programs\Automan\Automan.exe" --fake`（Windows）。

## Automan の使い方

### 権限モード

| モード | 先に確認すること |
| --- | --- |
| **読み取り専用** | エージェントは見る、アプリを開く、検索するだけ。確認が要る操作は拒否されます |
| **ルール** | 支払い、インストール、スマホの設定、スマホへのファイルのコピー、そして「設定 › 安全」の確認ルール（送信、削除、通話…） |
| **自動**（デフォルト） | 支払い、インストール、スマホの設定、スマホへのファイルのコピー |
| **フルアクセス** | なし |

チャットごと：メッセージ欄の「権限モード」。エージェントごと：「設定 › エージェント」。デフォルト：「設定 › 安全 › デフォルトのモード」。どのモードでも、ブロック中のアプリ（銀行、ウォレット、パスワードマネージャー、あなたが追加したもの）は隠れたまま、パスワードとワンタイムコードの欄は閉じたままで、モードを変えられるのはあなただけです。

### Automan に任せる

「設定 › プロバイダ」でプロバイダと API キーを追加し（DeepSeek、Qwen、Kimi、Zhipu GLM、Anthropic、OpenAI、Gemini、OpenRouter、Ollama、LM Studio など）、「設定 › エージェント」でモデルを選び、スマホの横にタスクを入力します。モード、承認、ブロック中のアプリは同じです。デフォルトでは 100 手順、20 分、または US$2 で止まります。

- 作業中にも**メッセージを送れます**。終わったタスクは「続ける」で続けられます。
- **記憶：** 「覚える」を選んだときだけ残すメモ。
- **スキル：** アプリや作業のしかたについてのメモ（「設定 › エージェント › スキル」）。
- **スケジュールしたタスク：** 決まった時刻に、または条件が成り立つときだけ（パソコンと Android）。
- **エージェントやシェルから：** `phone_task_run`、または `automanctl task run "Set an alarm for 7:00"`（[詳細](../mcp.md#from-a-shell-automanctl-task)）。

### たくさんのスマホでのタスク

- **すべてのスマホ：** すべてのスマホのライブウォール。グループとタグ付き。
- 横の **Automan** は、スプレッドシートをデータセットにし、選んだスマホにタスクを提案します。「開始」をクリックするまで何も実行されません。
- **タスクを送る：** 「全台で実行」または「データで分ける」（1 台に 1 行ずつ。データセット、貼り付けた表、CSV、TSV、JSON、xlsx ファイルから）。
- **結果**は型付きで返り、データセットに書き戻せます。
- **対応が必要：** すべてのリクエストを 1 か所に。たくさんのスマホでの同じ承認は 1 枚のカードになります。「1 台ずつ対応」は、あなたに同じことを求めるスマホを順に案内します。
- **テンプレート**は、選んだスマホやグループで、スケジュールに従って実行されます。

### 外出先のスマートフォン

パソコンと Android スマホに [Tailscale](https://tailscale.com) があれば、モバイルデータや別の Wi-Fi にいるスマホにも Automan が届きます。家で一度設定します：「設定 › スマホ › 外出先で使う」。

<a id="automan-on-the-phone"></a>

### スマホの Automan

Automan のアプリが、あなたのモデルと API キーで、スマホの上でタスクをこなします。危険な操作はそこでもあなたに確認します。

- **Android：** Automan のスマホのページからインストールするか、スマホで [`automan-android.apk`](https://github.com/zero-agentic/automan/releases/latest/download/automan-android.apk) を開きます。スマホを使っている間も隠れた画面で作業し（Android 13 以降）、フローティングボタンから画面についての質問に答え、スケジュールしたタスクを実行します。
- **iPhone：** Xcode のある Mac から「iPhone の Automan をインストール」。無料の Apple ID では [LocalDevVPN](https://apps.apple.com/app/localdevvpn/id6755608044) を使います。

### アップデート

Automan は、作業中のエージェントがいなくなると、自分自身と Android のアプリを更新します（「設定 › 詳細 › 自動更新」、デフォルトでオン）。ターミナルからは：`automanctl update`。

## よくある質問

<details>
<summary><b>エージェントが危険な操作を自分で承認できますか？</b></summary>

いいえ。承認は Automan の中、エージェントとスマホの間で行われます。「許可」をクリックするまで何も起きません。60 秒以内に答えがなければ拒否です。

</details>

<details>
<summary><b>エージェントに見えないものは何ですか？</b></summary>

- ブロック中のアプリ（デフォルトでは銀行、ウォレット、パスワードマネージャー。「設定 › 安全」）：画面も通知も見えません。1 回のタスクに限って許可できます。
- ワンタイムコード：隠されます。ただし「フルアクセス」では見えます。履歴では常に隠されます。
- パスワード欄：閉じたまま。テスト用アカウントのために許可した場合を除きます。
- スマホの PIN：スマホの画面には出ません。ロックを解除するために入力するのは Automan だけです。PIN は `~/.automan` 内のファイルにあり、このパソコンでファイルツールを持つエージェントは読めます。

</details>

<details>
<summary><b>スマホの画面はパソコンの外に出ますか？</b></summary>

あなたが選んだエージェントにだけ届きます。スクリーンショット、録画、履歴はパソコンに残ります（デフォルトで 30 日）。Automan は匿名の利用統計とクラッシュレポートを送りますが、画面、テキスト、アプリ名は決して送りません。「設定 › プライバシー」か `DO_NOT_TRACK=1` でオフにできます（[送られるもの](../TELEMETRY.md)）。

</details>

<details>
<summary><b>銀行アプリは Automan に気づきますか？</b></summary>

USBデバッグやユーザー補助サービスがオンだと起動を拒むものがあります。Automan の Android アプリがサービスをオンにするのはエージェントが作業している間だけです。その間にそうしたアプリを使うには「操作を引き継ぐ」を選びます。

</details>

<a id="install-companion-by-hand"></a>
<details>
<summary><b>スマホが USB 経由で Automan のアプリをインストールさせてくれません。</b></summary>

`automan-android.apk` をスマホにコピーして、そこで開きます。スマホのページの「automan-android.apk を表示」で、そのフォルダーが開きます。

</details>

<details>
<summary><b>コマンドを実行するエージェントにスマホを任せても安全ですか？</b></summary>

そのエージェントは adb を通してスマホに届き、Automan のルールを迂回できます。スマホにアクセスできないサンドボックスで動かすか、[HTTP](../mcp.md#over-http) で別のパソコンの Automan に接続してください。

</details>

## ソースからビルドする

Go 1.27.3 以降（Mac では Xcode のコマンドラインツールも）が必要です。画面のミラーには FFmpeg 9 の共有ライブラリが要ります。リリースには同梱されています。

```sh
make check                                                           # ビルド、vet、テスト
make app                                                             # macOS：FFmpeg 入りの Automan.app と .dmg
go tool mygo build -platform windows/amd64 apps/desktop/cmd/automan  # Windows
go tool mygo build -platform linux/amd64 apps/desktop/cmd/automan    # Linux：バイナリ、.deb、.tar.gz
go run ./apps/desktop/cmd/automan --fake                             # 2 台のデモ用スマホでアプリを起動
```

[docs/WORKING.md](../WORKING.md) は Automan の開発のしかた、[docs/DESIGN.md](../DESIGN.md) は仕組み、[docs/mcp.md](../mcp.md) はツール、[docs/RELEASING.md](../RELEASING.md) はリリースのパイプラインを説明しています。

```text
apps/desktop/cmd/automan/  アプリ、デーモン、MCP サーバー、CLI を 1 つのバイナリに
apps/desktop/ui/           デスクトップのクライアント（MyGo）
apps/android/, apps/ios/   スマホの Automan
internal/                  ゲートウェイ、ドライバー、ルールと承認、履歴、MCP、アップデート
harness/                   「Automan に任せる」のエージェント：モデル、セッション、スキル
services/telemetry/        利用統計とクラッシュレポートを受け取る Worker
docs/                      設計、エージェント向けガイド、MCP のリファレンス
```

## フィードバック

バグやアイデアは [GitHub issues](https://github.com/zero-agentic/automan/issues) へ。Automan の「ヘルプ › フィードバックを送信…」は診断情報を書き込みます。

## ライセンス

Apache-2.0
