<p align="center"><img src="assets/icon/automan-macos-1024.png" width="112" alt=""></p>
<h1 align="center">Automan</h1>
<p align="center"><b>Let AI use your iPhone or Android phone, with you in the loop: any agent on macOS, Windows or Linux, or Automan itself, right on the phone.</b></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/releases/latest">Download</a> · <a href="#get-started">Get started</a> · <a href="#faq">FAQ</a> · <a href="https://discord.gg/S27b7SHjng">Discord</a></p>
<p align="center">English · <a href="README.zh-CN.md">简体中文</a> · <a href="docs/readme/README.ja.md">日本語</a> · <a href="docs/readme/README.tr.md">Türkçe</a> · <a href="docs/readme/README.vi.md">Tiếng Việt</a></p>
<p align="center"><img src="assets/readme/demo.gif" width="760" alt="An agent reorders lunch in a food app; Automan holds the Place order tap until Allow is clicked, then the order goes through"><br><sub>A demo phone with made-up data (<code>--fake</code>): the agent's payment waits for Allow.</sub></p>

Automan lets Claude Code, Claude Desktop, Codex, Cursor or any MCP agent operate a real phone while you watch, approve risky steps, take over and review every run. Or let Automan do the task itself, with a model you choose. Approvals are enforced by Automan, not by instructions to the agent.

- **Every platform.** macOS (Apple silicon and Intel), Windows and Linux. Android 10 to 17, and iPhones and iPads on iOS 16 or later.
- **Any agent, one click.** Settings › Agents connects the agents it finds on your computer; others connect by hand or over HTTP.
- **Automan on the phone.** Automan's app on Android and iPhone does tasks with your own model and API key, no computer needed.
- **Locked phone?** Save its PIN once and unlock it from the computer with Touch ID, Windows Hello or your keyring. Agents never see the PIN.
- **Tiny and native.** A 16–22 MB download, drawn on the GPU by [MyGo](https://github.com/egoist/mygo), no Electron.
- **Free and open source** under Apache-2.0. No account.

<table>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-approval.jpg" width="100%" alt="Automan's window holds the agent's Place order tap; the Needs you card asks Pay $12.80? with Deny and Allow"><br><b>You approve what matters.</b> Payments wait for your click, whatever the agent is told. Automan spots them in 10 languages.</td>
<td width="50%" valign="top"><img src="assets/readme/card-modes.jpg" width="100%" alt="The message box's Permission mode menu, and Settings › Safety with Auto as the default mode and the blocked apps"><br><b>You choose how much it may do.</b> Read only, Rules, Auto or Full access, per chat or per agent (<a href="#permission-modes">modes</a>). Banking, wallet and password apps stay hidden in every mode.</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-second-screen.jpg" width="100%" alt="Claude Code works on its own screen in the background while the phone's own screen stays locked"><br><b>Your phone stays yours.</b> On Android 13 and later, agents work on a hidden second screen while the phone stays off and locked.</td>
<td width="50%" valign="top"><img src="assets/readme/card-take-over.jpg" width="100%" alt="You're in control: Claude Code is paused while you edit the note, with Hand back"><br><b>Take over any time.</b> Touch the mirror and the agent pauses until <b>Hand back</b>. <b>Stop all</b>: ⌥⌘. (Ctrl+Alt+. on Windows and Linux).</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-recording.jpg" width="100%" alt="Activity: a finished task's steps beside its screen recording, paused at the allowed payment"><br><b>Every run on the record.</b> Steps, screenshots and a screen recording, exportable as an HTML report. Kept on your computer.</td>
<td width="50%" valign="top"><img src="assets/readme/card-ask-automan.jpg" width="100%" alt="Ask Automan set a 7:00 alarm in Clock: the task, its six steps and Automan's reply"><br><b>Or let Automan do it.</b> Type a task beside the phone and Automan does it with your model, under the same rules (<a href="#ask-automan">Ask Automan</a>).</td>
</tr>
</table>

**Status:** pre-alpha. Claude Code has used real Android phones and iPhones through it end to end, and Automan on the phone has done tasks with a real model on Android and iPhone.

## Get started

### What you need

| | You need |
| --- | --- |
| **Mac** | macOS 13 or later |
| **Windows** | Windows 10 or 11, x64 |
| **Linux** | x86-64 with glibc 2.29 or later (Ubuntu 20.04, Debian 11 or newer) and GTK 3 |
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

Open Automan and choose **Add phone**. Each phone has a **Checkup** (in the ⋯ menu under its mirror) that lists what works and how to fix the rest.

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
3. Let Automan install its app on the phone, Automan: it reads the screen in about 70 ms instead of 2 s and types any language.

On Windows, some phones need their maker's USB driver; on Linux, Android's udev rules (`android-sdk-platform-tools-common` on Debian and Ubuntu). Automan says which.

#### iPhone

**Add phone › iPhone** walks you through it: plug the iPhone in, tap **Trust**, turn on Developer Mode, and Automan mounts Apple's developer disk image. On Windows, install Apple Devices first; on Linux, `usbmuxd`.

| iOS | What it takes |
| --- | --- |
| 27 and later | Nothing on the phone |
| 17.4 to 26 | **Install Automan on the iPhone**, once, from a Mac with Xcode (a free Apple ID needs it again every 7 days; Automan reminds you) |
| 16 to 17.3 | WebDriverAgent over USB, set up with Xcode |

The disk image comes with Xcode; without it, Automan offers to download it from a third-party mirror. From iOS 17.4, iPhones and iPads also work over Wi-Fi once set up (**Settings › Phones › Use iPhones and iPads over Wi-Fi**).

### 3. Add Automan to your agent

**Settings › Agents › Connect** adds Automan to Claude Code, Claude Desktop, Codex, Cursor, VS Code, Copilot CLI, Windsurf or Gemini CLI, and installs its agent guide, [SKILL.md](docs/SKILL.md).

<p align="center"><img src="assets/readme/agents.png" width="620" alt="Settings › Agents › Connect an agent: Claude Code connected; Claude Desktop, Codex, Cursor and VS Code with Connect"></p>

Other agents: **Add an agent by hand** shows the command for your copy of Automan. With the Linux packages:

```json
{ "mcpServers": { "automan": { "command": "automanctl", "args": ["mcp"] } } }
```

On a Mac the command is `/Applications/Automan.app/Contents/MacOS/Automan mcp`. Agents on another computer or in a container connect over [HTTP](docs/mcp.md#over-http).

### 4. Try it

Ask your agent: "Open Messages on my phone and tell Sam I'm running late." The first time an agent connects, Automan asks whether to allow it and which apps it may use.

No phone at hand? Start a virtual one in **Add phone › Virtual phone**, or quit Automan and start it with two demo phones: `/Applications/Automan.app/Contents/MacOS/Automan --fake` (Mac), `automanctl --fake` (Linux), `& "$env:LOCALAPPDATA\Programs\Automan\Automan.exe" --fake` (Windows).

## Using Automan

### Permission modes

| Mode | What asks you first |
| --- | --- |
| **Read only** | Agents only look, open apps and search; anything that would ask is refused |
| **Rules** | Payments, installs, phone settings, copying files to the phone, and your ask rules in Settings › Safety (sends, deletions, calls…) |
| **Auto** (default) | Payments, installs, phone settings and copying files to the phone |
| **Full access** | Nothing |

Set it per chat with **Permission mode** in the message box, per agent in **Settings › Agents**, and the default in **Settings › Safety › Default mode**. In every mode, blocked apps (banking, wallet, password managers and any you add) stay hidden, password and one-time-code fields stay closed, and only you can change a mode.

### Ask Automan

No agent of your own? Add a provider and its API key in **Settings › Providers** (DeepSeek, Qwen, Kimi, Zhipu GLM, Anthropic, OpenAI, Gemini, OpenRouter, Ollama, LM Studio and more), pick the model in **Settings › Agents**, then type a task in the box beside the phone. Automan works as its own agent under your mode, approvals and blocked apps, and stops at 100 steps, 20 minutes or US$2 unless you change the limits.

- **Message it** while it works, and **Continue** a task that ended.
- **Memory:** after a task it may suggest a note; it keeps it only when you choose **Remember**.
- **Skills:** notes about an app or a way of working, in **Settings › Agents › Skills**.
- **Scheduled tasks:** run a task at set times, or only tell you when a condition holds (on the computer and on Android).
- **From your agent or a script:** `phone_task_run` hands Automan a whole task; `automanctl task run "Set an alarm for 7:00"` does it from a shell ([details](docs/mcp.md#from-a-shell-automanctl-task)).

### Tasks on many phones

**All phones** is a live wall: select phones and put them in groups and tags. Beside it, **Automan** works with your files and your phones: drop in a spreadsheet and it turns it into a dataset, and it proposes a task for the phones you selected, which runs once you click **Start** on its card. It asks before it overwrites a file or deletes data, showing the change. **Send task** in **Tasks** gives many phones a task yourself: **Every phone**, **By data** (one row of a table each, from **Datasets**, a pasted table or a CSV, TSV, JSON or xlsx file) or **Planner** (Automan splits the work and you confirm the plan). Tasks can bring back typed results and write them back to the dataset. A phone in several tasks takes their rows in turn. **Needs you** gathers what every phone waits on, with matching approvals merged. Templates run on a schedule on chosen phones or a group.

### Phones away from home

With [Tailscale](https://tailscale.com) on the computer and an Android phone, Automan reaches the phone on mobile data or another Wi-Fi: set it up once at home with **Settings › Phones › Use away from home › Turn on…**, or **Add phone › Android › Phone not on this network? Use Tailscale**.

<a id="automan-on-the-phone"></a>

### Automan on the phone

Automan's app does tasks on the phone itself, with your model and API key, and asks you before risky steps there too.

- **Android:** install it from the phone's page in Automan, or open [`automan-android.apk`](https://github.com/zero-agentic/automan/releases/latest/download/automan-android.apk) on the phone. It works on a hidden background screen while you use the phone (Android 13 and later), answers questions about the screen from a floating button or the power button, and runs scheduled tasks.
- **iPhone:** **Install Automan on the iPhone** from a Mac with Xcode. A paid developer account gives it its own VPN; with a free Apple ID it uses [LocalDevVPN](https://apps.apple.com/app/localdevvpn/id6755608044).

### Updates

Automan checks for new versions and shows **What's new**. With **Settings › Advanced › Update automatically** (on by default) it installs them once no agent is working, and updates its app on your Android phones too. `automanctl update` updates from a terminal while Automan is not running.

## FAQ

<details>
<summary><b>Can an agent approve its own risky step?</b></summary>

No. Approvals happen in Automan, between the agent and the phone: the agent gets `approval_pending` and nothing happens until you click **Allow**. No answer within 60 seconds means no.

</details>

<details>
<summary><b>What can't agents see?</b></summary>

Blocked apps (banking, wallet and password managers by default; add more in **Settings › Safety**): no screens, no notifications. When a task needs a banking app, Automan asks, and you can allow it for that task only. One-time codes are masked, and agents can't type into password fields unless you allow it for test accounts. Automan never types the phone's passcode.

</details>

<details>
<summary><b>Does my phone's screen leave my computer?</b></summary>

Only to the agent you chose, as with any tool you give it. Screenshots, recordings and history stay on your computer (30 days by default, **Settings › Privacy**). Automan sends anonymous usage counts and crash reports, never screens, text or app names; turn them off in **Settings › Privacy** or with `DO_NOT_TRACK=1` ([what is sent](docs/TELEMETRY.md)).

</details>

<details>
<summary><b>Will banking apps notice Automan?</b></summary>

Some banking apps refuse to run while USB debugging is on, or while an accessibility service is on. Automan's Android app turns its service on only while an agent works; to use such an app meanwhile, **Take over** first.

</details>

<a id="install-companion-by-hand"></a>
<details>
<summary><b>The phone won't let Automan install its app over USB.</b></summary>

Install `automan-android.apk` yourself: it is inside `Automan.app/Contents/Resources/` on a Mac, next to `Automan.exe` on Windows, and next to `automan` on Linux; **Show automan-android.apk** on the phone's page opens its folder. Copy it to the phone and open it there.

</details>

<details>
<summary><b>Is it safe to give my phone to an agent that runs commands?</b></summary>

Such an agent could reach the phone without Automan, through adb, and skip its rules. Run it in a sandbox without access to the phone, or connect it to Automan on another computer over [HTTP](docs/mcp.md#over-http).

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

## Community

Questions and ideas on [Discord](https://discord.gg/S27b7SHjng); bugs as GitHub issues (**Help › Send Feedback…** in Automan fills in diagnostics).

## License

Apache-2.0
