<p align="center"><img src="assets/icon/automan-macos-1024.png" width="112" alt=""></p>
<h1 align="center">Automan</h1>
<p align="center"><b>Let AI use your iPhone or Android phone, with you in the loop: any agent from macOS, Windows or Linux, or Automan itself, right on the phone.</b></p>
<p align="center"><a href="https://github.com/zero-agentic/automan/releases/latest">Download</a> · <a href="#get-started">Get started</a> · <a href="#faq">FAQ</a> · <a href="https://discord.gg/S27b7SHjng">Discord</a></p>
<p align="center">English · <a href="README.zh-CN.md">简体中文</a> · <a href="README.ja.md">日本語</a> · <a href="README.tr.md">Türkçe</a> · <a href="README.vi.md">Tiếng Việt</a></p>
<p align="center"><img src="assets/readme/demo.gif" width="760" alt="Claude Code types a reply in Messages; Automan holds the Send tap until it is allowed, then the text goes out"><br><sub>A real Claude Code run on an Android 16 emulator. Automan asks before payments by default; this run also asks before messages.</sub></p>

Automan lets any agent (Claude Code, Claude Desktop, Codex, Cursor or a script) operate a real iPhone or Android phone over MCP, while you watch on your computer, approve risky steps, take over and review what happened. Automan can also do tasks by itself, with an AI model you choose: from your computer, or in Automan's app right on the phone, with no computer at all. Whoever does the task, approvals are enforced by Automan's gateway, not by instructions to the agent.

- **Every platform.** One app for macOS (Apple silicon and Intel), Windows and Linux. It drives Android phones (Android 10 to 17) and iPhones on iOS 16 or later: nothing to install on iOS 27 and later, and Automan on the iPhone, Automan's app, installed once from a Mac with Xcode on iOS 17.4 to 26, which you can also choose on iOS 27 (tried there, on a phone below it and on Simulators). iOS 16 to 17.3 use WebDriverAgent over USB with Xcode for setup ([details](#phones)).
- **Tiny and native.** The window is drawn by [MyGo](https://github.com/egoist/mygo) on the GPU, with no Electron and no webview: a 16–22 MB download that idles at about 70 MB of memory and 0% CPU on a Mac.
- **Any agent, one click.** Settings › Agents connects Claude Code, Claude Desktop, Codex, Cursor and more, and any agent that can use MCP servers works, on the same computer or over HTTP.
- **Automan on the phone, no computer needed.** Automan's app on Android and iPhone does tasks by itself with a model you choose, from DeepSeek, Qwen, Kimi and GLM to Claude, GPT, Gemini and local models in Ollama or LM Studio. Type or speak a task, or share something to it; on Android, ask about what the screen shows from a floating button or the power button, and let it work on a hidden background screen while you keep using the phone ([how](#automan-on-the-phone)).
- **Scheduled tasks and memory.** Automan can run a task at set times or tell you when a condition holds, on the computer and on Android. After a task it may suggest a note to remember, such as a preference you told it, and keeps it only if you say yes ([more](#ask-automan)).
- **Locked phone? Unlock it from your computer.** Save the phone's PIN in Automan once, then confirm each unlock with Touch ID, Windows Hello or your keyring's password, or confirm once to let Automan unlock it for agents' tasks for up to 24 hours. Agents never see the PIN.
- **Free and open source** under the Apache-2.0 license, with no account to create.

<table>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-approval.jpg" width="100%" alt="You decide what waits: Automan's window holds an agent's Send tap until you click Allow"><br><b>You approve the risky steps.</b> Payments, trades and transfers wait for your click; in Settings › Safety you can have sends, orders, deletions, calls, installs, links that leave the app and settings changes wait too, or every step. Automan spots these buttons in 10 languages. The rules run in Automan's gateway, so an agent can't approve itself, even when text on the screen tries to talk it into it.</td>
<td width="50%" valign="top"><img src="assets/readme/card-off-limits.jpg" width="100%" alt="Off-limits by default: Settings › Safety with when agents ask you, and the blocked apps"><br><b>Off-limits by default.</b> Banking, wallet and password-manager apps are invisible to agents, and agents can't type into password or one-time-code fields. When an agent needs a banking or wallet app for a task, it asks, and you can allow that app for that task only. Every new agent needs your approval and gets only the scope you give it.</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-second-screen.jpg" width="100%" alt="A hidden second screen for the agent: the agent's screen beside the phone's own home screen"><br><b>Your phone stays yours.</b> On Android 13 and later, agents work on a hidden second screen, so the phone's own screen stays yours, or off and locked. On older Android phones and on iPhones they use the main screen.</td>
<td width="50%" valign="top"><img src="assets/readme/card-take-over.jpg" width="100%" alt="Take over any time: Claude Code is paused while you are in control, until you hand back"><br><b>Take over any time.</b> Click the mirror and the agent pauses until you hand back; on Android, touching the phone yourself pauses it too. Stop all is ⌥⌘. (Ctrl+Alt+. on Windows and Linux) from anywhere.</td>
</tr>
<tr>
<td width="50%" valign="top"><img src="assets/readme/card-recording.jpg" width="100%" alt="Every run, on the record: a finished task's steps beside its screen recording"><br><b>Every run is on the record.</b> Each step in plain words, screenshots and a screen recording with a mark per step, exportable as an HTML report. It all stays on your computer.</td>
<td width="50%" valign="top"><img src="assets/readme/card-iphone.jpg" width="100%" alt="On iPhone too: Automan holds a Delete tap in Photos until you click Allow"><br><b>iPhones too.</b> The same gateway, approvals and records work on iOS 16 and later (<a href="#phones">what works</a>). Shown here on the iOS Simulator, with deletions set to ask.</td>
</tr>
</table>

**Status:** pre-alpha. Claude Code has used real phones through it end to end (an Android phone over USB, an iPhone on iOS 27, and an iPhone XS Max on iOS 18.7.11 through Automan Helper, the app Automan on the iPhone replaces), and agents can connect over stdio or HTTP. Automan on the phone has done tasks with a real model on a Mi 10 Pro (Android 17) and an iPhone 13 mini (iOS 27.0.1). Unlocking from the computer, background work on Android, recordings, export, Wi-Fi pairing and the phone's files are built; some of it still waits for a person to try it. See [docs/ACCEPTANCE.md](docs/ACCEPTANCE.md) for what works today and how to try it.

## Get started

Install Automan, connect your phone and add Automan to your agent. Then ask the agent to do something on the phone, and watch it work in Automan's window.

### What you need

| | You need |
| --- | --- |
| **Mac** | macOS 13 or later, with Apple silicon or Intel |
| **Windows** | Windows 10 or 11, 64-bit (x64) |
| **Linux** | A 64-bit PC (x86-64) with Ubuntu 20.04, Debian 11 or a newer system (glibc 2.29 or later), and GTK 3 |
| **Android phone** | Android 10 to 17 and a USB cable. Automan brings its own adb; on Windows some phones need a USB driver, and on Linux USB access ([below](#usb-on-windows-and-linux)) |
| **iPhone or iPad** | iOS 16 or later and a USB cable. From iOS 17.4, Wi-Fi also works after setup ([below](#iphones-and-ipads-over-wi-fi)). Automan mounts Apple's developer disk image, which comes with Xcode or can be downloaded from a third-party mirror when you ask ([below](#iphone)). iOS 17.4 to 26 use [Automan on the iPhone](#iphones-on-ios-174-to-26). iOS 16 to 17.3 use [WebDriverAgent over USB](#iphones-on-ios-16-to-173). |
| **Simulators and emulators** | Optional, in place of a phone or next to one: an iOS Simulator on a Mac with Xcode, or an Android emulator from Android Studio. You create them there; Automan starts them ([below](#phones)) |
| **Agent** | Any agent that can use MCP servers, such as Claude Code, Claude Desktop, Codex or Cursor |

### 1. Download and install Automan

Get Automan from [the latest release](https://github.com/zero-agentic/automan/releases/latest):

- **Mac:** download `automan-<version>-arm64.dmg` for a Mac with Apple silicon (M1 or later) or `automan-<version>-amd64.dmg` for an Intel Mac. Open it and drag Automan to Applications.
- **Windows:** download `automan-setup-<version>-amd64.exe` and run it. It installs Automan for your account, without administrator rights. The installer is not signed yet, so SmartScreen may say that Windows protected your PC: choose **More info**, then **Run anyway**. To use Automan without installing it, unzip `automan-<version>-windows-amd64.zip` and open `Automan.exe`.
- **Linux:** on Debian and Ubuntu, download `automan_<version>_amd64.deb` and install it with `sudo apt install ./automan_<version>_amd64.deb`. On other systems, unpack `automan-<version>-linux-amd64.tar.gz` into a folder of its own and run `automan` in it.

Automan looks for new versions by itself and, on a Mac, with the Windows installer and unpacked from the Linux `.tar.gz`, installs them too ([Updates](#updates)).

### 2. Connect your phone

Open Automan and choose **Add phone**. A phone that is ready shows up in Automan's window; when something is missing, the phone's page in Automan says what.

#### Android

**Add phone › Android** shows these steps for your phone's brand, with its own menu names and extra switches: Xiaomi, OPPO, vivo, HONOR, HUAWEI, Samsung and Pixel, and general steps for the rest.

1. On the phone, turn on USB debugging: in Settings › About phone, tap **Build number** 7 times, then turn on **USB debugging** in Settings › System › Developer options. Some brands name these menus a little differently.
2. Plug the phone into the computer. When the phone asks whether to allow USB debugging, tap **Allow**. On Android 11 and later you can pair it over Wi-Fi instead, from **Add phone** ([when it fails](#when-pairing-over-wi-fi-fails)). Android 10 has no Wireless debugging: once it is plugged in, **Use Wi-Fi instead…** moves it to Wi-Fi ([below](#phones)).
3. Automan offers to install its app for the phone, Automan on the phone (it shows there as Automan), which makes reading the screen many times faster and lets Automan type in any language. The phone may ask you to allow the install once.

Each phone has a **Checkup**, in the ··· menu under its mirror, that lists what works and how to fix what doesn't, such as a Xiaomi's USB debugging (Security settings) switch.

Over Wi-Fi, Automan makes sure the phone that answers is yours: it leaves a mark on each phone it sets up, which only the phone's debugging connection can read, and checks it whenever adb connects the phone, so another device on the network can't answer in its place. A phone connected over Wireless debugging that Automan hasn't used, by another tool for example, shows as found on Wi-Fi, and Automan leaves it alone until you choose **Use**. If a phone's page says **This may not be …** after you reset the phone or set it up again yourself, choose **Trust this phone…** there, or plug it in once.

Taking the phone out? With Tailscale, Automan reaches it away from home too ([how](#phones-away-from-home)).

<table>
<tr>
<td width="50%" valign="top"><img src="assets/readme/add-android.png" width="100%" alt="Add phone › Android with a Xiaomi picked: where to turn on Developer options, and the three USB debugging switches"><br><sub><b>Add phone › Android</b>, with a Xiaomi picked.</sub></td>
<td width="50%" valign="top"><img src="assets/readme/checkup.png" width="100%" alt="A Redmi's checkup: adb, the connection and debugging pass; Automan on the phone and tapping need fixing, with the steps"><br><sub>A Redmi's <b>Checkup</b>, with two things to fix.</sub></td>
</tr>
</table>

#### Android tools

Automan brings its own adb, the tool it reaches Android phones with, built from Android's source, so nothing else needs installing. When the computer has Android's platform tools already, from Android Studio, Homebrew or the system's packages, Automan uses those, and shares their adb server with Android Studio and other tools. When Automan quits, it stops the adb it brought, unless another app such as Android Studio is using it; Settings › Advanced › **Stop adb when Automan quits** turns that off. An adb you installed keeps running.

#### USB on Windows and Linux

- **Windows:** the phone's USB debugging needs a driver. Windows installs one by itself for many phones; when it has none, Automan lists the phone as needing setup and says which driver to install: the [Google USB Driver](https://developer.android.com/studio/run/win-usb) for Pixels, [Samsung's](https://developer.samsung.com/android-usb-driver) for Samsung phones, the [phone maker's](https://developer.android.com/studio/run/oem-usb) for others. Unplug the phone and plug it in again afterwards.
- **Linux:** the computer must let Automan open the phone's USB device, which takes udev rules for Android phones: `sudo apt install android-sdk-platform-tools-common` on Debian and Ubuntu, `android-udev` on Arch, `android-tools` on Fedora. You may also need to be in the `plugdev` group. Then plug the phone in again. Automan says so when they are missing.

#### When pairing over Wi-Fi fails

When a phone works on the cable but **Pair over Wi-Fi** does not finish, the pairing page says within half a minute what Automan sees:

- **The phone hasn't shown up on the network yet:** check that Wireless debugging is on and that the phone is on the same Wi-Fi as the computer. Guest Wi-Fi, routers with AP (client) isolation and many office networks keep devices from finding each other. There, choose **Pair with a code instead**: on the phone, tap **Pair device with pairing code** and enter the IP address and port and the six-digit code it shows, which change each time that dialog opens. Automan then needs no search to pair; if it still cannot find the phone afterwards, it asks for the IP address and port at the top of Wireless debugging (not the pairing dialog's) and connects there. If it cannot reach the phone at those addresses either, the network keeps its devices apart: use a Wi-Fi where they can reach each other, such as your home network rather than its guest network, or the cable.
- **Automan isn't allowed to look for phones on this network:** on a Mac, Automan needs Local Network access, and macOS gives no error without it: the search just finds nothing. Choose **Open Local Network settings**, turn on Automan under System Settings › Privacy & Security › Local Network and try again (if macOS asks whether Automan may find devices on your local network, click **Allow**). On a Mac, a phone's **Checkup** shows this too, under **Local network**. On Windows and Linux, a firewall can block the search the same way: let Automan use the local network, or pair with a code.
- **Automan can't look for phones on this network:** check that the computer is connected to Wi-Fi or Ethernet.
- **The phone showed up, but pairing hasn't finished:** if the phone shows an error or went back to Wireless debugging, scan the code again, or pair with a code.

When pairing stops with an error, the page says what adb reported:

- **The phone ended the pairing before it finished** (QR code): the phone left its scanning screen, changed Wi-Fi, or something between it and the computer cut the connection; adb cannot tell which. Keep the phone on the scanning screen and try again, or choose **Pair with a code instead** next to the message.
- **The phone didn't accept the pairing** (pairing code): a wrong code, or a port that is not the pairing dialog's. The address at the top of Wireless debugging is for connecting, not pairing, and adb answers the same way for both mistakes.
- **Nothing at that address is waiting to pair** or **The phone stopped waiting to pair:** the pairing dialog or the scanning screen closed, or the port is wrong. Open it again and use what it shows now.
- **Couldn't reach the phone at that address** or **Automan couldn't connect to it:** the network keeps the computer and the phone apart, as above; a VPN or firewall on the computer can too.
- **The adb server running on this computer is too old:** another program started an adb older than platform-tools 30. Quit it, or update it, and Automan starts its own.

Automan writes adb's own words to its log, which **Help › Send Feedback…** attaches with the diagnostics.

Pairing over Wi-Fi needs Android 11 or later; an Android 10 phone moves to Wi-Fi from the cable instead (**Use Wi-Fi instead…**, [below](#phones)). Up to Android 16, Wireless debugging turns itself off when the phone leaves the Wi-Fi network, even for another access point of it, or restarts: turn it on again, or pair again from **Add phone**.

#### iPhone

Automan prepares an iPhone itself; **Add phone › iPhone** walks you through it.

1. Plug the iPhone into the computer, unlock it, tap **Trust** and enter its passcode. On Windows, install Apple Devices from the Microsoft Store (or iTunes) first; on Linux, the `usbmuxd` package. Add phone says when they are missing.
2. On the iPhone, turn on **Developer Mode** in Settings › Privacy & Security: Automan makes the switch appear there. The iPhone restarts; unlock it, tap **Turn On** and enter the passcode.
3. Automan mounts Apple's developer disk image on the iPhone and lists it as ready. An iPhone on iOS 27 keeps the image when it restarts; below iOS 27 Automan mounts it again after each restart, once you unlock the iPhone.

The developer disk image comes with [Xcode](https://apps.apple.com/app/xcode/id497799835), Apple's free app for developers, and Automan does not ship it. On a Mac, install Xcode once and open it: Automan uses the image it installs, and Xcode never has to run again. An iPhone on iOS 27 or later needs the image of Xcode 27 or later: Apple's signing server no longer signs older ones, and Add phone then says which image Automan used and how to get a newer one. On Windows and Linux, copy `/Library/Developer/DeveloperDiskImages/iOS_DDI` from such a Mac into Automan's folder ([where](docs/notes/ios.md#preparing-a-phone-without-xcode)). Without either, or when Apple refuses the image Automan found (Xcode's, or one copied into Automan's folder), Add phone offers to download the image from a third-party mirror, github.com/doronz88/DeveloperDiskImage (Xcode 27.0 beta 4, 32 MB, kept by the author of pymobiledevice3, not by Apple), only when you click Download; Automan checks every file against the checksum it expects, and from then on uses it instead of an image Apple refused. On iOS 27 and later, no app gets installed on the iPhone.

Checked on the iPhone 13 mini (iOS 27.0.1): Automan mounting Xcode's image itself (in about 1.5 s, after the image had been taken off), keeping the image already on the phone, and that the iPhone keeps the image when it restarts. Not yet tried on a phone: the downloaded image, the Developer Mode switch, iPhones below iOS 27, and pairing an iPhone on Windows. Contributors have used an iPhone and an iPad on iOS 27.2 on Linux (Arch Linux), and an iPhone on iOS 27.2 on Windows 11, on the cable and over Wi-Fi, with the image already on them.

#### iPhones and iPads over Wi-Fi

Automan also uses an iPhone or iPad over Wi-Fi while it is on the same Wi-Fi as the computer, and the computer lists it there, which it does once Wi-Fi connections are on for the phone. Automan turns them on when you plug the phone in and it trusts the computer: it is the same setting as Finder's **Show this iPhone when on Wi-Fi**, so a phone already set up that way stays as it is. It is on by default; **Settings › Phones › Use iPhones and iPads over Wi-Fi** turns it off, which leaves the phones' setting alone. If a phone doesn't show up on Wi-Fi when you unplug it, its **Checkup** says where it stands under **Wi-Fi**: whether its Wi-Fi connection is on and whether Automan turned it on, why Automan couldn't, and whether this computer sees the phone on Wi-Fi.

- An iPhone or iPad Automan has used keeps working when you unplug it, as the same phone with its settings: Automan moves it to Wi-Fi by itself, and back to the cable when you plug it in, and an agent's task goes on; its calls wait a few seconds meanwhile.
- One Automan has not used, such as a family member's iPad paired with this computer, shows as **Found on Wi-Fi**. Automan reads its name, model and iOS version and does nothing else, and agents don't see it, until you choose **Use**, which sets it up over Wi-Fi, or **Ignore**, which keeps it off the list until you plug it in.
- A locked iPhone or iPad on Wi-Fi shows as **Locked on Wi-Fi**, and Automan connects to it once you unlock it: while it sleeps it drops off the network every minute or so, and connecting to it then lights its screen.
- Setting one up over Wi-Fi: trusting the computer needs the cable, and so does making the Developer Mode switch appear while it is hidden (on a phone used with Xcode it shows already). Turning Developer Mode on happens on the phone, and Automan mounts the developer disk image over Wi-Fi too, in about 9 s instead of 1.5 s. **Add phone › iPhone** says which step needs the cable.
- Over Wi-Fi, Automan talks only to the phone it paired with: it checks the certificate the phone got when it first trusted this computer, so another device on the network can't answer in its place. Below iOS 27, the connection to WebDriverAgent in Automan on the iPhone isn't encrypted, so there it is only as safe as the Wi-Fi.

Over Wi-Fi each step is slower than on the cable, screenshots most of all. Measured on an iPad Pro 11-inch (3rd generation, iPadOS 27.0.1), Wi-Fi against the cable: a swipe shows on screen after 80 to 210 ms (60 to 90 ms), the home screen reads in 0.6 to 2.6 s (0.5 to 0.6 s), a screenshot takes 5 s (1 s), and 0.2 % of the video's packets were lost (none). Unplugging moved a running task to Wi-Fi in about 5 s, and plugging in moved it back in 2 to 6 s ([details](docs/notes/ios.md#wi-fi)).

On a Mac, the system's device service, usbmuxd, can lose an iPhone on Wi-Fi after its connection broke once (its Wi-Fi turned off and on, say), and not look for it again for up to about an hour; Finder loses it too. Automan notices when a phone you use is on the network but no longer listed, shows it as **Lost on Wi-Fi**, and offers **Restart device service…** on its page: after you confirm, macOS asks for an administrator's password, and every iPhone and iPad, also on a cable, disconnects for a second or two. `sudo killall usbmuxd` in Terminal does the same. Only someone at the computer can do it, so when an agent's task waits for such a phone, Automan puts the restart in **Needs you** and sends a notification, and tells the agent not to wait for it when nobody is there. Right after you unplug a phone it says so within about 10 seconds; it waits a minute otherwise, as a phone that wakes comes back by itself. A phone you unplug that this computer doesn't see on Wi-Fi at all shows as **Not seen on Wi-Fi**, with what may hide it: it's asleep, on another network or one that keeps devices apart (guest networks, some routers), a VPN, or Automan not allowed on the local network. If this Mac is on the iPhone's own Personal Hotspot, usbmuxd doesn't reach that iPhone over the network, and restarting it doesn't help, so Automan connects to the iPhone over the hotspot by itself. Only if the iPhone doesn't answer there either does Automan show it as **Lost on its hotspot**, without the restart, and say to plug it in with a cable or to connect the Mac and the iPhone to the same other Wi-Fi network.

To skip the password, turn on **Restart device service without a password** in **Settings › Phones** (it shows on a Mac while Automan uses iPhones over Wi-Fi). Automan asks for the administrator password once, to add a rule, `/etc/sudoers.d/automan-usbmuxd`, that lets your account run exactly `/usr/bin/killall usbmuxd` as root without a password and nothing else; it checks the rule with `visudo` before putting it in place. From then on **Restart device service…** asks for no password, and when usbmuxd loses a phone an agent's task uses, Automan restarts it by itself: at most once every 5 minutes, not while a phone is in the middle of an action, and it tells the agent it did. If a restart doesn't bring the phone back, Automan doesn't restart the service by itself for that phone again until usbmuxd lists it once more, and tells the agent that only a person can help; **Restart device service…** still works. Turning the switch off removes the rule, asking for the password once more.

On Linux and Windows, the system's device service does not list iPhones and iPads on Wi-Fi by itself: on Linux (the `usbmuxd` package) it lists them only on the cable, and on Windows (Apple Devices or iTunes) only while they are on the cable too. So there Automan runs a small device service of its own in front of the system's, while it uses phones over Wi-Fi: it finds the phones paired with this computer on the network and connects to them directly, and passes everything about phones on a cable to the system's. All of Automan's connections to iPhones and iPads go through it then, on the cable too. There is nothing to install or set up for it beyond the system's own (`usbmuxd` on Linux, Apple Devices on Windows). If you run a device service that lists phones on Wi-Fi itself, such as netmuxd, and start Automan with `USBMUXD_SOCKET_ADDRESS` pointing at it (`unix:///path/to/socket` or `tcp://127.0.0.1:port`), Automan uses that one instead and runs none of its own.

While Automan opens a phone, or moves it between the cable and Wi-Fi, it shows **Connecting** or **Moving to Wi-Fi** rather than offline. Over Wi-Fi Automan reads text from the live picture rather than from screenshots, which take about 5 s there. An iPhone or iPad without a passcode never reads as locked, so after it has dropped off the network to sleep, Automan connects to it only once it has been back for 30 seconds.

#### iPhones on iOS 17.4 to 26

On iOS 17.4 to 26, an iPhone takes taps and typing from a computer through an app on the phone that hosts WebDriverAgent: Automan on the iPhone, Automan's own app, which you install once from a Mac with Xcode, signed with your Apple ID: plug the iPhone in and click **Install Automan on the iPhone** on its page in Automan (or in Add phone › Try an older iPhone), or run `/Applications/Automan.app/Contents/MacOS/Automan helper install` in Terminal. Either builds it, signs it and installs it, and Automan's window shows each step and asks you to unlock the phone when Xcode waits for it ([how](docs/notes/ios.md#installing-automan-on-the-iphone)). While Automan on the computer uses the phone, the app says so on the iPhone. Automan Helper keeps working, and Automan still installs it when Automan on the iPhone can't be built (`/Applications/Automan.app/Contents/MacOS/Automan helper install --helper-only` asks for it). With a free Apple ID it has to be installed again every 7 days: two days before, the phone's page and its checkup remind you, with **Install again**, and once it has run out the phone shows as needing setup and says why ([how to install it again](docs/notes/ios.md#when-the-signature-of-automan-on-the-iphone-runs-out)). Automan Helper has been tried on an iPhone XS Max on iOS 18.7.11, on Windows, over its cable and Wi-Fi; Automan on the iPhone in its place has been installed over Automan Helper on an iPhone 13 mini on iOS 27.0.1, where the computer started and stopped its testing service; not yet on iOS 17.4 to 26. Without it, Automan can only show and read the screen (on a Mac) and open apps: no taps, swipes or typing.

#### iPhones on iOS 16 to 17.3

Connect over USB. On iOS 16, open **Add phone › iPhone** on a Mac with Xcode and click **Install Automan on the iPhone**. Automan builds, signs and installs Automan Helper with your Apple development team. On iOS 17.0 to 17.3, set `USE_IP=127.0.0.1` in the Xcode test scheme before starting the signed WebDriverAgentRunner test. Without this setting, WebDriverAgent can expose control and screen ports to others on the same Wi-Fi. Keep the test running while using Automan, then stop it in Xcode. This iOS 17.0 to 17.3 path has not yet been tried on a phone. [Setup and how to verify it](docs/notes/ios.md#iphones-on-ios-16-to-173).

### 3. Add Automan to your agent

In Automan, open **Settings › Agents** and click **Connect** next to your agent. Automan finds Claude Code, Claude Desktop, Codex, Cursor, VS Code, Copilot CLI, Windsurf (Devin Desktop) and Gemini CLI on your computer and adds itself to the agent's MCP servers, by the app's own path: with the agent's own command where it has one, such as `claude mcp add`, or in its settings file, which Automan copies first and changes only in Automan's entry. It also installs Automan's agent guide, [SKILL.md](docs/SKILL.md), where the agent reads skills, and keeps it current: when Automan updates, it rewrites the guide it installed to the new version's. Until an agent is connected, a card in Automan's sidebar offers to do it, or says where to get one.

<p align="center"><img src="assets/readme/agents.png" width="620" alt="Settings › Agents › Connect an agent: Claude Code connected; Claude Desktop, Codex, Cursor and VS Code with Connect buttons"></p>

- **Claude Desktop:** Connect opens Automan's extension in Claude Desktop; click **Install** there. Double-clicking `automan-<version>.mcpb` from the [release page](https://github.com/zero-agentic/automan/releases/latest) does the same. On Windows, when Claude Desktop isn't set to open these files, as with its Microsoft Store version, Connect shows `Automan.mcpb` in File Explorer instead, for you to drag into Claude Desktop's **Settings › Extensions**.
- **Other agents:** **Settings › Agents › Add an agent by hand** shows the command for your copy of Automan, with buttons that copy it. Add an MCP server (stdio) that runs it. In a JSON config, with a Linux package:

  ```json
  { "mcpServers": { "automan": { "command": "automanctl", "args": ["mcp"] } } }
  ```

  Claude Code in a terminal: `claude mcp add --scope user automan -- automanctl mcp`. Most agents read the guide from `~/.agents/skills/automan/SKILL.md`, Claude Code from `~/.claude/skills/automan/SKILL.md`.

The Linux packages install the command `automanctl`; on a Mac it is `/Applications/Automan.app/Contents/MacOS/Automan`, which takes the same commands. An agent on another computer or in a container can connect over HTTP instead ([how](docs/mcp.md#over-http)). [docs/mcp.md](docs/mcp.md#connecting-an-agent) says what Connect changes for each agent.

### 4. Try it

Ask the agent to do something on your phone, for example "Open Messages on my phone and tell Sam I'm running late." The first time an agent connects, Automan asks whether to allow it and what it may do. Payments wait for your click in Automan's window; in Settings › Safety you can have sends, deletions and more wait too.

No phone at hand? Start an iOS Simulator or an Android emulator in **Add phone › Virtual phone** ([below](#phones)). Or quit Automan and start it with two scripted demo phones (a payment to approve, a blocked banking app, a password field): `/Applications/Automan.app/Contents/MacOS/Automan --fake` on a Mac, `automanctl --fake` on Linux, or `& "$env:LOCALAPPDATA\Programs\Automan\Automan.exe" --fake` in PowerShell on Windows.

## Using Automan

### Phones

- **Android:** connected over USB or Wi-Fi ([above](#android)). Automan works over adb and a bundled scrcpy server. Automan on the phone, Automan's Android app, which ships with Automan, reads the screen in about 70 ms instead of 2 s and types any language without the clipboard: the phone's page offers to install it (the phone may ask you to allow it once). Its accessibility service is on only while an agent works on the phone, as banking apps refuse to run next to one ([why](#faq)). On Android 13 and later, agents work on a background display, so the phone's own screen can stay off and locked. Text that an app draws without describing it to the accessibility tree, as in mini-programs and other web pages inside super-apps, games and maps, is read from the screen's pixels (OCR) on macOS and Windows, so agents can read it and tap it. Automan reads a blocked app this way only once you allow it for the task, never a locked phone, and keeps no picture.
- **Wi-Fi on Android 10:** Android 10 has no Wireless debugging. Plug the phone in and choose **Use Wi-Fi instead…** in the ⋯ menu under its picture (or in Settings › Phones): Automan has the phone's adb listen on the network (`adb tcpip`, port 5555), connects to it at its Wi-Fi address and says when you can unplug it. It connects again by itself when the phone is back on the network, also at a new address. While it is on, any computer on the same network can try to connect to the phone: if the phone asks **Allow USB debugging?** when you are not connecting it yourself, tap **Cancel**, and use it only on Wi-Fi you trust. It lasts until the phone restarts; then plug it in once and choose **Use Wi-Fi again**. **Stop the Wi-Fi connection** in the same menu turns it off ([details](docs/away-from-home.md#wi-fi-without-wireless-debugging)).
- **iPhone:** connected over USB or Wi-Fi ([above](#iphones-and-ipads-over-wi-fi)) and prepared by Automan ([above](#iphone)); iPads work the same way. What Automan can do depends on the iOS version and on how Automan connects, which you can choose for each iPhone in Settings › Phones (Automatic picks by version, as below):

  | iOS | How | What works | Tested on |
  | --- | --- | --- | --- |
  | 27 and later | Xcode's Device Hub protocol; nothing installed on the phone | Everything but pinching. Typing pastes the text and puts your clipboard back | iPhone 13 mini, iOS 27.0.1 |
  | 17.4 and later, with Automan on the iPhone | Automan on the iPhone, Automan's app with WebDriverAgent in it (or Automan Helper, installed before), installed once on a Mac with Xcode, from Automan's window or with `/Applications/Automan.app/Contents/MacOS/Automan helper install` ([how](docs/notes/ios.md#installing-automan-on-the-iphone)): automatic on iOS 17.4 to 26, your choice on 27 | Everything, and the phone shares no screen, so banking apps that refuse screen sharing keep working (DBS digibank and China Merchants Bank in testing). Slower than Device Hub: a home screen reads in about 7 s instead of under 0.5 s, a tap takes 0.5 to 0.8 s. Now and then iOS asks for the passcode on the phone before it starts. The live picture works on macOS and Windows | With Automan on the iPhone: installed on an iPhone 13 mini, iOS 27.0.1, its testing service started and stopped from the computer. With Automan Helper: iPhone 13 mini, iOS 27.0.1, with it chosen; iPhone XS Max, iOS 18.7.11, on Windows: the live picture over its cable and Wi-Fi, and its keys and swipes; iOS 18.5 and 26.5 Simulators |
  | 17.4 to 26, without it | The developer services alone; nothing installed | Watching (a few frames a second, macOS and Windows), reading the screen (placed by OCR, macOS only) and opening apps and links. No tapping, swiping, typing or Home: the phone offers no input without Automan on the iPhone | The same services on iOS 27.0.1; not yet on a phone below iOS 27 |
  | 16 to 17.3 | WebDriverAgent over USB after [setup with Xcode](#iphones-on-ios-16-to-173) | Screen reading, screenshots and input through WebDriverAgent | iPhone 12 Pro, iOS 16.5.1; not yet tried on a phone on iOS 17.0 to 17.3 ([verification notes](docs/notes/ios.md#iphones-on-ios-16-to-173)) |

  Automan on the iPhone carries Appium's WebDriverAgent and is signed with your own Apple ID. The signature lasts 7 days with a free Apple ID and a year with a paid developer account. Automan reads on the iPhone when it runs out: two days before, the phone's page and its checkup remind you to install it again (**Install again** in Automan, or `/Applications/Automan.app/Contents/MacOS/Automan helper install`, on a Mac with Xcode), and once it has run out the phone shows as needing setup and says why, instead of failing to start it ([how](docs/notes/ios.md#when-the-signature-of-automan-on-the-iphone-runs-out)).
- **Screen sharing on iPhone:** while Automan streams an iPhone's screen, iOS tells apps that the screen is being shared, and some banking apps (DBS digibank and China Merchants Bank among them) refuse to run or warn you. iOS also keeps the camera and microphone from apps then, so the camera shows black and scanning a code fails. It works the other way round too: while an app uses the camera or microphone (a call or FaceTime, Camera, Voice Memos), iOS 27 doesn't let Automan show the iPhone over Device Hub. Its page then says **Camera or microphone in use** and what to do, and Automan connects by itself once the call ends or the app closes. Automan streams it while the phone's page or tile is open in Automan, while an agent works on it, and for 30 seconds after; then such apps work again. Over CoreDevice, agents cannot use them. Install Automan on the iPhone as well, and leave the phone on Automatic (Settings › Phones): tasks use CoreDevice, and Automan moves a task to Automan on the iPhone, which shares no screen, when it opens DBS digibank, China Merchants Bank or the Camera, or when the agent asks for it (a scan inside another app, such as WeChat's, needs the agent to ask); the phone goes back to CoreDevice after the task. Or connect the iPhone through Automan on the iPhone for every task.
- **A VPN on the iPhone:** with **Include All Networks** on in a VPN app such as Shadowrocket, the iPhone's live video doesn't reach the computer, even on a cable; Xcode's mirror goes black too. Automan shows screenshots instead, which update slowly; taps and typing still work. On a Mac with the iPhone on a cable, **Show over USB** shows the live picture through USB screen capture, as QuickTime Player does: macOS asks once for the camera, the iPhone reconnects once, and its status bar shows a full battery meanwhile. Turn the option off and the live video comes back ([details](docs/notes/ios.md#a-vpn-that-takes-all-traffic)).
- **Simulators and emulators:** an iOS Simulator (on a Mac with Xcode) or an Android emulator (from Android Studio) can be a phone too. **Add phone › Virtual phone** lists the ones on the computer: **Start** starts one, and once it runs it shows up as a phone, marked Simulator or Emulator; **Shut down** stops it. An Android emulator Automan starts has no sound, so it never switches a Bluetooth headset to its microphone. Only you start them: agents have no tool for it. The live picture, recordings, approvals and rules work as on a phone. Automan finds the Android SDK the way Android Studio does (`ANDROID_HOME`, then `ANDROID_SDK_ROOT`, then where Android Studio installs it), and an emulator then works like an Android phone on a cable. For Simulators, Automan builds Appium's WebDriverAgent with your Xcode the first time: from the source of one release, whose files it checks before building, unsigned and without an Apple ID. That takes 20 seconds to a few minutes, and the build is kept until Xcode changes. Automan creates no Simulators or emulators and downloads no system images: create them in Xcode (Window › Devices and Simulators) or in Android Studio's Device Manager ([details](docs/notes/ios.md#ios-simulators)).
- **Locked phones:** Automan never keeps a phone awake. It wakes the screen before a step; save the phone's PIN in Settings › Phones to unlock it from the computer with Touch ID. Agents never see the PIN. On Android this is checked on AOSP-style lock screens (LineageOS on a Mi 10 Pro, the Android 10, 16 and 17 emulators); the lock screens of Xiaomi, Samsung, OPPO, OnePlus, vivo, Honor and Huawei are only covered by tests made from what is known of them, and where Automan cannot read the PIN pad with confidence it enters nothing ([details](docs/notes/integration.md#unlocking-other-android-phones)).
- **Unlock without asking:** for a long task, Automan can unlock a phone for agents without asking you each time. Turn on **Unlock without asking** for the phone in Settings › Phones or in the ⋯ menu under its picture, pick 1, 4, 8, 12 or 24 hours, and confirm once with Touch ID, Windows Hello or your keyring's password. It is off for every phone at first, and needs the phone's PIN saved and **Unlock from this computer** on in Settings › Safety. Until it ends, when a step of an agent's task (Ask Automan's too) needs the phone's own screen and finds it locked, Automan enters the PIN on the lock screen and the task goes on, instead of stopping until you unlock the phone; an agent's `phone_handoff` that only asks you to unlock the phone is answered the same way, at once. Each such unlock, done or failed, is a step of the task in Activity, such as "Unlocked without asking (until 18:30)". It unlocks nothing while no task runs on the phone, while you have taken it over or paused it, while a step waits for your approval, for an agent that may only watch, for a task on a background display, or for a scheduled task that runs at its set time. The choice is per phone, not per agent, as an agent's name is only what it says: every agent you let use the phone, remote agents too, gets it unlocked, never sees the PIN, and still waits for you on risky steps. The PIN stays in Automan's memory only, never on disk or in the log. The phone is not kept awake: it locks by itself as usual, the next step that needs it unlocks it again, and after a restart its first unlock is still yours, on the phone. While it is on, a strip under the phone's picture says how long is left, with **End**, and Settings › Phones and the ⋯ menu say so too. It ends when the time is up, when you click **End** or turn it off, when Automan quits (an automatic update waits until it ends), when you turn **Unlock from this computer** off, when you change or remove the phone's PIN, when you remove the phone, and at once when an unlock fails, as when the phone does not accept the PIN: Automan never enters a refused PIN again, since phones lock themselves, or erase themselves, after repeated wrong PINs, and the unlock card shows in **Needs you** ([details](docs/notes/gateway.md#unlock-without-asking)).
- **Pinching:** agents pinch to zoom maps, photos and pages in and out, and turn them with two fingers. You can too, on the phone's picture in Automan: pinch on the trackpad (on Linux, under Wayland only), or drag with Option held (Alt on Windows and Linux), as in Xcode's Simulator, and a second finger moves opposite the pointer across the screen's centre. Like any touch of yours, it pauses the agent. iPhones pinch through Automan on the iPhone. On iOS 27 left on Automatic, Automan moves to it for a pinch, an agent's or yours (your first pinch only starts the move, which takes a few seconds), and back afterwards; without it they cannot pinch, and agents are told so.
- **Dragging:** agents drag with `phone_drag`: press and hold to pick something up, move through the points they name, rest where needed, and let go. They move app icons to another home screen page (resting near the screen's edge turns the page) or into a folder, reorder lists and move sliders. The rules and approvals treat a drag like a swipe, checking what lies under every point the finger touches, and the approval's screenshot draws the whole route. It works on Android and on iPhones through Device Hub or Automan on the iPhone. Tried on an Android emulator and an iOS Simulator, not yet on a phone.
- **Files:** on Android, agents copy files between the phone's Automan folder (`/sdcard/Automan`, the only place on the phone they may reach) and a folder on the computer, and copying to the phone asks you first. Pictures copied there show in the phone's gallery and photo pickers, so an agent can attach them in a chat app. An agent on another computer cannot reach that folder, so it sends Automan the file first: small files in the call, larger ones to a one-time link Automan gives it. Copying the file to the phone then asks you as usual ([details](docs/mcp.md#uploading-a-file)). Not on iPhones.
- **Screenshots and reports for bug reports:** an agent testing an app can save a screenshot as a file, and, as the task ends, the task's report (its steps with screenshots, as HTML and JSON), to put in a bug report or a pull request. They go into the phone's folder on the computer, on iPhones too, and saving asks nothing, as nothing on the phone changes. They show only what the agent may see: codes covered, nothing of a locked phone or a blocked app, even one you allowed for the task. The task's screen recording covers neither codes nor blocked apps, so it goes to the agent only when you allow it: when the agent exports a recorded task, Automan asks you whether it gets the recording too (an MP4 next to the report), every time, and no preset or Always allow answers that for you. If you decline or don't answer, the agent gets the report alone. An agent on another computer gets a one-time link for each file ([details](docs/mcp.md#saving-screenshots-and-reports)).
- **Links:** agents open links with `phone_launch`: web pages, an app's own links (`myapp://…`), and links for calls, texts and email. Before anything opens, Automan finds the app the phone would open the link in, and treats the link as opening that app and as tapping what it stands for: a blocked app's links stay blocked, links into apps outside the task are refused, and a payment link waits for you like a Pay button. Links that read files on the phone, run code or run shortcuts (`file:`, `content:`, `intent:`, `javascript:`, `data:`, Shortcuts) are always refused, and so is a link the phone would ask you to pick an app for. The approval and Activity name the link and the app. On an iPhone a web link opens in Safari; through Automan on the iPhone, links need WebDriverAgent 4.11 or later ([details](docs/mcp.md#opening-a-link)).
- **Apps you build:** agents can install an app from the phone's folder on the computer (an APK, or the split APKs of one app, on Android; an `.ipa` or `.app` development-signed for that iPhone), update it, uninstall it, clear its data and force-quit it, so a coding agent can put its build on the phone, open it and check it. Installing, uninstalling and clearing data ask you, with the app's name, id, version and who signed it; **Allow for this task** lets the agent install its next builds of the same app, signed the same way, without asking again, and **More options › Always allow** does so in later tasks too, for that agent and phone, until you take it back in Settings › Safety. A build signed by someone else, or another app, still asks, and uninstalling and clearing data ask every time. Automan's own apps, system apps, finance apps, password managers and apps you blocked can't be installed over, uninstalled, cleared or stopped ([details](docs/mcp.md#phone_app)).
- **App logs:** an agent testing an app can read that app's own log lines and crash reports, to see why it failed. The first time in a task, Automan asks you (**Allow for this task** covers the rest of it, and **More options › Always allow** stops asking for that agent, phone and app until you take it back in Settings › Safety), unless the app is a development build (a debug build on Android, an app Xcode installed on an iPhone). Agents get only that app's lines, never other apps' or the system's, and never the logs of blocked, banking, wallet or password-manager apps, the phone's own apps or Automan's. History keeps how many lines were read, not the lines. An iPhone keeps no log history Automan can read, so there Automan listens from the agent's first read until the task ends ([details](docs/mcp.md#phone_logs)).
- **Testing an app:** agents can flip the switches developers test with: turn the screen, switch between light and dark appearance, simulate a location, and open an app in another language and region. These change the phone's settings, so on a real phone you approve them first (**Allow for this task** covers the rest of the task, and **More options › Always allow** stops asking for that agent on that phone until you take it back in Settings › Safety); on emulators and Simulators they go through at once unless you chose to approve more than payments. Automan puts everything back when the task ends, and leaves alone what you changed yourself meanwhile. Rotation and appearance work on Android and on iPhones with Automan on the iPhone; a simulated location on Android emulators, iOS Simulators and iPhones with Automan on the iPhone; another language on Android 13 and later and on iPhones ([details](docs/mcp.md#phone_device)). You can turn the screen yourself too, with **Rotate** in the ⋯ menu under its picture (on an iPhone or iPad, Automan on the iPhone installed: on iOS 27 Automan moves to it for the turn, and agents' turns and pinches move their task to it too): like a touch on the picture, it pauses an agent working on the phone's screen, but not one working on a background display. Rotation was tried on a Samsung Galaxy A12 (Android 13), a Pixel 9a (Android 17), an iPhone 12 Pro Max (iOS 18), an iPhone Air (iOS 27) and an iPad mini (iPadOS 27); the rest on an Android emulator and an iOS Simulator, not yet on a phone.
- **A phone in its own window:** **Open in a window** in the phone's ⋯ menu under its picture (also in its right-click menu in the sidebar and on its tile in All phones) opens a window with only the phone's live screen and its keys (Home; Back and Recents on Android), to keep beside your other work as macOS's iPhone Mirroring does, for iPhones, iPads and Android phones alike. You use it as the picture on the phone's page: a click, typing or a scroll there takes over and pauses an agent, and the bar under the screen then shows **Hand back**. The window keeps the screen's shape as you resize it and turns with the phone; it shares the phone's one stream with Automan's main window, also while that is closed. When the phone is offline, paused or connecting, the window says so, with **Show in Automan**; it closes when you remove the phone. Opened again, it comes to the front. The pin in its bar, **Keep on top**, keeps it above other apps' windows; it is off at first. The window has no title bar or menu bar, only the screen and the bar under it: drag the window by an empty part of the bar, and close it with **Close**, the × at the end of the bar, or ⌘W (Ctrl+W on Windows and Linux).
- **Removing a phone:** **Remove this phone…** in the phone's ⋯ menu (also on its page while it is offline, on its tile in All phones, in its right-click menu in the sidebar and in Settings › Phones) takes it off the list and deletes its saved PIN and its settings. Its tasks, screenshots and recordings stay in Activity unless you tick the box to delete them too, and a task running on it stops. A phone on a cable stays off the list while it stays plugged in; unplug it and plug it in again to add it back. A phone on Wi-Fi is disconnected and stays off the list, even when adb connects it again by itself; to add it back, pair it again in Add phone or plug it in. An iPhone or iPad removed on its cable stays off the list until you unplug it and plug it in again; one removed while it was unplugged, over Wi-Fi, comes back as soon as you plug it in. Automan does not unpair the phone from your computer: its USB or wireless debugging pairing, or the iPhone's trust, stays for other apps ([details](docs/notes/gateway.md#removing-a-phone)).
- **Pausing a phone:** **Pause connection** in the phone's ⋯ menu (also in its right-click menu in the sidebar and on its tile in All phones) keeps the phone in Automan but stops its screen stream and Automan's connection to it: an iPhone's tunnel and WebDriverAgent, an Android phone's scrcpy and its connection to Automan on the phone. A task on it ends, agents are told it is paused, and Automan does not reconnect it over Wi-Fi. It stays paused when Automan restarts. Resume it with **Resume** on its page or **Resume connection** in its right-click menu, or plug it in by cable. A phone paused while plugged in stays paused until you unplug it and plug it in again, so pausing a phone that charges does not undo itself. The phone page's header says when the phone is streaming its screen to Automan; an iPhone stops 30 seconds after you last look at it or use it. All phones shows an iPhone that no task works on with its last picture rather than live, marked **Not live** (open its page to see it live), so leaving Automan there does not keep the iPhone awake or sharing its screen ([details](docs/notes/gateway.md#pausing-a-phone)).
- **Approvals away from the computer:** with the web mirror served through Tailscale (Settings › Phones › Web mirror), turn on **Answer approvals in the browser**, click **Make a link** next to **Add a phone** and open the link on your own phone. The phone makes a passkey for this computer and shows a code; when Settings shows the same code, say which phone the browser is on and click **Allow**. While an agent uses that phone, and for 30 seconds after, the page there answers nothing: whoever drives the phone could tap Allow. The page then lists the steps waiting for you, with the screenshot and what the agent wants to tap, and you tap **Allow** or **Deny** twice there; the second tap asks for Face ID, a fingerprint or the phone's passcode. It answers a payment, a send or an agent's question with **Allow** (this step only) or **Deny**; a new agent, a blocked app and handoffs stay in Automan's window. No answer within 60 seconds still means no, and the first answer, on the computer or the phone, counts. Automan forgets the phones you added when it quits ([details](docs/notes/remote-approvals.md)). Tried with fake phones, not yet in Safari on an iPhone.

### Phones away from home

An Android phone does not have to be on the computer's network. With [Tailscale](https://tailscale.com) on the computer and on the phone, signed in to the same account, Automan reaches the phone through it: leave the computer at home and take the phone out, on mobile data or another Wi-Fi. Android runs one VPN at a time, so keep other VPN and proxy apps off on the phone: they turn Tailscale off.

1. Set the phone up once while it is near the computer, by cable or on the same Wi-Fi: **Settings › Phones › Use away from home › Turn on…**. **Add phone › Android › Phone not on this network? Use Tailscale** walks you through Tailscale on both sides and lists the phones on your tailnet.
2. Automan has the phone's adb listen on the network (`adb tcpip`, port 5555) and connects to the phone at its Tailscale address. It uses that connection whenever the phone has no connection on the computer's network, so the phone stays in the list as you leave.
3. The phone's adb then takes connections on every network the phone joins, from the computers it already trusts; any other computer makes the phone ask. Only the way through Tailscale is encrypted. It lasts until the phone restarts, and **Turn off** stops it at once. Automan only reads Tailscale's status and never changes its settings.
4. A computer that reaches your tailnet another way, such as a proxy with a Tailscale outbound, needs no Tailscale app: under **Use away from home**, click **Enter address…** and type the phone's tailnet address. Automan checks that the address is on the phone's own VPN and that the phone is what answers there, but it can't see how this computer routes traffic to it, so the connection is only as private as your own route to the tailnet.
5. **Keep this computer awake for phones away** (Settings › Phones, on by default) stops the computer's idle sleep while a phone is connected through Tailscale. A MacBook still sleeps when its lid closes.

At home, Tailscale is as fast as Wi-Fi; away, the phone's upload carries the picture, so Automan streams lighter through Tailscale (1 Mbit/s), and on a weak 4G hotspot each step takes seconds. Details, measurements, data use and what to do when it does not connect: [docs/away-from-home.md](docs/away-from-home.md). An agent can be away from the computer too: [Remote agents](docs/mcp.md#over-http).

### Ask Automan

No agent of your own? Automan can do a task on one phone by itself. In **Settings › Providers**, choose a provider and add its API key, then choose the model in **Settings › Agents**, under **Ask Automan**. DeepSeek, Qwen, Kimi, Zhipu GLM, SiliconFlow, Volcengine Ark, OpenRouter, Anthropic, OpenAI, Gemini, Ollama and LM Studio are listed, each with its suggested models; **Add Provider** takes any other service that speaks OpenAI's Chat Completions or Responses API or Anthropic's Messages API, by its address. **Fetch List** gets a provider's models, you turn on the ones you want, and ⚙ sets a model's price. Saving a key checks the provider at once and says clearly what went wrong. The key is kept in the Mac's Keychain, Windows Credential Manager or your keyring, like phones' PINs, and goes only to that service. **Usage** shows how many tokens Automan's own agent used today and in the last 7 and 30 days, by service and model, with the cost where the price is known; it stays on your computer.

Then type the task at the top of **Tasks** on the phone's page, for example "Set an alarm for 7:00", and press **Start** (or ⌘↩, Ctrl+Enter on Windows and Linux); on **All phones**, pick the phone first. **About the screen** starts a task about what the phone shows now. Automan works step by step as the agent **Automan**, through the same way in as any agent: your rules, approvals, blocked apps, **Take over**, **Stop all** and recordings apply to it, and its tasks show in Activity. It never types passwords or one-time codes (unless you allowed that in Settings › Safety and the task gives them); it hands the phone to you instead. **Stop** ends the task at once. While it works, you can send it a message from the box, and edit or withdraw it until Automan reads it; once the task has ended, **Continue** carries it on from a new message. If Automan closes or crashes while a task runs, the task shows as **Interrupted** in that box and in Activity the next time you open Automan, and you can continue it the same way. To ask about part of Automan's reply, select it, right-click and choose **Quote**: the passage goes with your message, and you may quote several or send the quotes alone.

A task stops at 100 steps, 20 minutes or US$2, whichever comes first; you can change these in Settings › Agents, and time spent waiting for you doesn't count. Cost is counted at the model's published prices, or the price you set for it in Settings › Providers; for a model without prices, a million tokens count as US$1. A task in Ask Automan's box works on one phone at a time; for the same steps on many phones, see Batch tasks below, and for anything bigger, connect an agent ([details](docs/notes/builtin-agent.md)).

**Memory:** after a task, Automan may suggest a note for later tasks, such as a preference you told it or a quicker way through an app, and keeps it only if you choose **Remember**. See, edit or delete the notes, or turn memory off, in Settings › Agents › Memory. Notes never hold passwords, codes, card, account, ID or phone numbers, or addresses, and each device keeps its own. Automan also knows its way around WeChat, Alipay, Meituan, Taobao, Xiaohongshu, Amap, Google Maps, Apple Maps, Clock, Calculator and Settings: it reads a short guide when it opens one of them ([details](docs/notes/builtin-agent.md#memory-and-app-guides)).

**Skills and definitions:** in **Settings › Agents**, the **Skills** tab keeps notes about an app or a way of working. Import a skill folder and read it in full before keeping it, or write your own, and switch each one on or off. Automan reads a skill when a task needs it, and one about an app when a task opens that app; write `/skill:name` in a task to use one. A skill is text: nothing in it runs, and it lifts none of Automan's rules. The **Definitions** tab writes your own agent for Ask Automan, with its own instructions, tools, model, limits and skills; choose it in **Settings › Agents › Ask Automan**. A definition cannot drop Automan's rules ([details](docs/notes/builtin-agent.md#agent-definitions-and-skills)).

**Scheduled tasks:** **New schedule…** under **Scheduled** on the phone's page runs a task once, daily, on weekdays, weekly or every few hours, or only tells you when a condition holds. Scheduled tasks run on the computer and on Android (not on iPhone). While nobody watches, they never pay, ask for approvals by notification, and skip, with a note, when the phone is locked, in use or off.

Your agent can hand Ask Automan a whole task too, instead of driving the phone step by step: `phone_task_run` starts it with the model and limits you set here, `phone_task_wait`, `phone_task_status` and `phone_task_list` follow it, `phone_task_steer` corrects it or carries it on, and `phone_task_cancel` stops it. Such a task works as that agent, not as Automan: its first connection asks you, its access in Settings › Agents and your rules apply, and only you answer its approvals. The box at the top of **Tasks** shows it, with the agent's name: you can write to it and **Continue** it there as your own, and it still works as that agent; **Stop** ends it, and then the agent cannot carry it on. It works while Automan's window is open, not in `automan daemon` ([details](docs/mcp.md#phone_task_run)). Scripts can do the same from a shell: `automanctl task run "Set an alarm for 7:00"` waits for the task and prints how it went, as an agent named "Automan CLI" (or `-as "Nightly tests"`), and `automanctl task status|steer|cancel|list` follow it ([details](docs/mcp.md#from-a-shell-automanctl-task)).

### Batch tasks

**Tasks** and **Datasets** in the sidebar run the same steps on several phones, once for each row of a table. In **Datasets**, import a CSV, TSV or JSON file, paste a table or type one in; a step uses a column as `{{Email}}`. In **Tasks**, **New batch task** takes the steps, the dataset, the phones, **Queue** (a free phone takes the next row) or **Round robin** (each row on its own phone, in turn), retries, limits for each row and a total cost. It works with the model you set for Ask Automan. On Android phones it can also install an `.apk` first and clear the app's data after each row. The job's page has **Pause**, **Resume**, **Stop**, **Retry failed** and **Export** (CSV or JSON, without secret columns); each row's saved files go in a folder of their own in the phone's folder on the computer. A job that Automan's closing cut off shows as Interrupted, and **Resume** goes on.

**Secrets:** a column that holds passwords, tokens or keys is a secret column (Automan guesses from its name, and you can change it). Its cells are sealed on this computer under a key in the Keychain, Credential Manager or keyring, shown only after you confirm, and never shown to the AI: a row types the column without Automan's model ever seeing the value, and the value is masked in what Automan keeps (screens, history, transcripts, exports). A batch task that types secrets, installs an app or clears its data asks once, with **Authorize and start**, instead of at every row and phone. That answers only those: never payments, messages, finance or password apps, or uninstalling, and it ends with the task (24 hours at most). **Settings › Safety** lists the active authorizations, each with **Revoke**. Masking matches text as typed: a value an app breaks over two lines or draws as a picture can get through, and the mirror shows the real screen. Use test accounts.

**Goals:** **New task** takes a goal in your words ("check these 5 apps for updates on every phone"). Automan splits it across your phones, hands each part to an agent and reports back; a batch it proposes waits for your OK ([details](docs/notes/builtin-agent.md#batch-tasks)).

<a id="automan-on-the-phone"></a>

### Automan on the phone

Automan's app on the phone, named Automan there, can also do a simple task on that phone by itself, without a computer. It works like Ask Automan, with an AI model and API key you choose: you type the task in Automan on the phone and tap **Start**, and Automan leaves its own screen and works in the other apps while you watch. Automan's rules apply there too: it asks you before risky steps (Settings › When should Automan ask you?), hands the phone to you for passwords and codes, stops at its limits and when you tap **Stop**, and keeps the tasks in its Activity. The key stays on the phone and goes only to that service. Automan on the phone offers the same model services, the check on saving and the usage as Automan on the computer. You can speak a task instead of typing it, message Automan while it works and **Continue** a task that ended, and it remembers notes you keep, in its own Settings › Memory. While Automan on a computer uses the phone, the app says so, and you can start a task there once it is done. Desktop Automan says this once on the phone's page, and in Settings › Phones under **Tasks on the phone**, with how to set it up.

- **Android:** install Automan's app from the phone's page in Automan (**Install**), or without a computer: open [`automan-android.apk`](https://github.com/zero-agentic/automan/releases/latest/download/automan-android.apk) of the latest release on the phone and install it ([more](#install-companion-by-hand)). Open Automan on the phone and follow its steps: turn on Automan in Android's Accessibility settings (from Android 13, Android may first ask you to allow restricted settings in Automan's App info; the app shows how), then choose the AI model and add its API key. Automan then offers to keep itself running, as Android and some phone makers stop apps in the background. While a task runs, a small pill over other apps shows what Automan does, and a card asks you when it needs you. Automan on Android can also:
  - run its tasks on a hidden **Background screen** and show them in a small floating window, so you keep using the phone meanwhile (Settings › Background screen; Android 13 and later, with Wireless debugging);
  - show a **Floating button** over other apps that asks Automan about what the screen shows: double-tap to type a question, touch and hold to speak (Settings › This phone, or its Quick Settings tile);
  - be the phone's **Digital assistant app** (Android's Settings › Apps › Default apps), so that the phone's assistant button or gesture, often holding the power button, asks Automan about what the screen shows;
  - start a task from text, links and pictures you share to Automan from other apps, or a new task from its Quick Settings tile;
  - run scheduled tasks, as on the computer (above).

  Tried on a Mi 10 Pro (LineageOS, Android 17) with a real model.
- **iPhone:** install Automan's app from a Mac with Xcode: **Install Automan on the iPhone** on the phone's page or in Settings › Phones, or `/Applications/Automan.app/Contents/MacOS/Automan helper install` ([how](docs/notes/ios.md#installing-automan-on-the-iphone)). Open Automan on the iPhone and follow its steps: pair it with the iPhone (on iOS 27 in the iPhone's Settings, with a code Automan shows; below iOS 27 from a Mac with Automan, once), turn on Automan's VPN, which keeps its connection to the phone on the phone itself, then choose the AI model and add its API key. Approvals wait in Automan and as notifications, and the Live Activity shows the task with **Stop**. The **New task in Automan** shortcut opens Automan with a task, and text or a link from the share sheet, ready to start. The app with its own VPN needs a paid Apple developer account; with a free Apple ID, Automan builds a lighter app that needs the free [LocalDevVPN](https://apps.apple.com/app/localdevvpn/id6755608044) from the App Store in place of Automan's VPN: install it on the iPhone, set Tunnel IP to `10.7.0.2/30` and Device IP to `10.7.0.1/32` in its Settings › Network Configuration, then tap Connect. Automan on the Mac says so after installing the lighter app, and its second step on the iPhone, **Turn on LocalDevVPN**, waits until LocalDevVPN is connected ([details](docs/notes/iphone-app.md)). Tried on an iPhone 13 mini (iOS 27.0.1) with a real model, on a short task started from a debug build ([the run](docs/notes/iphone-app.md#a-real-model-on-the-phone-run)).

### Updates

Automan looks for a new version at launch and every few hours, and shows a card with what changed, **Update now** and **Later**. With Settings › Advanced › **Update automatically** (on by default) it installs it by itself once no agent is working, no phone has **Unlock without asking** on, and nobody has used Automan for ten minutes, and it updates Automan's app on phones that are free; its accessibility service stays off until the next task. A copy of Automan on the phone signed with another key is uninstalled and installed again, and Automan tells you; on a phone that asks before installing apps over USB, the phone's page says why and waits for your **Update**, and when a phone refuses them, a card in the sidebar tells you once about each new version, to install by hand ([how](#install-companion-by-hand)). After an update, **What's new** lists the changes since the version you had (from [CHANGELOG.md](CHANGELOG.md), or its Chinese version, [CHANGELOG.zh-CN.md](CHANGELOG.zh-CN.md), when Automan is in Chinese).

- **macOS:** Automan.app replaces itself after checking the download's checksum, that it is signed by Automan's developer and that Apple notarized it, and goes back to the old version if the new one does not start. A copy run from the disk image or from a folder you cannot write to says how to update it instead.
- **Windows:** an Automan that its installer installed runs the new installer quietly, after checking its checksum, starts the new version and goes back to the old one if that does not start. The portable copy downloads the installer for you.
- **Linux:** an Automan unpacked from the `.tar.gz` into a folder of its own replaces its files with the new release's, after checking its checksum, starts the new version and goes back to the old one if that does not start. Your package manager updates the `.deb`; other copies download the release for you to install.
- **Terminal:** `automanctl update` installs an update while Automan is not running; `automanctl daemon` only logs that one is out.

Details: [docs/notes/updates.md](docs/notes/updates.md).

### Network proxy

Settings › Advanced › **Network proxy** chooses how Automan reaches the internet from the computer: AI models, updates, usage statistics and what it downloads for iPhones.

- **System proxy** (the default) uses the proxy in the computer's network settings, PAC files included, or the one `HTTPS_PROXY`, `HTTP_PROXY` or `ALL_PROXY` names when one is set.
- **No proxy** connects directly.
- **Custom proxy** goes through the proxy you type: `http://`, `https://`, `socks5://` or `socks5h://` (the proxy looks up host names), with a user name and password before the host when it needs them, such as `socks5://name:password@127.0.0.1:1080`. The address is kept in Automan's settings file, readable by you alone. The computer itself and addresses on the local network are reached directly.

A change applies at once; `automanctl daemon` reads it when it starts. Phones use their own network settings, and Xcode, which installs Automan on the iPhone, follows the computer's.

### Usage statistics, crash reports and feedback

Automan shares anonymous usage statistics (counters such as tasks run, tools called and phones connected, about once a day, with a random install id) and crash reports; turn both off in Settings › Privacy or with `DO_NOT_TRACK=1`. Screens, typed text, app names, phone names and ids, PINs and file names are never sent. Help › Send Feedback… opens a GitHub issue with your message and diagnostics filled in, which you read and submit yourself. [docs/TELEMETRY.md](docs/TELEMETRY.md) lists everything.

## FAQ

<details>
<summary><b>Which agents work with Automan?</b></summary>

Any agent that can use MCP servers: over stdio, by running `automanctl mcp`, or over HTTP with an agent token ([how](docs/mcp.md#over-http)). **Settings › Agents** connects Claude Code, Claude Desktop, Codex, Cursor and other agents it finds on your computer in one click. Claude Code is the one that has used real phones end to end so far. Your agent does the thinking; for simple tasks without one, [Ask Automan](#ask-automan) uses a model with your own API key.

</details>

<details>
<summary><b>Where does Automan keep its files, and can I move them?</b></summary>

Automan keeps its settings, history and the socket agents reach it through in your user folders: `~/Library/Application Support/Automan` on a Mac; `%APPDATA%\Automan` and `%LOCALAPPDATA%\Automan` on Windows; `~/.config/automan`, `~/.local/share/automan` and `$XDG_RUNTIME_DIR/automan` on Linux. To keep all of them in one folder of your choice instead, set the environment variable `AUTOMAN_HOME` to it: Automan then uses `config`, `data` and `run` inside it. Set it where both Automan and your agents see it, such as a user environment variable on Windows, or also in the agent's MCP settings (`"env": { "AUTOMAN_HOME": "…" }`): an Automan started without it uses the usual folders and doesn't see the other. On macOS and Linux the socket's path has to stay short, about 100 characters, and Automan says so when `AUTOMAN_HOME` makes it too long.

On Windows, agents reach Automan through a named pipe, which works from packaged (MSIX) apps such as the Claude and Codex desktop apps too.

</details>

<details>
<summary><b>Can an agent approve its own risky step, or be talked into it?</b></summary>

No. The rules run in Automan's gateway, between the agent and the phone. A step that needs you comes back to the agent as `approval_pending`, and nothing happens on the phone until you click **Allow** in Automan; the agent has nothing it could send to confirm it. Before acting, Automan checks that the button is still where it was, and no answer within 60 seconds means no. Automan finds these buttons by their labels in 10 languages, so an unusual one could slip through: for more control, Settings › Safety has **Ask before every action** and **Read-only mode**.

</details>

<details>
<summary><b>What can't agents see?</b></summary>

Banking, wallet and password-manager apps, from a list that comes with Automan and that you can add to in Settings › Safety, where you pick the app from those on your phones: agents get no screen from them, and their notifications are hidden, in the notification shade and on the lock screen too. Where another screen shows a blocked app, as its notification in the shade or in a banner, or its card in recent apps, the agent reads only that something is hidden there, and the screenshots it gets, and those in Activity, cover it with a gray box (screen recordings show it as it was, so they stay on your computer: an agent gets one only when you allow it at an export). Agents can't type into password or one-time-code fields. To sign in with test accounts whose passwords and codes you put in the task, you can let them: on an emulator or a Simulator with Settings › Safety › **Allow passwords on virtual phones**, and on phones with **Allow passwords on phones**, where Automan asks you each time unless you **Always allow** it in that app (take it back under **Always allowed**). Both are off by default. Automan never types a phone's own passcode, whatever you allow. What an agent types into such a field shows as •••••• in Activity, approvals and exports, and Activity's screenshots cover the field (screen recordings show it as the phone drew it). When an agent needs a banking or wallet app for a task, Automan asks you first. If you allow it, the agent may open and read that app for the rest of the task, what your rules ask about there still asks, and Automan keeps no screenshots or recordings of it: to read text that only its pixels show, Automan looks at its screen in memory and gives the agent the text, never the picture. Password managers are never offered.

One-time codes are masked before an agent reads them: in a text message, an email, a notification or anywhere else on the screen, "Your code is 482913" reaches the agent as "Your code is ••••••", and the screenshots it gets, and those in Activity, have the code covered with a gray box. Prices, phone numbers, dates and numbers in text that is not about a code stay as they are. Screen recordings show codes as they were, so they stay on your computer: an agent gets one only when you allow it, each time it exports a task's report. You can turn this off in Settings › Safety › Hide codes from agents.

</details>

<details>
<summary><b>Does my phone's screen go to the cloud?</b></summary>

Not through Automan. Screenshots, recordings and history stay on your computer, for 30 days unless you change it in Settings › Privacy, where you can also delete them. What the agent reads, the screenshots and reports it saves, and a screen recording when you allow it at an export go to the agent you chose, as with any tool you give it. Automan's anonymous usage statistics never include screens, typed text or app names ([above](#usage-statistics-crash-reports-and-feedback)).

</details>

<details>
<summary><b>What does Automan install on my phone?</b></summary>

On Android, Automan's app, Automan on the phone, when you click Install; it shows on the phone as Automan. Automan keeps it up to date and turns its accessibility service on only while an agent works ([why](#faq)). On an iPhone, no app on iOS 27 and later: Automan mounts Apple's developer disk image, as Xcode does. On iOS 17.4 to 26, Automan on the iPhone, Automan's app with WebDriverAgent in it, which you install once from a Mac with Xcode (**Install Automan on the iPhone** in Automan, or `/Applications/Automan.app/Contents/MacOS/Automan helper install`, [how](docs/notes/ios.md#installing-automan-on-the-iphone)) and which shows on the phone as Automan.

</details>

<a id="install-companion-by-hand"></a>
<details>
<summary><b>How do I install Automan on the phone by hand?</b></summary>

When a phone won't let the computer install apps over USB, such as a Xiaomi without a SIM card, which can't turn on Install via USB, you can install Automan on the phone yourself. Its APK, `automan-android.apk`, comes with Automan:

- **macOS:** inside the app, at `Automan.app/Contents/Resources/automan-android.apk`: in Applications, right-click Automan and choose **Show Package Contents**.
- **Windows:** next to `Automan.exe` in Automan's folder.
- **Linux:** next to `automan` in the folder you unpacked the `.tar.gz` into, or in `/opt/automan/` if you installed the `.deb`.

When an install over USB fails, **Show automan-android.apk** on the phone's page shows you the file. Copy it to the phone, over the cable or through a chat app for example, and open it there; the phone may ask you first to let the app you open it with install apps. Automan recognizes the copy you installed, as it is the same app with the same signature, and stops offering to install it.

On a Xiaomi, Redmi or POCO phone, Automan still needs **USB debugging (Security settings)** in Developer options to tap and type, and to turn on the accessibility service of Automan on the phone; restart the phone after you turn it on. Like Install via USB, that switch checks with Xiaomi online and may ask for a SIM card. Without it, Automan on the phone installs but can't come on, and Automan can't tap or type on the phone.

Automan on the phone gets a new version only when its own code changes, not with every Automan update. With **Update automatically** on, Automan tries once to install a new version over USB; when the phone refuses, a card in the sidebar tells you, with **Show automan-android.apk**, and Automan doesn't try that version again. Install the new `automan-android.apk` the same way. With **Update automatically** off, the phone's page offers the new version when you open it.

</details>

<details>
<summary><b>Will banking or other apps notice Automan on the phone?</b></summary>

While its accessibility service is on, they can. Malware abuses accessibility services, so many banking apps refuse to sign in while an app from outside an app store has one turned on: in Malaysia (Maybank, CIMB, HSBC and the other members of the Association of Banks in Malaysia, since 2024) and in Singapore (DBS, OCBC and UOB, since 2023) among others. Automan on the phone is such an app, as Automan installs it over USB. Apps such as WeChat, Douyin and Xiaohongshu can see the service too and watch for automated use; we know of no report that they flagged Automan on the phone, but letting an agent use them may be against their terms.

Apps can also see that USB debugging or Wireless debugging is on, which Automan needs on every Android phone; some apps, banking apps among them, warn you or refuse to run while it is. It stays on for as long as you use the phone with Automan.

So Automan turns the service on only while an agent works on the phone: as a task starts, and off again a few seconds after the task ends or you take over the phone, or a minute after the agent's last step. The rest of the time it is off, and those apps work as usual. While an agent works, even on the phone's background display, they see it: to use one of them then, click **Take over** in Automan first, or end the task.

To keep Automan from turning the service on at all, uninstall Automan from the phone (Android's Settings › Apps › Automan). Automan works without it, only more slowly: it reads a screen in about 2 s instead of 70 ms, and types text other than plain English through the phone's clipboard. **Not now** on the phone's page puts away Automan's offer to install it again.

</details>

<details>
<summary><b>How is Automan different from other phone tools for agents?</b></summary>

We looked at more than a dozen before building it. None of the open-source ones covers iPhone and Android, runs on macOS, Windows and Linux, works with any agent and keeps a person in the loop, all at once. Most leave it to the agent to ask first, or block whole kinds of actions; Automan holds the one risky tap itself, outside the agent, and records every run.

</details>

<details>
<summary><b>Is it safe to give my phone to an agent that can run commands?</b></summary>

An agent that can run commands as you could reach the phone without Automan, through adb for example, and skip its rules. Run such agents in a sandbox without access to the phone, or plug the phone into another computer and let the agent connect to Automan there over HTTP ([how](docs/mcp.md#over-http)).

</details>

## Build from source

To use Automan, install a release ([Get started](#get-started)). Building it yourself, to work on it, needs Go 1.27.3 or later, and on a Mac Xcode's command line tools.

Automan is one Go binary without cgo; MyGo (`go tool mygo build`) packages it for each system. The live mirror and recordings use FFmpeg 9's shared libraries, which Automan loads at run time: from `AUTOMAN_FFMPEG_DIR`, from the app (macOS), next to the executable, then from where the system keeps libraries. Every release carries its own minimal LGPL build (`scripts/ffmpeg.sh`, the H.264 and HEVC decoders): in Automan.app, and next to the executable in the Windows installer and zip and in the Linux `.tar.gz` and `.deb` ([docs/RELEASING.md](docs/RELEASING.md#ffmpeg)). A build of your own needs one too: `make app` adds it to Automan.app, and `scripts/release.sh build` makes every package with it. Without FFmpeg everything but the mirror works, and Automan says what is missing.

### macOS

```sh
make companion   # optional: the APK of Automan on the phone (Android SDK and JDK)
make app         # build/automan/darwin-<arch>/Automan.app and automan-<version>-<arch>.dmg
```

`make app` builds a minimal LGPL FFmpeg 9 from source the first time (`make ffmpeg`, about a minute: the H.264 and HEVC decoders with VideoToolbox), puts it in `Automan.app/Contents/Frameworks`, with CMake installed (`brew install cmake`) also builds Automan's own adb (`make adb`) into `Contents/Helpers`, adds the APK of Automan on the phone when it is built (`COMPANION_APK=path` picks another), signs the app and makes the `.dmg` from the finished app. Install from the `.dmg` by dragging Automan to Applications. The app is signed ad hoc unless `macos.signingIdentity` in `cmd/automan/mygo.json` (or `make app MACOS_SIGN=…`) names a Developer ID; an ad-hoc signed app runs on the Mac that built it, and another Mac's Gatekeeper refuses it. `make app` does not notarize. `make release` signs with the Developer ID in `RELEASE_SIGN` and notarizes the `.dmg` (`make notarize`: submit, wait, staple), with the notarytool profile in `NOTARY_PROFILE` (`automan-notary`), which you store once with `xcrun notarytool store-credentials automan-notary --apple-id <Apple ID> --team-id <team>`. Releases themselves are built, signed and published by a workflow for both kinds of Mac, Windows and Linux; see [docs/RELEASING.md](docs/RELEASING.md).

To try your build, open it (`open build/automan/darwin-arm64/Automan.app`) and connect your agent to it with Connect in its Settings › Agents, which uses this build's path, or for Claude Code from the checkout:

```sh
claude mcp add --scope user automan -- "$PWD/build/automan/darwin-arm64/Automan.app/Contents/MacOS/Automan" mcp
mkdir -p ~/.claude/skills/automan && cp docs/SKILL.md ~/.claude/skills/automan/SKILL.md
```

`go run ./cmd/automan` does not see the app's FFmpeg: install FFmpeg 9 with Homebrew (`brew install ffmpeg`) or point at the build, `AUTOMAN_FFMPEG_DIR=build/ffmpeg/lib go run ./cmd/automan`.

Unlocking a phone from the computer keeps its PIN in the login keychain and asks for Touch ID or the Mac's password each time. Unlock without asking asks once, then keeps the PIN in Automan's memory until it ends.

### Windows

```sh
go tool mygo build -platform windows/amd64 cmd/automan   # build/automan/windows-amd64/Automan.exe (and an installer where NSIS is installed)
go build -o automan.exe ./cmd/automan                      # a console build, for automan devices and other commands in a terminal
```

Automan.exe is a windowed program: agents that start `Automan.exe mcp` talk to it over pipes, but a terminal shows nothing it prints, so use the console build there. A release's installer and zip carry FFmpeg next to `Automan.exe` (with D3D11VA). For a build of your own, `scripts/ffmpeg.sh build/ffmpeg-windows windows-amd64` makes the DLLs in `build/ffmpeg-windows/bin` (in a Docker container); put them next to the executable, or set `AUTOMAN_FFMPEG_DIR` to their folder (the `ffmpeg-n9.x-…-win64-lgpl-shared` builds at [FFmpeg-Builds](https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases) work too). A build of your own carries no adb, so Android phones need the one of Android's platform tools; `scripts/adb.sh build/adb-windows windows-amd64` builds Automan's own (in a Docker container), whose `adb.exe` and two DLLs go next to the executable. iPhones are untested on Windows. PINs are kept in the Credential Manager, and each unlock asks through Windows Hello, or for the account's password where Hello is not set up. Unlock without asking asks once, then keeps the PIN in Automan's memory until it ends.

### Linux

```sh
go tool mygo build -platform linux/amd64 cmd/automan   # build/automan/linux-amd64/: automan, a .deb, a .tar.gz with install.sh, a PKGBUILD
```

The window needs GTK 3 and EGL (`libgtk-3-0`, `libegl1`; Mesa draws it in software where there is no GPU). A release's `.tar.gz` and `.deb` carry FFmpeg next to `automan`; it needs glibc 2.29 or later (Ubuntu 20.04, Debian 11 and newer) and decodes in software. For a build of your own, `scripts/ffmpeg.sh build/ffmpeg-linux linux-amd64` makes the libraries in `build/ffmpeg-linux/lib` (in a Docker container); put them next to the executable, or set `AUTOMAN_FFMPEG_DIR` to their folder. For hardware decoding (VA-API), point `AUTOMAN_FFMPEG_DIR` at an FFmpeg 9 that has it, such as the distribution's or FFmpeg-Builds' shared builds (which need `libva2` and `libva-drm2`); Automan looks there first. iPhones are untested on Linux. PINs are kept in the Secret Service (GNOME Keyring, KWallet, KeePassXC) in a keyring of Automan's own, which the first save asks you to give a password and which Automan locks again after each use, so every unlock asks for that password. Unlock without asking asks once, then keeps the PIN in Automan's memory until it ends.

## Build and test

```sh
make check          # build (CGO_ENABLED=0), vet, test
make app            # Automan.app with FFmpeg and Automan on the phone, and a .dmg (macOS)
make ffmpeg         # FFmpeg 9 for Automan.app, in build/ffmpeg
make adb            # Automan's own adb for Automan.app, in build/adb (needs CMake)
make companion      # the APK of Automan on the phone (Android SDK and JDK needed)
make e2e            # a binary with MyGo's automation socket, for UI checks
scripts/smoke.sh    # the fake gateway, automan devices and a task through automan mcp
make dist           # a dry run of a release, in dist/<version>/ (docs/RELEASING.md)
```

`go run ./cmd/automan --fake` runs the app with two scripted phones (a payment to approve, a blocked banking app, a password field), so it needs no phone.

Tests that need a real phone use the `device` build tag; see [docs/WORKING.md](docs/WORKING.md). `go run ./scripts/secretcheck` checks by hand that unlocking asks you (Touch ID, Windows Hello). `AUTOMAN_FFMPEG_APP=build/automan/darwin-arm64/Automan.app go test -run TestPackagedFFmpeg ./internal/video/` checks that the app decodes with its own FFmpeg; given the folder of an unpacked Windows or Linux package, it checks that package's.

CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) builds, vets and tests on Linux and Windows, builds and vets on macOS, runs `scripts/smoke.sh` on all three, packages for Linux and Windows, and on Linux opens the window under Xvfb and captures it through the automation socket. It runs for `main`, pull requests, by hand, and the platform session's `claude/platform-*` branches.

## Code layout

```text
cmd/automan/                    app, daemon and MCP shim in one binary
internal/screen/              the screen format agents read
internal/driver/              driver interfaces; android/ and ios/ implement them
internal/gateway/             sessions, leases, the action pipeline, the client API
internal/policy/, approval/   rules and approvals
internal/history/             task history (SQLite)
internal/mcp/                 the MCP server
internal/api/                 the local socket for agents and clients
internal/demo/                scripted fake phones
internal/update/              new versions: the feed, checks, the swap, What's new
internal/egress/              the network proxy of Automan's requests to the internet
internal/video/, ui/          the desktop client (MyGo native UI, FFmpeg decoding)
internal/telemetry/           usage statistics, crash reports and feedback
worker/                       the Cloudflare Worker that receives usage statistics and crash reports
android/companion/            Automan on the phone, the app for the phone (Kotlin)
scripts/                      device locks and an MCP call script for checks
docs/                         design, agent guide, MCP reference and notes
```

## Documents

- [Acceptance checklist](docs/ACCEPTANCE.md)
- [Design](docs/DESIGN.md)
- [Agent guide (SKILL.md)](docs/SKILL.md) and [MCP reference](docs/mcp.md)
- [Phones away from home](docs/away-from-home.md)
- [Working on Automan](docs/WORKING.md)
- [Usage statistics, crash reports and feedback](docs/TELEMETRY.md)
- Notes: [integration](docs/notes/integration.md), [gateway](docs/notes/gateway.md), [Android](docs/notes/android.md), [Automan on the phone](docs/notes/companion.md), [iOS](docs/notes/ios.md), [client](docs/notes/client.md), [updates](docs/notes/updates.md), [telemetry](docs/notes/telemetry.md), [app logs](docs/notes/app-logs.md)
- [Changelog](CHANGELOG.md)

## Community

Ask questions, share what your agent does on your phone and follow development on [Discord](https://discord.gg/S27b7SHjng). Bugs and feature requests are welcome as GitHub issues; Help › Send Feedback… in Automan opens one with diagnostics filled in.

## License

Apache-2.0
