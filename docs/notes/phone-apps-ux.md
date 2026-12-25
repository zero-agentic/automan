# Automan on the phone: one experience on iPhone and Android

The design Automan's iPhone app (`apps/ios/app`, [iphone-app.md](iphone-app.md)) and its Android app (`apps/android/companion`, [android-app.md](android-app.md)) both follow. Each app keeps its platform's conventions (SwiftUI lists and sheets on the iPhone, Material-style cards drawn by `Look` on Android); the structure, the states and the words are the same.

## Names

| Where | Name |
| --- | --- |
| Home screen, the app's title, Android's settings and dialogs | **Automan** on both (Automan (dev) for Android's debug build) |
| Desktop Automan, when it speaks of the app | **Automan on the phone**; **Automan on the iPhone** or **Automan on {phone}** where it must say which (「手机上的 Automan」「iPhone 上的 Automan」, 「スマホの Automan」「iPhone の Automan」) |

Bundle and package ids, `automanctl helper install`, `connection: helper` and the Go names keep their old names. Automan Helper stays the name of the older iOS runner where desktop Automan means that one.

Android has one launcher entry, Automan, which opens the task screen, as does the service's settings link in Android's Accessibility settings; the debug page is reached with `am start -n <package>/app.automan.companion.MainActivity`.

## One structure

```
┌───────────────────────────────┐
│ Automan                 🕘  ⚙   │  title; Activity and Settings
├───────────────────────────────┤
│ [status card]                 │  at most one: set up / not ready /
│                               │  computer / running / ended
├───────────────────────────────┤
│ [request card]                │  iPhone: in the app (and a notification);
│                               │  Android: over other apps, and above
│                               │  the box on Automan's screen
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
| Running | A task runs | Automan is working on it (a green dot) | The task; steps, cost, time (a request has its own card below) | None on the card: Stop is in the message box, which sends the task a message ("Add or change instructions…", Send now, or Send when done from a long press on Send); the messages Automan has not read yet wait above it, with Edit queued ([The message box](#the-message-box)) |
| Ended | The last task ended and was not dismissed | Done / Stopped / Couldn't finish / Couldn't start, with the end's color | The model's summary or why; the task; what it used | Dismiss. When it can go on (`continuable`), the message box continues it ("Tell Automan what to do next…", Continue: the same task carries on, its limits counted anew), with New task beside "Continue: <task>"; else the box is a new task's |

**The data moved.** Above the status card, once after the update that moved the core's data (`state.old_home`): Automan's data moved, what was not carried over, that the API keys stay, and Dismiss (`old_home_told`).

### The request card

An approval or a handoff the task waits for, as desktop Automan's card (`apps/desktop/ui/rightpanel.go`, `needCard`), with no sentence that explains:

- **First line**: a dot and what it asks, Needs your approval in amber or Automan asks you to use the phone in the accent; on the right the time it has left, Denies in … or Ends in …, counting down each second, when the need has `deadline_ms`.
- **Then** the title, and one line of context: the detail, the app (unless the detail names it) and the rule, joined with " · ". The core leaves out of the detail what the screen shows already: the agent (Automan) and the task's words (`phoneDetail`, `internal/standalone/state.go`).
- **An approval**: Deny and Allow, side by side and as wide. Allow allows this time; where the need has `allow_task`, a caret joined to Allow opens Allow this time only and Allow for this task. On the iPhone Allow asks for Face ID or the passcode.
- **A handoff**: Done only. Nothing on the phone declines a handoff any more; the gateway still closes one as denied when its time runs out, so the step's words for a declined handoff stay.
- **Where**: on the iPhone, a section of the task screen under the status card. On Android, the card over other apps (`Overlays`), hidden while the task screen is in front, where the same card sits right above the box (`NeedCard`), and the requests that are not the task's own, as another agent's After Stop, are listed at the top. Over other apps the caret opens its choices inside the card, not in a menu window of its own, which the agent could see and touch.

### Setup steps

| | iPhone | Android |
| --- | --- | --- |
| 1 | Pair Automan with this iPhone (Pair: on iOS 27 in Settings with a code; older: from a computer) | Turn on Automan in Accessibility settings (with the restricted-settings hint from Android 13) |
| 2 | Turn on Automan's VPN (Turn on) | — |
| last | Choose the AI model and add its API key (Add an API key, or Choose a model once the key is saved) | the same |
| after | — | Keep Automan running (battery, autostart): a card of its own once set up, with Later |

### Words

Both apps use desktop Automan's words (`apps/desktop/cmd/automan/locales`: `ask*`, `needs*`, `activity*`):

| Thing | Words |
| --- | --- |
| Tasks that ended | Activity |
| A running task | Automan is working on it · 3 steps · US$0.01 · 12 s |
| How a task ended | Done / Stopped / Couldn't finish (+ the limit it reached) |
| A request card's first line | Needs your approval (amber), Denies in 52 s / Automan asks you to use the phone (the accent), Ends in 14 min 05 s |
| An approval | Deny / Allow; the caret beside Allow, More ways to allow: Allow this time only / Allow for this task |
| A handoff | Done |
| The box while a request waits | Tell Automan what to do instead… (sends Deny) / Reply to Automan… (sends Done) |
| Live Activity | Waiting for you / Automan is working on it |
| The model's settings | Service / API address |
| The permission mode | Default mode |
| The phone's section | This iPhone (Android: This phone) |

### Settings

The same sections in the same order: **AI model** (Service, API key, Model, API address) · **Limits** (steps, time, cost per task) · **Default mode** (the four permission modes, each with what asks in it; [Permission modes](#permission-modes)) · **This phone** (iPhone: the VPN and where the core runs; Android: the accessibility service, battery, autostart, App info) · **About** (the version; Android: Check for updates).

### Activity

The tasks that ended, newest first, grouped by day (Today, Yesterday, then the date), 20 at a time with Show more. A row: the task (two lines), how it ended in a word in its color (Done green, Stopped grey, the rest amber), its time and what it used. A task opens with its words, the end card and its steps. Both cores answer the same `history` command (standalone's `PastTask`). Neither app has search. On the iPhone a task's words and steps can be selected and copied, and a swipe on a row deletes the task, with its steps, screenshots and recordings, as Delete in desktop Automan's Activity does (the core's `history_delete`, `Core.DeleteTask`; a task that still runs stays). Android's core answers `history_delete` too, but its Activity has no Delete yet.

### Look

Desktop Automan's palette on both: the accent `#5450D6` (dark `#9895FF`), green for done and running, amber for what waits for the person, red only for Stop and errors. The status card is the one tinted card on the screen; the rest is grouped rows. On the iPhone, an inset-grouped list with the status card as its first section; on Android, `Look`'s cards and groups.

Automan's mark, the app icon's artwork (`assets/icon/automan-ios-1024.png`, Android's launcher layers), stands before the title Automan on the task screen, in a rounded square, on both apps; the other screens keep a plain title. On the iPhone it sits in the large title from iOS 26 (`TitleWithMark`, the `largeTitle` toolbar placement); once the list scrolls, the inline title is the word alone. Before iOS 26 the mark leads the bar above the large title. On Android `Look.header(…, mark = true)` draws the launcher icon's two layers (`Look.mark`) in the same shape whatever mask the launcher uses. The iPhone app's icon (`AppIcon`) and mark (`AutomanMark`) are in `App/Assets.xcassets`, which the kit desktop Automan builds from carries. The Live Activity, the Dynamic Island and Android's pill keep their state icons (a hand, amber while Automan waits); the word Automan and the app's icon say whose they are.

On Android the pill (Working · …, Waiting for you) floats over other apps only: while Automan's own screen is in front it hides, so that it never covers the title or Stop (`Overlays.windowsChanged`, from the service's window events). The iPhone has no pill; the Live Activity and the Dynamic Island show the same, with Stop.

On the iPhone the Simulator runs no packet tunnel, so a debug build launched with `-automanDemo <scenario>` shows canned states and talks to no core (`App/Demo.swift`; the scenarios are in [apps/ios/README.md](../../apps/ios/README.md)). Add `-AppleLanguages "(zh-Hans)"` for Chinese; the canned tasks follow the language.

## Desktop Automan

Desktop Automan names the apps as the Names table says, in its three languages, in the words the person reads (the passcode step, Switching to Automan on the iPhone) and in the words only agents and logs read (the drivers' errors, MCP tool descriptions and results, `automanctl`, [mcp.md](../mcp.md), [ios.md](ios.md)), with WebDriverAgent named where it matters. `ios.md` keeps its old anchors (`#installing-automan-for-iphone`, `#when-automan-for-iphones-signature-runs-out`, `#through-the-webdriveragent-helper`) for the links that use them. The connection value `helper` in `phone_connect` and the setup step `install_helper` keep their names.

It tells people that the app can do tasks by itself, where they look, without nagging (`apps/desktop/ui/phonetasks.go`):

- **The phone's sidebar**: a card, Automan on the phone can work by itself, with what to do on the phone, How to set it up (the README's [Automan on the phone](../../README.md#automan-on-the-phone), or the Chinese README's) and Got it. It shows for a real phone that is connected and free: on Android once Automan's app is installed and the companion card has nothing to say, on an iPhone always, with Install Automan on the iPhone on a Mac with Xcode. Got it puts it away for every phone, for good (`phone_tasks_seen` in `update.json`). Since the card waits for a connected phone, a new person sees it after their first connection.
- **Settings › Phones**: each real phone has a row, Tasks on the phone, with the same words and links (an Android phone once Automan's app is on it).
- **An iPhone without the app**: on iOS 27 left on Automatic it connects through CoreDevice, and the card and the row offer Install Automan on the iPhone; on a phone set to Automan on the iPhone, or below iOS 27, the phone needs setup and its page and checkup offer the same install.

## Messages and Continue

Both apps, on the core's `steer`, `clear_queue`, `take_returned` and `continue` commands ([standalone-phone.md](standalone-phone.md#queued-messages)), through the message box (below), as desktop Automan's box after pi's editor ([agent-tools.md](agent-tools.md) T12):

- **While Automan works**, Send (Send now) sends a message with Automan's next request; a long press on Send opens the ways to send, Send now and Send when done, which waits until Automan would stop. Messages Automan has not read yet wait above the box, one row each, "Send now · …" or "Send when done · …" with their tags, those sent now first, and Edit queued under them. No per-message Edit or Withdraw.
- **Edit queued** takes them back into the box: their words, a blank line apart, before what it holds, their pictures after its own (at most 4), on Android the screen chip when one asked about the screen. The field takes the focus.
- **Stop** gives them back the same way: when the state shows `agent.returned`, the app takes them (`take_returned`) into the box, without raising the keyboard. A message the task ended under stays in the box for Continue.
- **Once it ended and can go on** (`agent.continuable`; not while Automan on a computer holds the phone): the box continues the task, with words, pictures or (Android) the screen; a task that ended keeps no message queued. Continue reads the key of the service the task runs on (`agent.key_name`), not the one Settings shows now, and leaves Automan's screen as Start does.
- Once read, a message is a step, "You said: “…”" (marked with a speech bubble in the accent color).
- While Automan's own screen is in front, the gateway refuses the agent's steps on it: a message sent from the task screen is read at the next request, and the agent acts once the person leaves.

## Quick entries

Reaching Automan's own agent without opening Automan first, after Mika's pill:

- **Android**: an optional floating button (double tap: ask about this screen; long press: the same by voice; tap: open Automan), Share to Automan for text, links and pictures, two Quick Settings tiles (New task, Floating button), the phone's digital assistant app, and a mic in the box ([android-app.md](android-app.md#quick-entries-the-floating-button-share-to-automan-the-tiles-and-the-assistant)).
- **iPhone**: a mic in the box (Apple's speech recognition, on the phone where it can) and New Task in Automan for Shortcuts and Siri, which can carry the share sheet's text or link. No Share extension and no "this screen" ([iphone-app.md](iphone-app.md#quick-entries) says why).
- **Desktop Automan**: About the screen in Ask Automan starts a task about what the phone shows now (with an empty box: "Explain what the phone shows."). No voice button: MyGo has no speech API, and the OS has its own dictation (the Fn key, or Edit › Start Dictation), which types into text fields that take the system's text input; whether Ask Automan's box takes it was not checked.

## The message box

Decision (owner): one message box, pinned to the bottom of the task screen, for a new task, a message while the task runs, and Continue. Its details follow desktop Automan's box (`apps/desktop/ui/composer.go`).

- **Pinned**: the box sits at the bottom, above the keyboard when it shows; the status card, the request card (iPhone), Steps and Activity scroll above it. It shows whenever the person can send something: Automan is ready and set up, or a task runs, or a task ended and can go on.
- **One box, three modes**: a new task ("What should Automan do on this phone?", Start), a message while the task runs ("Add or change instructions…", Send), and Continue ("Tell Automan what to do next…", Continue). The old task box under an ended task is gone: there is never more than one box.
- **Continue or a new task**: while an ended task can go on, a strip above the box says it continues the task ("Continue: <task>") with New task at its end, which dismisses the ended task as the ended card's Dismiss does; the box is then a new task's.
- **Inside the box**, top to bottom: what goes with the message (pictures as thumbnails, Android's current screen as a chip, the iPhone's shared text from Shortcuts as a chip), each with its remove button; the field, 1 to 6 lines; the toolbar.
- **The toolbar**, left to right as on the desktop: Attach (a paper clip; the iPhone opens the photo library, Android its sheet with Pictures and Current screen); Reasoning (a bulb with the level's tag on its top right corner, L / M / H / XH / MX, none for Off; a menu of the model's levels with what each does); a thin divider; the model chip (the model's name and a chevron; it opens the model sheet); the context meter (a ring and the share; tapping it shows the tokens used of the window and what the number is based on); then, at the end, the mic while the box is empty and dictation is there, else Send. Send is a rounded square in the accent color with an arrow up, gray when it cannot send; its accessible name says Start, Send now or Continue.
- **Before a task starts** the model chip and Reasoning choose for the next task, as Settings › Model does, and write the same settings; while a task runs or before it continues they change that task, as the model sheet did.
- **The model sheet** lists the models and, at its end, the numbers the box used to show beside it: the context used of the window, the limit a task has, and today's use. The box shows none of these lines.
- **Messages waiting** sit in a card right above the box while the task runs, one row each with Send now or Send when done before it, and Edit queued at the end; with more than fit, the card scrolls (at most about a third of the screen). Desktop puts them inside its box; on a phone the card keeps the box small.
- **Errors** of the box (a refused message, dictation's problems) show right under the field, inside the box.
- **Stop and the ways to send** (decision, owner, after pi's web composer, `apps/p2/plugins/chat/web.tsx`, `Composer`): while a task runs, Send's place holds Stop, a round button in the box's ink with a square, which stops the task; once the box holds something, Send (Send now) comes beside it. A long press on Send opens Send now and Send when done. The running card has no Stop of its own.
- **While a request waits** (the task runs and the core has a need), the box answers it, as desktop Automan's does (`modeAnswer`, `modeDone`): for an approval, "Tell Automan what to do instead…", and Send (named Deny) denies it with the words as the reason; for a handoff, "Reply to Automan…", and Send (named Done) answers Done with the words as the note (`decide` with `note`). It holds only the field, Stop while it is empty and Send once it has words: no pictures, Reasoning, mode, model or meter. Its words are apart from the task's message, which waits in its own draft, and go when another request comes. On the iPhone, Done asks for Face ID or the passcode as the card's does.
- **Built** on both apps, with their deviations: [iphone-app.md](iphone-app.md#the-message-box), [android-app.md](android-app.md#the-message-box).

## Permission modes

Both apps, as desktop Automan's mode button ([DESIGN.md](../DESIGN.md#permission-modes)); the cores default to Auto:

- **The mode button** sits in the box's toolbar after Reasoning: an eye (Read only), a shield with a check (Rules), a bolt (Auto), a shield with a warning (Full access, in amber). Its menu lists the four modes, each with what asks in it; the checked one says Following while nobody chose a mode for the task, and once one is chosen, Follow the default goes back to the default (its name at the menu's foot).
- **A new task's** mode belongs to the box's draft: `start` carries it (`mode`, empty to follow the default) and the draft follows the default again once the task started. **A running or ended task's** changes through `task_mode`, from its next action; `task_mode` with an empty mode follows the default again.
- **Settings › Default mode** sends `mode`; Full access asks to confirm first and then shows an amber line under the choices.
- The state's `mode` is the default and `ask_rules` the number of ask rules; the agent's `mode` and `mode_set` the task's. The Rules line counts the ask rules.

