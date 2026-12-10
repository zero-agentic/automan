# Changelog

What changed for people in each release of Automan, newest first. Versions are semver, MAJOR.MINOR.PATCH, starting at 0.0.1. Notes wait under "Unreleased" until the next release takes them; see [docs/RELEASING.md](docs/RELEASING.md).

## Unreleased

- Send task's Planner is gone. To split work over phones, ask Automan in All phones: it starts tasks and proposes batch tasks.
- An agent definition no longer has a kind: one that names the phone extension works on a phone, and one without it works in All phones' box, which offers it beside Automan's own. A definition file with `kind:` is refused.
- Every conversation and batch task has a folder of its own, deleted with it.
- Automan keeps everything in one folder, `~/.automan`, on macOS, Windows and Linux.
- Your old data stays where it was and is not moved: add your phones, their PINs and your model keys again, and restart the agents that use Automan. A notice in the sidebar says where the old data is.
- PINs and model keys are files in `~/.automan`. Unlocking asks for no Touch ID, Windows Hello or password. Programs and agents on this computer can read these files.
- Model keys are kept in `auth.json` in pi's format; a key may be `!command` (its output) or hold `$VAR`.
- `--fake` keeps a home of its own, `~/.automan/fake`.
- Automan on the phone (Android and iPhone) keeps its data in a new place and does not carry the old over: Activity, Memory and the default mode start empty, and on Android scheduled tasks, the background screen and agents on this phone are set up again. Your API keys stay. A notice on the task screen says so once.
- An agent definition's `tools:` now filters every tool its extensions give it: left out, the agent has them all; a list of only `-name` entries takes those away; any other list names exactly the tools it has, `skill` and `finish` included.
- iPhone: on a web page that iOS accessibility stops answering (a heavy page, or one playing a video), reads now show the text in a picture of the screen, even when Automan cannot tell which app is in front, instead of failing; Automan no longer reads such a phone many times a second while it records a task.
- Automan in All phones hands tasks to your phones itself: one, several at once, or a chain where each task gets what the one before found. A task for a busy phone waits until the phone is free. The conversation shows each task as it goes and what the tasks cost.
- In Rules mode Automan asks once before it starts tasks on phones, listing each phone and its task. Auto and Full access start them without asking; Read only never starts any.
- A batch task Automan proposes can install an app first, clear its data after each row, run failed rows again and keep to chosen apps.
- Automan on a phone can read and write files in its folder and use your datasets. In Rules and Auto it asks before it changes a file outside its folder or deletes a dataset, and the question shows on that phone's page.
- Every agent reads `~/.automan/AGENTS.md` and `~/.automan/APPEND_SYSTEM.md` when you write them, as pi does; `SYSTEM.md` is not read.
- An agent definition's prompt no longer takes `{{rules}}`: Automan adds its phone rules to every agent that works on a phone.
- Settings › Agents: a definition's form has checkboxes for files, datasets, handing tasks to phones and batch tasks.
- On a phone's page, the message box attaches files and long pasted text when the phone's agent has the file or dataset tools, as in All phones. The thread shows the files each message carried, and the agent's file and dataset steps among its steps on the phone.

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
