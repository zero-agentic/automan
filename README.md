<p align="center"><img src="assets/icon/automan-macos-1024.png" width="112" alt=""></p>
<h1 align="center">Automan</h1>
<p align="center"><b>Let AI agents use your iPhone or Android phone. You watch, approve and take over.</b></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/blob/main/LICENSE"><img src="https://img.shields.io/github/license/zero-agentic/automan?style=flat-square&color=orange" alt="License"></a> <a href="https://github.com/zero-agentic/automan/releases/latest"><img src="https://img.shields.io/github/v/release/zero-agentic/automan?style=flat-square&color=orange" alt="Release"></a> <a href="https://github.com/zero-agentic/automan/releases"><img src="https://img.shields.io/github/downloads/zero-agentic/automan/total?style=flat-square&color=brightgreen" alt="Downloads"></a> <a href="https://github.com/zero-agentic/automan/releases/latest"><img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey?style=flat-square" alt="Platform: macOS, Windows, Linux"></a></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/releases/latest">Download</a> · <a href="#get-started">Get started</a> · <a href="#faq">FAQ</a></p>
<p align="center">English · <a href="README.zh-CN.md">简体中文</a> · <a href="docs/readme/README.ja.md">日本語</a> · <a href="docs/readme/README.tr.md">Türkçe</a> · <a href="docs/readme/README.vi.md">Tiếng Việt</a></p>
<p align="center"><img src="assets/readme/demo.gif" width="760" alt="Ask Automan pays for a coffee order in a shop app; Automan holds the Pay $8.50 tap until Allow is clicked, then the order goes through"><br><sub>An Android emulator with a made-up shop. The payment waits for Allow.</sub></p>

Claude Code, Codex, Cursor or any MCP agent operates a real phone through Automan. Risky steps wait for your approval, enforced by Automan, not by what the agent is told. No agent? Automan does the task itself, with a model you choose.

- **Every platform.** macOS, Windows and Linux. Android 10 to 17; iPhone and iPad on iOS 16 or later.
- **Any agent, one click.** **Settings › Agents** connects the agents on your computer.
- **Automan on the phone.** Tasks on Android and iPhone with your own model, no computer.
- **Many phones.** One task across many phones, a row of your spreadsheet each.
- **Locked phone?** Save its PIN and unlock it from the computer; in Full access, by itself. The PIN is kept in a file in `~/.automan`, which programs and agents on this computer can read.
- **Small and native.** 16–22 MB, drawn on the GPU by [MyGo](https://github.com/egoist/mygo). No Electron.
- **Free and open source.** Apache-2.0. No account.

<table>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-approval.jpg" width="100%" alt="Automan holds the agent's Pay $8.50 tap; a Needs your approval card above the message box asks Pay: “Pay $8.50”? with Deny and Allow"><br><b>You approve what matters.</b> Payments wait for your click, whatever the agent is told. Recognized in 10 languages.</td>
<td width="50%" valign="top"><img src="assets/readme/card-modes.jpg" width="100%" alt="The message box's Permission mode menu, and Settings › Safety with Auto as the default mode"><br><b>You choose how much it may do.</b> Read only, Rules, Auto or Full access, per chat or per agent (<a href="#permission-modes">modes</a>). Banking, wallet and password apps stay hidden in every mode.</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-second-screen.jpg" width="100%" alt="Claude Code works on its own screen in the background while the phone's own screen stays locked"><br><b>Your phone stays yours.</b> On Android 13 and later, agents work on a hidden second screen while the phone stays locked.</td>
<td width="50%" valign="top"><img src="assets/readme/card-take-over.jpg" width="100%" alt="You're in control: Automan is paused while you use Messages, with Hand back in the page header and under the conversation"><br><b>Take over any time.</b> Touch the screen and the agent pauses until <b>Hand back</b>. <b>Stop all</b>: ⌥⌘. (Ctrl+Alt+. on Windows and Linux).</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-recording.jpg" width="100%" alt="Activity: a finished task's steps beside its screen recording, paused at the allowed payment"><br><b>Every run on record.</b> Steps, screenshots and a screen recording, exportable as HTML. Kept on your computer.</td>
<td width="50%" valign="top"><img src="assets/readme/card-ask-automan.jpg" width="100%" alt="Ask Automan paid for a coffee order: the shop app's Order placed screen, the task, its steps and Automan's reply"><br><b>Or let Automan do it.</b> Type a task beside the phone. Same rules (<a href="#ask-automan">Ask Automan</a>).</td>
</tr>
</table>

**Status:** pre-alpha. Tested end to end with Claude Code on real Android phones and iPhones.

## Get started

### What you need

| | You need |
| --- | --- |
| **Mac** | macOS 13 or later |
| **Windows** | Windows 10 or 11, x64 |
| **Linux** | x86-64 with glibc 2.29 or later and GTK 4.14 or later (Ubuntu 24.04, Debian 13 or newer) |
| **Android phone** | Android 10 to 17 and a USB cable. Automan brings its own adb. Not Huawei phones on HarmonyOS 5 or later, which run no Android |
| **iPhone or iPad** | iOS 16 or later and a USB cable ([iPhone](#iphone)) |
| **Or a virtual phone** | An iOS Simulator (Mac with Xcode) or an Android emulator (Android Studio) |
| **Agent** | Any MCP agent, or none: [Ask Automan](#ask-automan) uses your own model |

### 1. Install Automan

From [the latest release](https://github.com/zero-agentic/automan/releases/latest):

- **Mac:** `automan-<version>-arm64.dmg` (Apple silicon) or `automan-<version>-amd64.dmg` (Intel). Drag Automan to Applications.
- **Windows:** `automan-setup-<version>-amd64.exe`, no administrator rights needed. It is not signed yet: if SmartScreen stops it, choose **More info**, then **Run anyway**. Portable: `automan-<version>-windows-amd64.zip`.
- **Linux:** `sudo apt install ./automan_<version>_amd64.deb` on Debian and Ubuntu, or unpack `automan-<version>-linux-amd64.tar.gz` into a folder of its own and run `automan`.

### 2. Connect your phone

Open Automan and choose **Add phone**. **Checkup** (⋯ under the phone) shows what works and how to fix the rest.

<table>
<tr>
<td width="50%" valign="top"><img src="assets/readme/add-android.png" width="100%" alt="Add phone › Android with Xiaomi picked: where to turn on Developer options and the USB debugging switches"><br><sub><b>Add phone › Android</b>, with a Xiaomi picked.</sub></td>
<td width="50%" valign="top"><img src="assets/readme/checkup.png" width="100%" alt="A Redmi's Checkup: adb, the connection and debugging pass; Automan on the phone and tapping need fixing"><br><sub>A Redmi's <b>Checkup</b>, with two things to fix.</sub></td>
</tr>
</table>

#### Android

**Add phone › Android** shows the steps for your brand (Xiaomi, OPPO, vivo, HONOR, HUAWEI, Samsung, Pixel and others):

1. Turn on Developer options and **USB debugging** on the phone.
2. Plug it in and tap **Allow** on the phone. On Android 11 and later you can also **Pair over Wi-Fi**; on Android 10, plug it in and choose **Use Wi-Fi instead…**.
3. Let Automan install its app on the phone: screens read in about 70 ms instead of 2 s, and any language typed.

Some phones need their maker's USB driver on Windows, or Android's udev rules on Linux (`android-sdk-platform-tools-common` on Debian and Ubuntu). Automan says which.

#### iPhone

**Add phone › iPhone** takes you through it: plug in, tap **Trust**, turn on Developer Mode. Windows needs Apple Devices; Linux needs `usbmuxd`.

| iOS | What it takes |
| --- | --- |
| 27 and later | Nothing on the phone |
| 17.4 to 26 | **Install Automan on the iPhone**, once, from a Mac with Xcode (a free Apple ID needs it again every 7 days; Automan reminds you) |
| 16 to 17.3 | WebDriverAgent over USB, set up with Xcode |

Apple's developer disk image comes with Xcode, or from a third-party mirror Automan offers. From iOS 17.4, iPhones and iPads also work over Wi-Fi (**Settings › Phones › Use iPhones and iPads over Wi-Fi**).

### 3. Add Automan to your agent

**Settings › Agents › Connect** adds Automan to Claude Code, Claude Desktop, Codex, Cursor, VS Code, Copilot CLI, Windsurf or Gemini CLI, with its agent guide, [SKILL.md](docs/SKILL.md).

<p align="center"><img src="assets/readme/agents.png" width="620" alt="Settings › Agents › Connect an agent: Claude Code connected; Claude Desktop, Codex, Cursor and VS Code with Connect"></p>

Other agents: **Add an agent by hand** shows the command. With the Linux packages:

```json
{ "mcpServers": { "automan": { "command": "automanctl", "args": ["mcp"] } } }
```

On a Mac: `/Applications/Automan.app/Contents/MacOS/Automan mcp`. Agents on another computer or in a container connect over [HTTP](docs/mcp.md#over-http).

### 4. Try it

Ask your agent: "Open Messages on my phone and tell Sam I'm running late." Automan asks you to allow the agent the first time, and which apps it may use.

No phone at hand? **Add phone › Virtual phone**, or start Automan with two demo phones: `/Applications/Automan.app/Contents/MacOS/Automan --fake` (Mac), `automanctl --fake` (Linux), `& "$env:LOCALAPPDATA\Programs\Automan\Automan.exe" --fake` (Windows).

## Using Automan

### Permission modes

| Mode | What asks you first |
| --- | --- |
| **Read only** | Agents only look, open apps and search; anything that would ask is refused |
| **Rules** | Payments, installs, phone settings, copying files to the phone, and your ask rules in Settings › Safety (sends, deletions, calls…) |
| **Auto** (default) | Payments, installs, phone settings and copying files to the phone |
| **Full access** | Nothing |

Per chat: **Permission mode** in the message box. Per agent: **Settings › Agents**. Default: **Settings › Safety › Default mode**. In every mode, blocked apps (banking, wallet, password managers and any you add) stay hidden, password and one-time-code fields stay closed, and only you change the mode.

### Ask Automan

Add a provider and its API key in **Settings › Providers** (DeepSeek, Qwen, Kimi, Zhipu GLM, Anthropic, OpenAI, Gemini, OpenRouter, Ollama, LM Studio and more), pick a model in **Settings › Agents**, and type a task beside the phone. Same modes, approvals and blocked apps. Stops at 100 steps, 20 minutes or US$2 by default.

- **Message it** while it works; **Continue** a task that ended.
- **Memory:** notes it keeps only when you choose **Remember**.
- **Skills:** notes about an app or a way of working (**Settings › Agents › Skills**).
- **Scheduled tasks:** at set times, or only when a condition holds (computer and Android).
- **From an agent or a shell:** `phone_task_run`, or `automanctl task run "Set an alarm for 7:00"` ([details](docs/mcp.md#from-a-shell-automanctl-task)).

### Tasks on many phones

- **All phones:** a live wall of every phone, with groups and tags.
- **Automan** beside it turns a spreadsheet into a dataset and proposes a task for the phones you select. Nothing runs until you click **Start**.
- **Send task:** **Every phone** or **By data** (a row each, from a dataset, a pasted table or a CSV, TSV, JSON or xlsx file).
- **Results** come back typed and can be written back to the dataset.
- **Needs you:** every request in one place. The same approval on many phones is one card; **One by one** takes you through phones that need the same thing from you.
- **Templates** run on a schedule, on chosen phones or a group.

### Phones away from home

With [Tailscale](https://tailscale.com) on the computer and an Android phone, Automan reaches the phone on mobile data or another Wi-Fi. Set it up once at home: **Settings › Phones › Use away from home**.

<a id="automan-on-the-phone"></a>

### Automan on the phone

Automan's app does tasks on the phone itself, with your model and API key. Risky steps ask you there too.

- **Android:** install it from the phone's page in Automan, or open [`automan-android.apk`](https://github.com/zero-agentic/automan/releases/latest/download/automan-android.apk) on the phone. Works on a hidden screen while you use the phone (Android 13 and later), answers questions about the screen from a floating button, runs scheduled tasks.
- **iPhone:** **Install Automan on the iPhone** from a Mac with Xcode. With a free Apple ID it uses [LocalDevVPN](https://apps.apple.com/app/localdevvpn/id6755608044).

### Updates

Automan updates itself and its Android app once no agent is working (**Settings › Advanced › Update automatically**, on by default). From a terminal: `automanctl update`.

## FAQ

<details>
<summary><b>Can an agent approve its own risky step?</b></summary>

No. Approvals happen in Automan, between the agent and the phone. Nothing happens until you click **Allow**; no answer in 60 seconds means no.

</details>

<details>
<summary><b>What can't agents see?</b></summary>

- Blocked apps (banking, wallet and password managers by default; **Settings › Safety**): no screens, no notifications. You can allow one for a single task.
- One-time codes: masked, except in Full access. History always masks them.
- Password fields: closed, unless you allow them for test accounts.
- The phone's PIN: not on the phone's screen; only Automan enters it, to unlock. It is in a file in `~/.automan`, which agents with file tools on this computer can read.

</details>

<details>
<summary><b>Does my phone's screen leave my computer?</b></summary>

Only to the agent you chose. Screenshots, recordings and history stay on your computer (30 days by default). Automan sends anonymous usage counts and crash reports, never screens, text or app names; turn them off in **Settings › Privacy** or with `DO_NOT_TRACK=1` ([what is sent](docs/TELEMETRY.md)).

</details>

<details>
<summary><b>Will banking apps notice Automan?</b></summary>

Some refuse to run while USB debugging or an accessibility service is on. Automan's Android app turns its service on only while an agent works; **Take over** to use such an app meanwhile.

</details>

<a id="install-companion-by-hand"></a>
<details>
<summary><b>The phone won't let Automan install its app over USB.</b></summary>

Copy `automan-android.apk` to the phone and open it there. **Show automan-android.apk** on the phone's page opens its folder.

</details>

<details>
<summary><b>Is it safe to give my phone to an agent that runs commands?</b></summary>

It could reach the phone through adb and skip Automan's rules. Run it in a sandbox without access to the phone, or connect it to Automan on another computer over [HTTP](docs/mcp.md#over-http).

</details>

## Build from source

Needs Go 1.27.3 or later (and Xcode's command line tools on a Mac). The mirror needs FFmpeg 9's shared libraries; releases bring their own.

```sh
make check                                                           # build, vet, test
make app                                                             # macOS: Automan.app with FFmpeg, and a .dmg
go tool mygo build -platform windows/amd64 apps/desktop/cmd/automan  # Windows
go tool mygo build -platform linux/amd64 apps/desktop/cmd/automan    # Linux: binary, .deb, .tar.gz
go run ./apps/desktop/cmd/automan --fake                             # the app with two demo phones
```

[docs/WORKING.md](docs/WORKING.md) explains how to work on Automan, [docs/DESIGN.md](docs/DESIGN.md) how it works, [docs/mcp.md](docs/mcp.md) its tools and [docs/RELEASING.md](docs/RELEASING.md) the release pipeline.

```text
apps/desktop/cmd/automan/  app, daemon, MCP server and CLI in one binary
apps/desktop/ui/           the desktop client (MyGo)
apps/android/, apps/ios/   Automan on the phone
internal/                  gateway, drivers, rules and approvals, history, MCP, updates
harness/                   Ask Automan's agent: models, sessions, skills
services/telemetry/        the Worker that receives usage and crash reports
docs/                      design, agent guide, MCP reference
```

## Feedback

Bugs and ideas: [GitHub issues](https://github.com/zero-agentic/automan/issues). **Help › Send Feedback…** in Automan fills in diagnostics.

## License

Apache-2.0
