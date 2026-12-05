# Automan on the phone: one experience on iPhone and Android

Started on 2026-11-13. Automan's iPhone app (`ios/app`, [iphone-app.md](iphone-app.md)) and its Android app (`android/companion`, [android-app.md](android-app.md)) grew apart: different screens, words and states for the same things. This note is the design both now follow, and what was built for it. Each app keeps its platform's conventions (SwiftUI lists and sheets on the iPhone, Material-style cards drawn by `Look` on Android); the structure, the states and the words are the same.

## Names

| Where | Name |
| --- | --- |
| Home screen, the app's title, Android's settings and dialogs | **Automan** on both (Automan (dev) for Android's debug build) |
| Desktop Automan, when it speaks of the app | **Automan on the phone**; **Automan on the iPhone** or **Automan on {phone}** where it must say which (「手机上的 Automan」「iPhone 上的 Automan」, 「スマホの Automan」「iPhone の Automan」) |
| Before | Automan for iPhone, Automan for Android (「iPhone 版 Automan」「Android 版 Automan」), and Android's second launcher entry, Automan tasks |

Bundle and package ids, `automanctl helper install`, `connection: helper` and the Go names do not change. Automan Helper stays the name of the older iOS runner where desktop Automan means that one.

Android had two launcher entries in debug builds (the debug page and Automan tasks) and only the debug page in releases. Now both builds have one, Automan, which opens the task screen, and the service's settings link in Android's Accessibility settings opens the task screen too; the debug page is reached with `am start -n <package>/app.automan.companion.MainActivity`.

## One structure

```
┌───────────────────────────────┐
│ Automan                 🕘  ⚙   │  title; Activity and Settings
├───────────────────────────────┤
│ [status card]                 │  at most one: set up / not ready /
│                               │  computer / running / ended
├───────────────────────────────┤
│ [Automan asks]                  │  iPhone: in the app (and a notification);
│                               │  Android: the card over other apps
├───────────────────────────────┤
│ STEPS                         │  the task shown above
│ ✓ Open Calculator             │
├───────────────────────────────┤
│ ACTIVITY                      │  five latest tasks that ended,
│ Work out 12 × 34   Done       │  Show all
│                               │  (all of the above scrolls)
├───────────────────────────────┤
│ [messages waiting]            │  pinned to the bottom, over the
│ ┌───────────────────────────┐ │  keyboard: the message box
│ │ ▢▢ pictures, screen        │ │
│ │ What should Automan do…   │ │
│ │ 📎 💡ᴹ │ Claude Opus 5.5 ▾ ◔18% 🎤/↑│
│ └───────────────────────────┘ │
└───────────────────────────────┘
```

### The status card's states

One set of states, in this order of precedence; the card shows the first that holds.

| State | When | Title | Body | Actions |
| --- | --- | --- | --- | --- |
| Set up | A setup step is left | Set up Automan | The steps, numbered, done ones ticked, the next one with its button | The next step's button |
| Not ready | Set up, but the phone cannot be reached | Starting Automan… / Automan can't reach this phone | What to do | (iPhone: Turn on, when the VPN is off) |
| Computer | Automan on a computer holds the phone | Automan on your computer is using this phone | Its task; "You can start a task here when it's done." (iPhone adds Pause connection) | Stop, when the computer's claim can be stopped |
| Running | A task runs | Automan is working on it (a green dot) | The task; steps, cost, time; "Waiting for you: …" in amber while an approval waits | Stop. The message box sends the task a message ("Add or change instructions…", Send); the messages Automan has not read yet wait above it, each with Edit and Withdraw ([The message box](#the-message-box-2026-12-05)) |
| Ended | The last task ended and was not dismissed | Done / Stopped / Couldn't finish / Couldn't start, with the end's color | The model's summary or why; the task; what it used | Dismiss. When it can go on (`continuable`), the message box continues it ("Tell Automan what to do next…", Continue: the same task carries on, its limits counted anew), with the messages Automan never read above it and New task beside "Continue: <task>"; else the box is a new task's |

### Setup steps

| | iPhone | Android |
| --- | --- | --- |
| 1 | Pair Automan with this iPhone (Pair: on iOS 27 in Settings with a code; older: from a computer) | Turn on Automan in Accessibility settings (with the restricted-settings hint from Android 13) |
| 2 | Turn on Automan's VPN (Turn on) | — |
| last | Choose the AI model and add its API key (Add an API key, or Choose a model once the key is saved) | the same |
| after | — | Keep Automan running (battery, autostart): a card of its own once set up, with Later |

### Words

Both apps use desktop Automan's words (`cmd/automan/locales`: `ask*`, `needs*`, `activity*`), which the Android app had already. The iPhone app's own words changed to them:

| Was (iPhone) | Now (both) |
| --- | --- |
| History | Activity |
| Working · 3 steps · 12 s · $0.01 | Automan is working on it · 3 steps · US$0.01 · 12 s |
| Automan finished / Automan stopped / Automan could not do it / Automan reached its limit | Done / Stopped / Couldn't finish (+ the limit it reached) |
| Allow once / Allow for task / Deny | Allow / Allow for this task / Deny |
| Done, hand back / Decline | Done / Decline |
| Automan waits for you / Automan is working (Live Activity) | Waiting for you / Automan is working on it |
| Provider / Address | Service / API address |
| Ask me before | When should Automan ask you? |
| Connection | This iPhone (Android: This phone) |

### Settings

The same sections in the same order: **AI model** (Service, API key, Model, API address) · **Limits** (steps, time, cost per task) · **When should Automan ask you?** (three choices, each with what it means) · **This phone** (iPhone: the VPN and where the core runs; Android: the accessibility service, battery, autostart, App info) · **About** (the version; Android: Check for updates).

### Activity

The tasks that ended, newest first, grouped by day (Today, Yesterday, then the date), 20 at a time with Show more. A row: the task (two lines), how it ended in a word in its color (Done green, Stopped grey, the rest amber), its time and what it used. A task opens with its words, the end card and its steps. Both cores answer the same `history` command (standalone's `PastTask`): the iPhone's core used the gateway's history without the agent's end; it now answers as Android's does. The iPhone's search went with it (neither app has search now).

### Look

Desktop Automan's palette on both: the accent `#5450D6` (dark `#9895FF`), green for done and running, amber for what waits for the person, red only for Stop and errors. The status card is the one tinted card on the screen; the rest is grouped rows. On the iPhone, an inset-grouped list with the status card as its first section; on Android, `Look`'s cards and groups.

Automan's mark, the app icon's artwork (`assets/icon/automan-ios-1024.png`, Android's launcher layers), stands before the title Automan on the task screen, in a rounded square, on both apps; the other screens keep a plain title. On the iPhone it sits in the large title from iOS 26 (`TitleWithMark`, the `largeTitle` toolbar placement); once the list scrolls, the inline title is the word alone. Before iOS 26 the mark leads the bar above the large title. On Android `Look.header(…, mark = true)` draws the launcher icon's two layers (`Look.mark`) in the same shape whatever mask the launcher uses. The iPhone app had no icon of its own before 2026-11-13, so the home screen, its notifications and its Live Activity showed a blank one; `App/Assets.xcassets` now holds it (`AppIcon`) and the mark (`AutomanMark`), and the kit desktop Automan builds from carries them. Android's launcher and notification icons were already Automan's. The Live Activity, the Dynamic Island and Android's pill keep their state icons (a hand, amber while Automan waits); the word Automan and the app's icon say whose they are.

On Android the pill (Working · …, Waiting for you) floats over other apps only: while Automan's own screen is in front it hides, so that it never covers the title or Stop (`Overlays.windowsChanged`, from the service's window events). The iPhone has no pill; the Live Activity and the Dynamic Island show the same, with Stop.

## Desktop Automan

Desktop Automan names the apps as the Names table says, in its three languages, and the gateway's words that the person reads (the passcode step, Switching to Automan on the iPhone) changed with them; the UI still matches the older words from a gateway that says them. Words only agents and logs read (the drivers' errors, MCP tool descriptions and results, `automanctl`, the docs in `docs/mcp.md` and `docs/notes/ios.md`) say Automan on the iPhone and Automan on the phone too, with WebDriverAgent named where it matters; `docs/notes/ios.md` keeps its old anchors (`#installing-automan-for-iphone`, `#when-automan-for-iphones-signature-runs-out`, `#through-the-webdriveragent-helper`) for the links that use them. The connection value `helper` in `phone_connect` and the setup step `install_helper` keep their names.

It tells people that the app can do tasks by itself, where they look, without nagging (`ui/phonetasks.go`):

- **The phone's sidebar**: a card, Automan on the phone can work by itself, with what to do on the phone, How to set it up (the README's [Automan on the phone](../../README.md#automan-on-the-phone), or the Chinese README's) and Got it. It shows for a real phone that is connected and free: on Android once Automan's app is installed and the companion card has nothing to say, on an iPhone always, with Install Automan on the iPhone on a Mac with Xcode. Got it puts it away for every phone, for good (`phone_tasks_seen` in `update.json`). Since the card waits for a connected phone, a new person sees it after their first connection.
- **Settings › Phones**: each real phone has a row, Tasks on the phone, with the same words and links (an Android phone once Automan's app is on it).
- **An iPhone without the app**, such as the iPhone 13 mini after its lite build was uninstalled on 2026-11-12: on iOS 27 left on Automatic it still connects through CoreDevice, and the card and the row offer Install Automan on the iPhone; on a phone set to Automan on the iPhone, or below iOS 27, the phone needs setup and its page and checkup offer the same install, as before.

## What was built (2026-11-13)

- **Android** (`claude/platform-phone-apps`): one launcher entry in every build, on-phone mode in release builds too (`on_phone_ui` true everywhere), the setup card with numbered steps, icon buttons for Activity and Settings, the tinted running and computer cards, the footer under the task box, and the pill hidden over Automan's own screen.
- **iPhone**: the screens rewritten to this note: `ContentView` (the status card, Automan asks, the task box with the model and the limit, Steps, Activity), `ActivityView` (by day, 20 at a time, a past task with its steps), `SettingsView` (the five sections), `TaskSettings` (the model's choices and the limits, sent with each start as Android sends them) and `Look`/`Palette` (desktop Automan's colors, shared with the Live Activity). The string catalog has every new word in English, Chinese and Japanese, with the Android app's translations.
- **Desktop Automan**: the names in its three locales and the gateway's words, the card and the row above, and the README's section on Automan on the phone (English and Chinese).
- **Looking at the iPhone's screens**: the Simulator runs no packet tunnel, so a debug build launched with `-automanDemo <scenario>` (`setup`, `model`, `ready`, `running`, `asks`, `ended`, `computer`, `steer`, `continue`) shows canned states and talks to no core (`App/Demo.swift`). Add `-AppleLanguages "(zh-Hans)"` for Chinese; the canned tasks follow the language.

## Messages and Continue (2026-11-13)

Both apps, on the core's `steer`, `withdraw` and `continue` commands ([builtin-agent.md](builtin-agent.md#messages-and-continue)):

- **While Automan works**, under the status card: the person's messages Automan has not read yet, oldest first, each with "Automan reads this at its next step", Edit and Withdraw; then a one-line field "Add or change instructions…" with Send (Return sends). Edit is a dialog on Android and inline on the iPhone; saving it empty withdraws. A message Automan read meanwhile says "Automan has already read it."; one the task ended under moves to Continue's field.
- **Once it ended and can go on** (`agent.continuable`; not while Automan on a computer holds the phone): the unread messages under "Automan didn't read these before the task ended. Continue to send them.", then "Tell Automan what to do next…" with Continue, enabled with text or with messages waiting. Continue reads the key of the service the task runs on (`agent.key_name`), not the one Settings shows now, and leaves Automan's screen as Start does. The task box for a new task stays below (since 2026-12-05 one box does both: [The message box](#the-message-box-2026-12-05)).
- Once read, a message is a step, "You said: “…”" (the iPhone marks it with a speech bubble in the accent color).
- While Automan's own screen is in front, the gateway refuses the agent's steps on it, as before: a message sent from the task screen is read at the next request, and the agent acts once the person leaves.
- Checked: Android's unit tests (`SteeringTest`) and debug build; the iPhone's simulator build and its `steer` and `continue` demo scenarios in English, Chinese and Japanese. Not yet tried on a phone or with a real core end to end.

## Quick entries (2026-11-13)

Reaching Automan's own agent without opening Automan first, after Mika's pill:

- **Android**: an optional floating button (double tap: ask about this screen; long press: the same by voice; tap: open Automan), Share to Automan for text, links and pictures, two Quick Settings tiles (New task, Floating button), and a mic in the task box. See android-app.md, "Quick entries".
- **iPhone**: a mic in the task box (Apple's speech recognition, on the phone where it can) and New Task in Automan for Shortcuts and Siri, which can carry the share sheet's text or link. No Share extension and no "this screen"; iphone-app.md, "Quick entries", says why.
- **Desktop Automan**: About the screen in Ask Automan starts a task about what the phone shows now (with an empty box: "Explain what the phone shows."). No voice button: MyGo has no speech API, and the OS has its own dictation (the Fn key, or Edit › Start Dictation), which types into text fields that take the system's text input; whether Ask Automan's box takes it was not checked.

## The message box (2026-12-05)

The owner chose option A of [mockups/mobile-composer.html](mockups/mobile-composer.html): one message box, pinned to the bottom of the task screen, for a new task, a message while the task runs, and Continue. Its details follow desktop Automan's box (`ui/composer.go`).

- **Pinned**: the box sits at the bottom, above the keyboard when it shows; the status card, Automan asks, Steps and Activity scroll above it. It shows whenever the person can send something: Automan is ready and set up, or a task runs, or a task ended and can go on.
- **One box, three modes**: a new task ("What should Automan do on this phone?", Start), a message while the task runs ("Add or change instructions…", Send), and Continue ("Tell Automan what to do next…", Continue). The old task box under an ended task is gone: there is never more than one box.
- **Continue or a new task**: while an ended task can go on, a strip above the box says it continues the task ("Continue: <task>") with New task at its end, which dismisses the ended task as the ended card's Dismiss does; the box is then a new task's.
- **Inside the box**, top to bottom: what goes with the message (pictures as thumbnails, Android's current screen as a chip, the iPhone's shared text from Shortcuts as a chip), each with its remove button; the field, 1 to 6 lines; the toolbar.
- **The toolbar**, left to right as on the desktop: Attach (a paper clip; the iPhone opens the photo library, Android its sheet with Pictures and Current screen); Reasoning (a bulb with the level's tag on its top right corner, L / M / H / XH / MX, none for Off; a menu of the model's levels with what each does); a thin divider; the model chip (the model's name and a chevron; it opens the model sheet); the context meter (a ring and the share; tapping it shows the tokens used of the window and what the number is based on); then, at the end, the mic while the box is empty and dictation is there, else Send. Send is a rounded square in the accent color with an arrow up, gray when it cannot send; its accessible name says Start, Send or Continue.
- **Before a task starts** the model chip and Reasoning choose for the next task, as Settings › Model does, and write the same settings; while a task runs or before it continues they change that task, as the model sheet did.
- **The model sheet** lists the models and, at its end, the numbers the box used to show beside it: the context used of the window, the limit a task has, and today's use. The box shows none of these lines.
- **Messages waiting** for Automan's next step sit in a card right above the box, each with "Automan reads this at its next step", Edit and Withdraw; with more than fit, the card scrolls (at most about a third of the screen). Messages left unread when a task ended sit there too, under "Automan didn't read these before the task ended. Continue to send them."
- **Errors** of the box (a refused message, dictation's problems) show right under the field, inside the box.
- **Stop** stays on the running card, as on the desktop the box has none.
- **Built** on the iPhone on 2026-12-05, with its deviations: [iphone-app.md](iphone-app.md#the-message-box).
