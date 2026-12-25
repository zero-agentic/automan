# Changelog

What changed for people in each release of Automan, newest first. Versions are semver, MAJOR.MINOR.PATCH, starting at 0.0.1. Notes wait under "Unreleased" until the next release takes them; when a release has many entries or breaking changes, group them under `#### Breaking`, `#### Features`, `#### Improvements`, and `#### Fixes` (omit empty groups). See [docs/RELEASING.md](docs/RELEASING.md).

## 0.1.3 (2026-12-25)

#### Breaking

- The web mirror and the approvals page in the browser are replaced by the web console: Settings › Phones › Web console, or `automan daemon --console` (replacing `--mirror`). No links, tokens or passkeys: a browser on this computer opens http://localhost:7466; devices signed in to Tailscale as you open this computer's tailnet address over HTTPS, once HTTPS certificates are on for your tailnet in Tailscale's admin console (Settings has a button that opens that page; the first certificate takes about a minute, and the console works on this computer meanwhile); with **Devices on the local network too** (or `--console-lan`), any device on the same network opens it without saying who it is, after the browser's warning about the certificate the first time.
- Stop now holds until you allow the agent back, however long ago it was. When a stopped agent wants the phone again, Automan asks you, naming the task you stopped and when; if you deny or don't answer, it can't ask again for at least 10 minutes. It covers the tasks an agent hands Automan too, and remote agents, which used to come back by themselves after 10 minutes. Continuing a stopped task yourself needs no approval, and a new conversation of an agent on this computer is not held, as before.
- Ask Automan's default model is now Claude Opus 5.6, at the price of Opus 5.5, for everyone who has not chosen one. Anthropic requires 30-day data retention for it: an organization with zero data retention gets an error and can choose Opus 5.5 in Settings.

#### Features

- Web console: a wall of every phone's live screen, sorted by what needs you, with groups, a status filter and tile sizes. Select phones to stop them, add them to a group, tag them or send them a task. A phone's drawer shows it live and takes your taps, Back, Home and Recents, with take over, hand back, stop, unlock, battery and its recent steps; double-click for a big view. An iPhone's tile stays on its last picture while it idles, as on the desktop.
- Web console: Needs you, with approvals merged as on the desktop (allow some of the phones, or all; payments one phone at a time), handoffs, unlocking, held rows and rows to check, countdowns and keyboard answers (⏎, ⌫, ↑↓). What only the computer answers (an agent's first connection, opening a blocked app) is listed as such.
- Web console: tasks with their progress, rows and results; start, edit or discard a proposed task, pause, resume, stop, retry rows, change how many phones work at once, take a phone out, write results back to the dataset and export CSV. Send a task to phones, or a group, each phone doing it or a row per data row.
- Web console: the assistant of all phones, with its plans and the tasks it hands out, new chats, history, messages to a running chat and Stop. Its box is the desktop's: pictures, files and long pasted text (drop or paste them too), skills, reasoning, permission mode, agent, model with prices, and how much of the context is used.
- Web console: flows (outline and run), schedules (change who a flow or template schedule goes to, pause, run now), datasets (table and CSV) and Activity (search and CSV).
- A phone an agent uses can watch the console in its own browser but change nothing there, so the agent cannot answer its own approvals.
- Android phones whose screen lock is Swipe need no PIN in Automan: tasks open the lock by themselves, scheduled ones too, and you unlock the phone from the computer with one click.
- Ask Automan offers Claude Opus 5.6 and Sonnet 5.6, newer GPT, Gemini, Qwen and GLM models with their prices, and Rapid-MLX, a model server for Macs with Apple silicon.
- Agents can double- or triple-tap (`phone_tap` with `count`), as one quick gesture.
- Agents can save the report of a task they handed Automan (`phone_task_export`), with its steps and screenshots, for up to a day after it ended.
- Virtual iPhones that vphone 3 runs on your Mac show up beside your real iPhones.
- **Use away from home** offers **Enter address…** when Tailscale runs on the computer but Automan can't see it on the phone, for Android phones that run Tailscale without Android's VPN. Not tried with such an app on a phone yet.

#### Improvements

- Approvals on the computer, in the web console and on Android phones take no click for half a second after they come up or move, and keys answer only the approval you went to, so a click or Return meant for something else no longer answers one you have not read.
- A scheduled task whose time comes up while Automan is still connecting to the phone waits up to 3 minutes for it instead of being skipped.
- When a phone drops off for a moment, Ask Automan waits for it, looks at the screen again and goes on.
- Agents that connect while Automan is still opening a phone or an iOS Simulator wait for it, and the list of phones says which are Simulators or emulators.
- Automan and Appium can use the same iOS Simulator at the same time, and Automan starts its Simulator helper again when it stops. The helper is built again once after this update, which takes about a minute.
- Memory keeps everyday notes with numbers, such as a payday, a metro line or a budget.
- Activity shows all the tasks Automan keeps, not only the newest 200, and Tab passes the list in one step.
- Automan notifies you every time an agent waits for you to unlock a phone, and takes the notification back once it is unlocked. On GNOME, approvals send a notification too, as other windows can cover them.
- Linux: quit Automan from its window with Ctrl+Q or File › Quit.

#### Fixes

- A flow proposed by the assistant (rpa_propose), and a flow schedule, now bring back what its agent steps collect, as a flow run from its panel does.
- Editing a flow schedule keeps its flow and phones instead of turning it into a task schedule.
- Automan asks before every way an agent can press a pay button: a swipe or drag that stays on it, Enter or a space while it has the focus, and text typed while nothing has the focus. More pay, install and call buttons are recognized in Chinese, Japanese and English, and signing out beside a price is no longer taken for a payment.
- One-time codes in parentheses or under more names, and login codes and tokens inside links and nested JSON in network traffic, are hidden from agents.
- The cost shown for OpenAI's models, and the cost limit, include what OpenAI charges for writing its prompt cache.
- If Automan cannot read its settings file, it keeps the whole history and shares no usage statistics, instead of deleting activity older than 30 days.
- iPhone typing works in apps whose fields let go of the cursor when the on-screen keyboard hides, and in apps that ignore pasted text.
- iPhone: swipes that start near an edge go home or back, unlocking wakes a dark screen first, an accessibility service that stops answering is restarted once before you are asked to restart the phone, and Automan says when a VPN on the iPhone may be why no picture comes.
- Android: taps land in the right place after folding or unfolding and on phones that send a smaller picture than their screen, a rotation set while the screen is read stays, and sliders are read with their value.
- A phone setting an agent was changing when you stopped the task is put back too.
- When you watch a task's recording, the outline is around what the agent acted on. Smaller recordings made before this update show no outline.
- Dragging a paused recording's timeline stops on the picture at that time, also after the phone was turned.
- Exporting a long history no longer leaves out screenshots, and deleting old activity no longer keeps agents waiting after Automan starts.
- Web console: a phone that sends its HEVC video settings in separate pieces is shown instead of staying blank.

## 0.1.2 (2026-12-17)

#### Features

- Settings › Phones › Add new Android phones automatically (on by default). Turn it off and an Android phone or emulator Automan hasn't used waits in the list as a new phone until you choose Use: Automan installs nothing on it, changes nothing on it and lets no agent use it. Phones used before, and emulators started from Add phone, connect as before.
- iPhone: agents can fold a foldable iPhone (iPhone Duo, iOS 27) with `phone_device` `fold` (closed, half open, open), and RPA device steps can too. Automan follows the phone to the screen in use as it folds, whoever folds it.
- iPhone and iPad on iOS 27: turning the screen works without Automan on the iPhone where the phone supports it, for agents and for Rotate in the ⋯ menu.
- What's new on the update card shows the notes of every release since the version you run, not only the newest.
- iPhone app: swipe a task in Activity to delete it with its steps, screenshots and recordings, and touch and hold a task's words to select and copy them.

#### Improvements

- Settings › Phones lists the phones, with a search and filters (All, iPhone, Android, Offline), beside the one chosen. All phones sets defaults for every phone (Work in the background, Read network traffic, Connection, Live picture while idle) and shows which phones are set on their own, to put back on the default one by one or all together; new phones follow the defaults from the start. A phone's own settings are on three tabs (Unlock, Screen and tasks, Connection), and the tab stays as you go from phone to phone. After this update every phone follows the defaults until you set it again.
- Settings › Advanced › Network proxy: Test connection reaches Ask Automan's model and GitHub the way the proxy setting routes them, and shows how long each took or why it failed.
- An approval no longer comes twice on the computer, as the floating approval card and a notification that covered it: the card alone shows it.
- Android: opening an app by name and showing app names no longer wait while Automan reads the phone's app list again.
- iPhone: while the accessibility service does not answer, Automan asks it at most every 15 seconds and answers the reads in between at once, instead of making the agent wait seconds for each; the words name the iPad on an iPad.
- iPhone: the count of silent screen reads carries across reconnections, so the advice to restart the iPhone shows up even if the phone reconnected meanwhile; when an agent's first look at a phone fails, it is told the phone stays with its task.

#### Fixes

- iPhone: a tap is not sent when a notification banner sliding in covers its target, and a tap at the top of the screen waits once when the banner check cannot tell; a tap that brings another app to the front says which app came up and returns uncertain, and the status bar's ◀ back link is named when it may have taken a tap.
- Android: taps that open a permission dialog, the share sheet or the photo picker, or a button that closes its app, no longer come back as uncertain or stop a batch.
- iPad in landscape: elements on the Home Screen, Dock, App Library and system alerts show where they really are.
- iPhone and iPad mirror: no black strip at the right and bottom, and an iPad's rounded corners no longer cut into its status bar.
- Installing Automan on an iPhone with a paid Apple developer team gets the full app with its own VPN instead of the lite one; installing an iPhone app from a `.app` path ending in a slash works.
- Unlock without asking works on phones such as the Galaxy Z Flip4, whose touchscreen sends a key of its own when the phone wakes.
- Android: with Route over the cable during tasks, a phone keeps its web when its connection drops for a moment or moves to Wi-Fi, and a phone that stops answering no longer stalls Read network traffic; a dual-stack phone on Wi-Fi is reached at its new address at once.
- Android: the background screen no longer sticks when its Wireless debugging connection closes; listing the phone's Automan folder no longer hangs on a folder the phone refuses to read; an install interrupted by the phone going offline leaves no APK copy behind.
- Network traffic agents read no longer shows a token in a link's fragment, nor a credential after "Bearer" on the next line or after a tab; Nano payment links (`nano:`, `xrb:`) ask under Payments.
- Files an agent copies to the phone are refused when one is swapped for a link while it is copied.
- A one-time schedule on a day the clocks go forward at midnight runs on that day; an approval withdrawn before you answered keeps no waiting time instead of a negative one; update and traffic sizes just under the next unit show in that unit (1.0 MB, not 1024 KB).
- `automan app` with a word it does not take stops with its usage; pairing errors from an iPhone no longer cut a character in half.

## 0.1.1 (2026-12-15)

#### Features

- RPA: save a phone procedure as a flow that runs the same way each time, on one phone or over a dataset's rows: preflight checks, ordered steps with their checks, and a teardown that cleans up however the steps ended. Rules, blocked apps and approvals apply at every step. A flow file that does not read shows in the list with why, to show in Finder or delete, and the other flows still list. The list filters scheduled flows and those to fix, shows each flow's last runs, and has a menu on ⋯ and on a right click (edit, trial, schedule, copy, YAML, delete); picked flows are copied or deleted together, and deleting asks first, naming the schedules that go with them. Run opens the run panel; a trial is in the menu.
- RPA editor: an instruction list with a command library, drag and drop (ops move across groups), a searchable command palette (⇧↩), a right-click menu, keyboard shortcuts, undo and redo, and a problems tab that jumps to the field. Edits save as you go; an unfinished flow saves too, and runs wait until its problems are fixed.
- RPA variables: write `{{name}}` in any instruction text, with `{{` completion; click a variable to see where its value comes from, jump to its uses or rename it. The run panel gives each variable a dataset column or a fixed value.
- New flow: describe it in one sentence, pick a finished conversation, or start blank. The platform follows the conversation's phone, or the description when it names iPhone or Android.
- `phone_batch` steps can stop, clear and uninstall apps (`tool: app`), asking first as `phone_app` does; a batch result gives each step's outcome.
- RPA runs: a step, or a check, that finds the phone locked waits for it to be unlocked, on the phone or from the computer, and goes on where it stopped. Jobs in Auto or Full access start rows on locked phones. A row's drawer shows its whole run as a timeline under a summary of how it ended, how long it took and what it cost, with each step's time, AI steps and wait for an unlock; the run dims behind it, and a click there closes it.
- Auto now unlocks a locked phone with its saved PIN, as Full access does, scheduled runs included, while Unlock from this computer is on.
- MCP: `phone_rpa_list` lists saved flows, and `phone_rpa_run` starts one and returns a task id at once; follow it with `phone_task_wait`, `phone_task_status`, `phone_task_cancel` and `phone_task_list`. A flow needs a model only when it has agent steps, hands a mismatch to the agent, or checks the screen by picture.

#### Improvements

- Conversations: messages waiting for the agent show in a tray above the box, each marked to be read next or when it is done, to edit or take back one by one or all together.
- Conversations: a message read during a run cuts the run there. The steps before it fold into one line of what it did and how long it took, a run opened stays open, and the run goes on under the message.
- Stop is a solid red button in the send button's shape.

#### Fixes

- iPhone: find a paired iPhone on its own Personal Hotspot even when its mDNS records never arrive, and point to System Settings › Privacy & Security › Local Network in Checkup when macOS blocks local network access.
- iPhone: read the process list asynchronously with a 30 s fallback so a slow process list no longer stalls every screen read.
- iPhone: check SpringBoard overlays before tapping so a newly arrived notification banner or alert does not swallow a tap aimed underneath it.
- iPhone: warn the agent from the second consecutive failed silent accessibility read to wait ~15 s instead of retrying in a loop, without breaking OCR-only fallback reads.
- iPhone: tell the agent to tap the on-screen keyboard's keys when an app's field loses focus as the virtual keyboard attaches.
- Android: remember IP addresses entered via Connect by IP so phones reconnect automatically after restarts (without turning off `adb tcpip` started by another computer when removed), and wait for the phone's Allow prompt instead of failing immediately on first IP or Tailscale connection.
- Android phone app: treat an off or dozing screen as locked (`device_locked`), show active local MCP agents on Automan's own screens with Stop while hiding the floating button and pausing new tasks, and let on-phone schedules wait up to 15 minutes for an active local agent.
- Gateway & Driver: refuse `NaN` locations; promote rounded sizes just below the next unit (e.g. `1 MB` instead of `1000 KB`, `1 TB` instead of `1000 GB`); keep swiping in `phone_batch` `until` until off-screen rows without bounds scroll into view; approve all pending cards of a new agent when one is allowed; mark pictures from an ended video stream as `end` rather than `quiet`; redact `task=` and non-email Tailscale logins in feedback logs.
- Rules: treat long editor text (> 2 lines or > 120 characters) in an accessibility label as content rather than a credential field name and explain why a field matched; reject unknown YAML fields in `rules.yaml` and `apps.yaml` instead of silently ignoring them.
- Schedules: skip a schedule waiting on another running schedule as `busy` after 15 minutes rather than `not_running`, and count the 15-minute wait of a late schedule from when Automan finds it.
- MCP, Operator & CLI: prevent a nil `Tasks` panic in `phone_task_steer` and `phone_task_wait` if Automan's window closes mid-call; wait for cancellation to finish in `phone_task_cancel` before replying; show approved steps in `automan task` and name unknown subcommands in usage errors.
- Tasks: Write back shows on a task page opened before the task list has loaded.
- Conversations and datasets: the message box opens two lines tall again; the horizontal scroll bar no longer covers a dataset's last row, and New row adds an empty row without choosing a cell.

## 0.1.0 (2026-12-13)

#### Breaking

- Send task's Planner is removed.
- Agent definitions have no kind; a definition file with `kind:` is refused.
- Agent definitions no longer take `{{rules}}`.
- All data is in `~/.automan` on macOS, Windows and Linux.
- Old data is not moved; a one-time notice shows where it is.
- PINs and model keys are files in `~/.automan`, readable by programs and agents on this computer. Unlocking asks for no Touch ID, Windows Hello or password.
- Model keys are in `auth.json`, with `!command` and `$VAR` values.
- `--fake` uses `~/.automan/fake`.
- Automan on Android and iPhone keeps its data in a new place; old data is not carried over; API keys stay.

#### Features

- Every conversation and batch task has its own folder.
- An agent definition's `tools:` filters all its tools; without `tools:`, all are on.
- Automan in All phones starts tasks on phones: one, several at once, or a chain. A task for a busy phone waits; Stop all cancels it. The conversation shows each task and the total cost.
- Rules mode asks before Automan starts or steers tasks on phones. Auto and Full access do not ask; Read only starts none.
- Proposed batch tasks can install an app, clear app data after each row, retry failed rows and keep to chosen apps.
- Automan on a phone reads and writes files and uses datasets. In Rules and Auto, changes outside its folder and dataset deletions ask, on that phone's page.
- Every agent reads `~/.automan/AGENTS.md` and `~/.automan/APPEND_SYSTEM.md`.
- Settings › Agents: checkboxes for files, datasets, tasks on phones and batch tasks.
- A phone's page attaches files and long pasted text. The thread shows attachments and file and dataset steps.
- Datasets: edit cells in place by double-clicking, pressing Enter or F2, or typing directly (including IME input); Tab and Shift+Tab move across columns in visual order, the separate edit bar is gone, and selection follows rows through sort, insert and delete.
- WebP image attachments now show thumbnails in the message box.

#### Improvements

- iPhone: on pages where iOS accessibility stops answering, reads show the text of a picture of the screen. No repeated reads while recording.
- Datasets: the table fills the page.
- Desktop UI rebuilt on MyGo 1.0: 8-phone wall CPU drops 28%, rapid page switching is 1.7× faster with 40% lower P95 latency, 300-row dataset tables use 73% less idle CPU and 7% less memory, and idle and live-mirror CPU and wakeups drop noticeably.
- Switching languages now updates open screens in place without losing your scroll position or form inputs.
- Wi-Fi pairing code now uses a six-box code input.

#### Fixes

- Activity replay now advances past the first step during automatic playback and keeps focus on the playback buttons while stepping.
- Needs you: when a multi-phone approval card shrinks to one remaining request, Allow and Deny now answer that remaining request instead of the already-cleared first one.
- Datasets: reloading a table after an external or background change now clears stale row selections instead of leaving broken toolbar actions.
- Phone window: Keep on top stays visible at the default width while a task runs, and choosing a phone connection from Checkup opens Settings › Phones directly.

## 0.0.6 (2026-12-10)

- The phone page is calmer: what the agent is doing sits in a small chip in the header instead of a card over the phone. Take over shows only while the agent works; when it asks you to do something, there is only Done, and touching the screen takes over by itself.
- Requests are cards just above the message box: Deny, or Allow with a menu for the rest of the task or always. To deny and say why, type it in the box and send; to reply when the agent hands you the phone, type and send instead of Done.
- Needs you merges the same request across a task's phones into one card with Deny all and Allow all; payments are still answered phone by phone. Filters show one task at a time.
- When a task's agent asks you to do the same thing on several phones, One by one opens each phone in turn and moves to the next once you're done.
- All phones marks each phone that needs you with a label on its screen, and the header counts what waits for you; a task's page shows it in one line.
- In Full access, a locked phone with a saved PIN unlocks itself without Touch ID, scheduled runs included; a PIN the phone refuses is never entered again.
- In Full access, agents see one-time codes on the screen, in notifications and in screenshots; history still keeps them hidden.
- Automan on the phone (Android and iPhone) shows requests the same way: Deny, or Allow with a menu for the rest of the task; when Automan asks you to do something, only Done. Type in the box to deny with a reason or to reply.
- Android: agents on the phone itself, such as Claude Code in Termux, can use Automan: Settings › Agents on this phone. Off by default; each new agent asks you first.
- Android 16 and later: tasks can run on a background screen without Wireless debugging, shown in Android's own small window, once you grant one permission from a computer. Take over moves the app to your screen.
- iPhone: the keyboard is recognized on numbers, symbols and emoji layouts.
- Agents' commands are found in the newest Node version that nvm or fnm installed, also where newer nvm and fnm keep them.
- A step that starts with a character such as 你 or Ä is no longer garbled in a list of steps.

## 0.0.5 (2026-12-09)

- A cost under a cent now reads <US$0.01 instead of US$0.00.

## 0.0.4 (2026-12-09)

- While an agent that handed you the phone is gone (for example `claude -p` exited), Automan now says "Claude Code left" instead of showing it as working; hand back and it continues when it returns.

## 0.0.3 (2026-12-09)

- In Rules mode, your Messages rule now also asks before an agent taps a chat app's Send button, not only before it presses Enter.

## 0.0.2 (2026-12-09)

- Automan now sends anonymous usage statistics and crash reports, to help make it better; Settings › Privacy turns them off and shows what is shared.

## 0.0.1 (2026-12-09)

#### New

- Pinky is now Automan, with a new name and icon. Versions start over at 0.0.1 and an installed Pinky is not updated: install Automan and Automan for Android anew.
- Chat thread beside each phone: your messages, agents' messages, each run with its steps and Automan's replies, with one message box to start, steer or continue a conversation.
- Message box toolbar: attach pictures or the current screen to any message, choose the conversation's skills, model and reasoning level, and see context usage, task limits and today's use.
- Switch the model or provider mid-conversation; the thread marks where you switched.
- Reasoning levels: Off, Low, Medium, High, and Extra high or Max where the model supports them.
- Replies and thinking stream as the model writes them; each step keeps its thinking folded beneath it.
- Automatic context compaction: long tasks summarize earlier steps and continue, keeping what was done on the phone and your own words.
- Settings › Providers: API keys, model lists, per-model switches and prices including cache reads and writes, and any OpenAI- or Anthropic-compatible service.
- Model settings from earlier builds are not carried over: choose models again in Settings › Agents. Saved API keys are kept.
- Skills: import, write, edit and switch skills on or off; use one in a task with /skill:name.
- Agent definitions: custom agents for Ask Automan with their own instructions, tools, model, limits and skills.
- Send task, in Tasks: one instruction on every phone, on the rows of a dataset, or split by a planner; output fields come back as text, numbers, yes or no and pictures, and Write back puts them in the dataset, with Undo. Retries, Pause, Resume, Stop and exports.
- Datasets: import CSV, TSV, JSON or Excel, paste with Smart parse, or edit in the app. A column's header opens its menu (kind, sort, insert, delete); rows have a menu on their number and on right-click, for several rows at once, with Undo; an edit bar shows a cell's whole text; double-click edits a cell. Every cell is plain text.
- All phones: a wall of tiles in three sizes, groups and tags, and a toolbar for the phones you select (Add to group, Add tag, Install app). Each tile shows the row it runs and how many wait. Automan sits beside the wall: ask it without picking a phone; it reads files and datasets, runs tasks on phones and proposes batch tasks that start from their card.
- Batch authorization: tasks that install apps or clear app data ask once with Authorize and start; manage authorizations in Settings › Safety.
- Templates and schedules: save a task as a template and run it on a schedule on chosen phones or a group.
- Needs you, in the sidebar, gathers what every task and phone waits for, with similar approvals answered together. A row that needs you while nobody watches is held for 30 minutes and you are notified.
- Automan asks before it overwrites a file or deletes data, and shows the change line by line.
- Take over, Done and Hand back read the same everywhere; hand back from the message box with an optional note.
- While Automan works, Stop takes Send's place, and Send appears once you type: Send now (↩) is read after the current step, Send when done (⌥⌘↩, or right-click Send) when Automan would stop. Waiting messages show above the box; ⌥↑ edits them and Stop puts yours back in the box. Esc stops.
- Enter sends; Shift+Enter and Option+Enter break the line. Drag the message box's top edge to make it taller or shorter; double-click it to go back.
- Automan's replies show their formatting: headings, bold, lists, code, quotes, tables and links.
- Hide and show the right panel with the button in the header.
- Agents can leave a message for when the task would stop (`deliver_as: follow_up`, `automanctl task steer -follow-up`).
- phone_app can clear an app's data, with your approval each time.
- Settings › Advanced › Network proxy: system proxy, no proxy, or your own HTTP or SOCKS5 proxy with optional sign-in.
- iPhone behind a VPN with Include All Networks on: screenshots replace the live video and input keeps working; Try the live video again rechecks at once. On a Mac with the iPhone on a cable, Show over USB shows it live through USB screen capture.
- Tasks running when Automan closed or crashed show as Interrupted and can be continued.
- Permission modes: Read only, Rules, Auto or Full access. Choose one per chat in the message box, per agent in Settings › Agents, and the default in Settings › Safety › Default mode. Auto is the default.
- Settings › Safety › Default mode replaces "When should agents ask you?" and Read-only mode; Add common rule adds ask rules for messages, deletions, installs and links, calls and settings changes, which apply in Rules.
- Steps that ran without asking because of the mode say so in the thread, Activity, the task card and exports.
- A task an agent hands to Automan never runs looser than that agent's mode.
- New task and batch tasks have a Mode.
- Watch-only access is gone: you set an agent's apps and its mode.
- phone_batch steps can decide by the screen: find an element by its text, run a step only when a text shows or a switch is on, swipe until a text shows, and wait inside the batch.
- Add phone › Android › Connect by IP address connects a phone whose adb already listens on the network, such as from a virtual machine without USB.
- Restart adb server… on a phone's page and in Add phone, for when another program's adb server can't reach phones on the network.
- Use away from home can be set up through Tailscale at the port Wireless debugging shows, from a computer that is never on the phone's network.
- Settings › Agents: Remove an agent, and New token makes a new agent token for remote agents. A Tailscale Funnel address is marked as public.
- Phones Automan has seen stay on the list after a restart, offline, with when they were last connected.

#### Automan on the phone

- Permission mode in the message box and Default mode in Settings, with the number of your ask rules.
- One message box above the keyboard to start, steer and continue tasks, with pictures (and the current screen on Android), reasoning level, model and context usage.
- The task screen shows the task's model and reasoning level; tap to switch, also to another service.
- The task screen and Activity show context usage and where earlier steps were summarized.
- Replies stream as they are written, with thinking folded above them.
- Settings adds Reasoning level next to the model; the model sheet shows context used, the task's limit and today's use.
- While a task runs, Stop takes Send's place; long-press Send for Send when done. Unread messages show above the box with Edit queued, and Stop puts them back in the box.
- Automan's replies show their formatting; their links open web pages and mail only.

#### Improved

- Automan sends no usage statistics or crash reports for now; Settings › Privacy says so.
- iOS 27 and later: a tap that opens or closes a page ends about 0.6 s after the screen stops changing (previously up to 1.5 s), and some swipes and slow drags no longer wait the full 3 s.
- iOS 27 and later: taps and typing on screens that never stop changing, such as video, end after about 1.5 s with `settle: live`.
- iPhone over Wi-Fi: screen reads no longer wait 2.5 s while part of the screen keeps moving.
- Rows partly covered by bars or floating buttons show agents only their tappable part, on iPhone and Android.
- iOS's own keyboard is recognized in more apps.
- Automan on the iPhone and iOS Simulators: no duplicate menu items or buttons, no web page elements under menus or sheets, launching apps show their first screen, and links opened while Safari isn't running show the page.
- Text recognition drops lines that repeat a label and icons misread as characters.
- Read-only tasks can type into WeChat's search box on iPhone; message fields in chat apps are no longer treated as search boxes.
- Agents are told to prefer a tool that does a step directly, such as an app's own MCP server, over the phone.
- iOS 27 and later: a developer disk image mounted by another tool is replaced; Add phone explains what to do when something still blocks it.
- iOS 27 and later: Checkup and feedback reports say whether the live video reached the computer.
- With Settings › Phones › Restart device service without a password on, agents wait for an iPhone Automan is reconnecting over Wi-Fi.
- Android: a background display that closes by itself is reopened at the agent's next step.
- The model menu shows each model's picture input, reasoning, context window and prices; conversations show their context usage, with details on hover or click.
- Continued conversations stay one task in Activity, across restarts, with a recording per run; a phone's conversation list includes conversations that ended before reaching the phone.
- Messages sent while Automan works can be edited or withdrawn until read, and are kept across restarts.
- Agents can no longer post into a conversation you continued unless allowed to use your phones.
- Interrupted model responses are retried; Claude's step notes show a summary of its thinking.
- Kimi costs are counted in dollars; GPT-6.2 Astra, GLM-5.4 and Qwen 4 Max are recognized.
- Settings: Connected, Definitions and Skills tabs in Settings › Agents, shorter descriptions, clearer segmented controls, and Edit rules file opens in Automan with highlighting.
- Logs record slow iPhone screen reads by stage and screen orientation mismatches; feedback diagnostics omit app IDs and short IPv6 addresses.
- Saved PNG screenshots carry an sRGB tag.
- A conversation that fails to open offers Try again; Copy shows a check mark after copying.
- `automan decide` validates the decision; `automan decide` and `automan helper` exit with status 2 on usage errors.
- When the model finishes in the same step as other actions, those actions run and the task goes on; a message sent while a task is finishing is read before it ends.
- A task no longer shows as waiting while you hold the phone, and a hand-back the agent has not heard yet reaches it with your note.
- Automan starts a task on a locked phone with nothing on it, and unlocks it or asks you to.
- Answer approvals in the browser shows held rows and the file changes Automan asks about.
- The downloads include NOTICE.txt with the licenses of the open-source code Automan uses.
- Automan on the phone signed with another key is no longer reinstalled by itself: the phone's page asks first, as a reinstall deletes the app's data, and a newer build from elsewhere is left as it is.
- Android: when an agent hands the phone to you, its apps move from the background display to the phone's own screen.
- Text read from the screen's pixels (OCR) is read in the phone's own language first.
- iPhone: reads, app launches and steps no longer wait for the app list, screenshots or the inspector.
- An agent you allowed once is remembered, and its first connection and handoffs wait 5 minutes for you.
- Checking a model no longer calls a refused request (403) a wrong key, and a firewall's page shows its title instead of its markup.

#### Fixed

- Adding a phone to a running batch task no longer sometimes skips that phone's row.
- On Windows, saving a dataset that changed after you opened it is refused again instead of overwriting the change.
- Read only no longer lets Send, Delete and similar buttons through when no rule asks about them, including ones shown only as text on web pages.
- iPhone apps in landscape on a phone that reports portrait: the screen is read as the app shows it, and taps and swipes are refused until the phone is upright.
- Colors on some Android phones, including the Xiaomi Mi 10 Pro.
- Screenshots taken from the video stream being slightly darker.
- Android 11 and later: pictures copied to the Automan folder not appearing in the gallery right away.
- iPhone on Windows: screen reads and app launches failing once after an idle connection dropped.
- Agents occasionally told an iPhone was offline as it came back over Wi-Fi.
- Shortened non-English text ending in a garbled character.
- Continuing a task that reached its time limit just before an action.
- Windows: deleting a goal batch task as it ended left its conversation behind.
- Import… and New skill in Settings › Agents › Skills overflowing a narrow window.
- Android: on-phone mode stays on when Automan updates the phone's app.
- Android: the first unlock after the phone restarts is left to you; Unlock without asking no longer fails there.
- iPhone: reads after leaving a heavy web page, complete reads of heavy web pages, and the phone staying slow after Automan let it rest.
- iPhone: taps by ref next to AssistiveTouch's button.
- Screenshots and phone_connect answer within the call's time.
- Read only can type into Proton Mail's search box.
- An iPad locked on Wi-Fi asks you to unlock the iPad, not the iPhone.
- Installing Automan on the iPhone finds phones Xcode lists without details.
- automan.log records the app's update and failure lines, and why a phone connected over the network does not show up.
