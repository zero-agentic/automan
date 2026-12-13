<p align="center"><img src="assets/icon/automan-macos-1024.png" width="112" alt=""></p>
<h1 align="center">Automan</h1>
<p align="center"><b>让 AI 智能体操作你的 iPhone 和 Android 手机。你看着、批准、随时接管。</b></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/blob/main/LICENSE"><img src="https://img.shields.io/github/license/zero-agentic/automan?style=flat-square&color=orange" alt="License"></a> <a href="https://github.com/zero-agentic/automan/releases/latest"><img src="https://img.shields.io/github/v/release/zero-agentic/automan?style=flat-square&color=orange" alt="Release"></a> <a href="https://github.com/zero-agentic/automan/releases"><img src="https://img.shields.io/github/downloads/zero-agentic/automan/total?style=flat-square&color=brightgreen" alt="Downloads"></a> <a href="https://github.com/zero-agentic/automan/releases/latest"><img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey?style=flat-square" alt="Platform: macOS, Windows, Linux"></a></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/releases/latest">下载</a> · <a href="#开始使用">开始使用</a> · <a href="#常见问题">常见问题</a></p>
<p align="center"><a href="README.md">English</a> · 简体中文 · <a href="docs/readme/README.ja.md">日本語</a> · <a href="docs/readme/README.tr.md">Türkçe</a> · <a href="docs/readme/README.vi.md">Tiếng Việt</a></p>
<p align="center"><img src="assets/readme/demo-zh.gif" width="760" alt="「交给 Automan」在一个点单 App 里付咖啡订单，Automan 扣住“Pay $8.50”，等你点「允许」后才下单"><br><sub>Android 模拟器，店是编的。付款等你点「允许」。</sub></p>

Claude Code、Codex、Cursor 或任何 MCP 智能体通过 Automan 操作真实的手机。有风险的步骤等你批准，由 Automan 把关，不靠给智能体的指令。没有智能体？Automan 用你选的模型自己做。

- **全平台**：macOS、Windows、Linux。Android 10 到 17；iOS 16 及以上的 iPhone 和 iPad。
- **任何智能体，一键接入**：「设置 › 智能体」接入电脑上的智能体。
- **手机上的 Automan**：在 Android 和 iPhone 上用你自己的模型做任务，不用电脑。
- **多台手机**：一个任务发给多台手机，每台做表格里的一行。
- **手机锁着？** 保存 PIN 码，即可从电脑解锁；「完全访问」下自动解锁。PIN 码保存在 `~/.automan` 中的一个文件里，这台电脑上的程序和智能体都能读取。
- **小巧原生**：16–22 MB，由 [MyGo](https://github.com/egoist/mygo) 在 GPU 上绘制，没有 Electron。
- **开源免费**：Apache-2.0，不用注册账号。

<table>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-approval-zh.jpg" width="100%" alt="Automan 扣住智能体的“Pay $8.50”，输入框上方的「需要你批准」卡片问：付款：“Pay $8.50”？带「拒绝」和「允许」"><br><b>关键一步，由你批准。</b>付款等你点头，不管智能体收到什么指令。能认出 10 种语言的付款按钮。</td>
<td width="50%" valign="top"><img src="assets/readme/card-modes-zh.jpg" width="100%" alt="输入框的「权限模式」菜单，以及「设置 › 安全」里默认模式为「自动」"><br><b>放手多少，由你决定。</b>「只读」「规则」「自动」「完全访问」，按对话或按智能体选（<a href="#权限模式">权限模式</a>）。银行、钱包和密码类 App 在任何模式下都对智能体隐身。</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-second-screen-zh.jpg" width="100%" alt="Claude Code 在后台自己的屏幕上干活，手机自己的屏幕照样锁着"><br><b>手机还是你的。</b>Android 13 及以上，智能体在隐藏的第二块屏幕上干活，手机照样锁着。</td>
<td width="50%" valign="top"><img src="assets/readme/card-take-over-zh.jpg" width="100%" alt="现在由你操作：你用信息时 Automan 暂停，页面顶部和对话下方都有「交还」"><br><b>随时接管。</b>点一下投屏，智能体就暂停，直到你点「交还」。「全部停止」：⌥⌘.（Windows 和 Linux 上是 Ctrl+Alt+.）。</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-recording-zh.jpg" width="100%" alt="「活动」：一次任务的步骤和录屏，停在你允许的付款处"><br><b>每次运行都有记录。</b>步骤、截图和录屏，可导出为 HTML，都存在你的电脑上。</td>
<td width="50%" valign="top"><img src="assets/readme/card-ask-automan-zh.jpg" width="100%" alt="「交给 Automan」付了一笔咖啡订单：点单 App 里的 Order placed 页面、任务、步骤和 Automan 的回复"><br><b>也可以让 Automan 自己来。</b>在手机旁边输入任务，规则一样（<a href="#交给-automan">交给 Automan</a>）。</td>
</tr>
</table>

**状态**：pre-alpha。已用 Claude Code 在真实的 Android 手机和 iPhone 上完整跑通。

## 开始使用

### 需要准备什么

| | 需要 |
| --- | --- |
| **Mac** | macOS 13 或更高版本 |
| **Windows** | Windows 10 或 11，x64 |
| **Linux** | x86-64，glibc 2.29 或更高，以及 GTK 4.14 或更高（Ubuntu 24.04、Debian 13 或更新） |
| **Android 手机** | Android 10 到 17，一根 USB 线。Automan 自带 adb。不支持 HarmonyOS 5 及以后的华为手机，它们不再运行 Android |
| **iPhone 或 iPad** | iOS 16 或更高版本，一根 USB 线（[iPhone](#iphone)） |
| **或者虚拟手机** | iOS 模拟器（装了 Xcode 的 Mac）或 Android 模拟器（Android Studio） |
| **智能体** | 任何 MCP 智能体，没有也行：[交给 Automan](#交给-automan) 用你自己的模型 |

### 1. 安装 Automan

从[最新发布](https://github.com/zero-agentic/automan/releases/latest)下载：

- **Mac**：`automan-<version>-arm64.dmg`（Apple 芯片）或 `automan-<version>-amd64.dmg`（Intel），把 Automan 拖进「应用程序」。
- **Windows**：`automan-setup-<version>-amd64.exe`，不需要管理员权限。安装程序还没有签名：SmartScreen 拦下时，点「更多信息」，再点「仍要运行」。免安装版：`automan-<version>-windows-amd64.zip`。
- **Linux**：Debian 和 Ubuntu 上 `sudo apt install ./automan_<version>_amd64.deb`；其他系统把 `automan-<version>-linux-amd64.tar.gz` 解压到单独的文件夹，运行 `automan`。

### 2. 连接手机

打开 Automan，选「添加手机」。「体检」（投屏下方的 ⋯ 里）列出哪些正常、其余怎么修。

<table>
<tr>
<td width="50%" valign="top"><img src="assets/readme/add-android-zh.png" width="100%" alt="「添加手机 › Android」选了小米：在哪里打开开发者选项和 USB 调试开关"><br><sub>「添加手机 › Android」，选了小米。</sub></td>
<td width="50%" valign="top"><img src="assets/readme/checkup-zh.png" width="100%" alt="一台 Redmi 的「体检」：adb、连接和调试正常，手机上的 Automan 和点按需要修"><br><sub>一台 Redmi 的「体检」，有两项要修。</sub></td>
</tr>
</table>

#### Android

「添加手机 › Android」按品牌给出步骤（小米、OPPO、vivo、荣耀、华为、三星、Pixel 等）：

1. 在手机上打开开发者选项和「USB 调试」。
2. 插上手机，在手机上点「允许」。Android 11 及以上也可以「通过 Wi-Fi 配对」；Android 10 插上线后选「改用 Wi-Fi 连接…」。
3. 让 Automan 在手机上装它的应用：读屏幕约 70 ms（不装要 2 s），能输入任何语言。

个别手机在 Windows 上要装厂商的 USB 驱动，在 Linux 上要装 Android 的 udev 规则（Debian 和 Ubuntu 上是 `android-sdk-platform-tools-common`）。Automan 会告诉你缺什么。

#### iPhone

「添加手机 › iPhone」一步步带你做：插上手机，点「信任」，打开开发者模式。Windows 上要装 Apple 设备（Apple Devices），Linux 上要装 `usbmuxd`。

| iOS | 需要做什么 |
| --- | --- |
| 27 及以上 | 手机上什么都不用装 |
| 17.4 到 26 | 在装有 Xcode 的 Mac 上「安装 iPhone 上的 Automan」，装一次就行（免费 Apple ID 每 7 天要重装一次，Automan 会提醒你） |
| 16 到 17.3 | 通过 USB 使用 WebDriverAgent，用 Xcode 设置 |

Apple 的开发者磁盘映像随 Xcode 提供，也可以让 Automan 从第三方镜像下载。iOS 17.4 起，iPhone 和 iPad 也能通过 Wi-Fi 使用（「设置 › 手机 › 通过 Wi-Fi 使用 iPhone 和 iPad」）。

### 3. 把 Automan 接入智能体

「设置 › 智能体」里点「接入」，就能把 Automan 接入 Claude Code、Claude Desktop、Codex、Cursor、VS Code、Copilot CLI、Windsurf 或 Gemini CLI，并装上给智能体的说明 [SKILL.md](docs/SKILL.md)。

<p align="center"><img src="assets/readme/agents-zh.png" width="620" alt="「设置 › 智能体 › 接入智能体」：Claude Code 已接入；Claude Desktop、Codex、Cursor 和 VS Code 旁边有「接入」"></p>

其他智能体：「手动添加智能体」给出命令。用 Linux 安装包时：

```json
{ "mcpServers": { "automan": { "command": "automanctl", "args": ["mcp"] } } }
```

Mac 上：`/Applications/Automan.app/Contents/MacOS/Automan mcp`。在另一台电脑或容器里的智能体通过 [HTTP](docs/mcp.md#over-http) 连接。

### 4. 试一下

对智能体说：“在我手机上打开短信，告诉 Sam 我要晚点到。”智能体第一次连接时，Automan 会问你是否允许、能用哪些 App。

手边没有手机？用「添加手机 › 虚拟手机」，或者带两台演示手机启动 Automan：`/Applications/Automan.app/Contents/MacOS/Automan --fake`（Mac）、`automanctl --fake`（Linux）、`& "$env:LOCALAPPDATA\Programs\Automan\Automan.exe" --fake`（Windows）。

## 使用 Automan

### 权限模式

| 模式 | 哪些操作先问你 |
| --- | --- |
| **只读** | 智能体只能看、打开 App 和搜索；需要询问的操作直接拒绝 |
| **规则** | 付款、装 App、改手机设置、往手机里拷文件，以及你在「设置 › 安全」里定的询问规则（发送、删除、打电话等） |
| **自动**（默认） | 付款、装 App、改手机设置、往手机里拷文件 |
| **完全访问** | 什么都不问 |

按对话：输入框里的「权限模式」。按智能体：「设置 › 智能体」。默认：「设置 › 安全 › 默认模式」。在任何模式下，已屏蔽的应用（银行、钱包、密码管理器和你加的）都对智能体隐身，密码框和验证码框不让输入，模式只有你能改。

### 交给 Automan

在「设置 › 提供商」里添加提供商和 API 密钥（DeepSeek、通义千问、Kimi、智谱 GLM、Anthropic、OpenAI、Gemini、OpenRouter、Ollama、LM Studio 等），在「设置 › 智能体」里选模型，然后在手机旁边输入任务。权限模式、审批和已屏蔽的应用都一样。默认到 100 步、20 分钟或 2 美元就停。

- **干活时给它发消息**；任务结束后可以「继续」。
- **记忆**：你点「记住」才保存。
- **技能**：关于某个 App 或某种做法的说明（「设置 › 智能体 › 技能」）。
- **定时任务**：按时执行，或条件满足时才通知你（电脑和 Android）。
- **从智能体或终端交给它**：`phone_task_run`，或 `automanctl task run "Set an alarm for 7:00"`（[详情](docs/mcp.md#from-a-shell-automanctl-task)）。

### 多台手机上的任务

- **所有手机**：所有手机的实时设备墙，可以分组、加标签。
- **Automan** 在旁边把表格整理成数据集，并给选中的手机提出任务。你点「开始」才执行。
- **发任务**：「每台都做」「按数据分」（每台领一行，来自数据集、粘贴的表格，或 CSV、TSV、JSON、xlsx 文件）或「主控拆分」（Automan 拆分，你确认）。
- **结果**带类型返回，可以写回数据集。
- **待你处理**：所有请求集中在一处。多台手机上的同一个批准合并成一张卡片；「逐台处理」带你依次处理需要你做同一件事的手机。
- **模板**可以定时在选定的手机或分组上运行。

### 离家时使用手机

电脑和 Android 手机都装了 [Tailscale](https://tailscale.com) 后，手机用移动数据或别的 Wi-Fi 时 Automan 也能连上。在家设置一次：「设置 › 手机 › 离家时使用」。

<a id="automan-on-the-phone"></a>

### 手机上的 Automan

Automan 应用直接在手机上做任务，用你的模型和 API 密钥。有风险的步骤在手机上也会先问你。

- **Android**：在 Automan 里手机的页面上安装，或者在手机上打开 [`automan-android.apk`](https://github.com/zero-agentic/automan/releases/latest/download/automan-android.apk)。在隐藏的屏幕上干活，你照常用手机（Android 13 及以上）；悬浮按钮问屏幕上的内容；执行定时任务。
- **iPhone**：在装有 Xcode 的 Mac 上「安装 iPhone 上的 Automan」。免费 Apple ID 要配合 [LocalDevVPN](https://apps.apple.com/app/localdevvpn/id6755608044)。

### 更新

没有智能体干活时，Automan 自动更新自己和 Android 手机上的应用（「设置 › 高级 › 自动更新」，默认打开）。终端里：`automanctl update`。

## 常见问题

<details>
<summary><b>智能体能自己批准有风险的步骤吗？</b></summary>

不能。审批在 Automan 里，夹在智能体和手机之间。你点「允许」之前什么都不会发生；60 秒没回应就算拒绝。

</details>

<details>
<summary><b>哪些东西智能体看不到？</b></summary>

- 已屏蔽的应用（默认是银行、钱包和密码管理器；「设置 › 安全」）：看不到画面，收不到通知。可以只在一次任务里放行。
- 验证码：遮住，「完全访问」除外。历史记录里始终遮住。
- 密码框：不让输入，除非你为测试账号允许。
- 手机的 PIN 码：不会出现在手机屏幕上，只有 Automan 会输入它来解锁。它保存在 `~/.automan` 中的一个文件里，这台电脑上带文件工具的智能体能读取。

</details>

<details>
<summary><b>手机画面会离开我的电脑吗？</b></summary>

只会发给你选的智能体。截图、录屏和历史记录都留在你的电脑上（默认 30 天）。Automan 会发送匿名使用统计和崩溃报告，从不包含画面、文字或 App 名称；可以在「设置 › 隐私」里关掉，或者设置 `DO_NOT_TRACK=1`（[发送了什么](docs/TELEMETRY.md)）。

</details>

<details>
<summary><b>银行 App 会发现 Automan 吗？</b></summary>

有些在打开 USB 调试或无障碍服务时拒绝运行。Automan 的 Android 应用只在智能体干活时打开它的服务；这时要用这类 App，先「接管」。

</details>

<a id="install-companion-by-hand"></a>
<details>
<summary><b>手机不让 Automan 通过 USB 装应用。</b></summary>

把 `automan-android.apk` 拷到手机上打开。手机页面上的「显示 automan-android.apk」会打开它所在的文件夹。

</details>

<details>
<summary><b>把手机交给能执行命令的智能体安全吗？</b></summary>

它可以直接用 adb 操作手机，绕过 Automan 的规则。让它在碰不到手机的沙盒里运行，或者通过 [HTTP](docs/mcp.md#over-http) 连接另一台电脑上的 Automan。

</details>

## 从源码构建

需要 Go 1.27.3 或更高版本（Mac 上还要 Xcode 命令行工具），投屏需要 FFmpeg 9 的共享库。`make check` 构建并测试，`make app` 在 Mac 上打包 Automan.app，`go run ./apps/desktop/cmd/automan --fake` 带两台演示手机运行。详见 [README.md](README.md#build-from-source) 和 [docs/WORKING.md](docs/WORKING.md)。

## 反馈

bug 和建议：[GitHub issues](https://github.com/zero-agentic/automan/issues)。Automan 里的「帮助 › 发送反馈…」会附上诊断信息。

## 许可证

Apache-2.0
