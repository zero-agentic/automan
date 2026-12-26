# One conversation path, and `~/.automan`

Status: built on `feat/one-agent-home` (2026-12-10), all phases (H, A, B, P, O, C, D), reviewed and fixed; not merged to `main`, not released. Where the build departs from this plan, [As built](#as-built) says so.

This plan has two parts, and both follow pi:

1. **One conversation path.** The phone conversation and the assistant's conversation (today's *desk*) become one path, and the orchestrator merges into the assistant (§7). Every conversation then sees and uses the built-in tools its definition names (§1–§8). The phone conversation gets the file and dataset tools.
2. **One home folder.** Everything Automan keeps on the computer moves to one folder, `~/.automan`, as pi keeps everything in `~/.pi/agent` (§9–§13). This covers settings, secrets (phone PINs and lock-screen passcodes, model keys), datasets, skills, agents, sessions and the conversations' folders.

The two parts are independent, and each can ship alone (see [Phases](#phases)).

The plan builds on [agent-tools.md](agent-tools.md) (T1–T24), [harness.md](https://github.com/zero-agentic/harness/blob/main/docs/design.md) and [fleet-tasks.md](fleet-tasks.md). pi is read from the owner's clone at `~/workspace/github/pi`, at commit `b097416cc` (2026-12-10). In this note, `pi/` means `packages/coding-agent/src/`.

## Decisions (owner's, 2026-12-10)

| # | Decision |
| --- | --- |
| U1 | A phone conversation gets the **files** and **datasets** extensions. It does not get **subagent** or **jobs** (§7), so it does not start work on other phones. This is a hard rule: `checkExtensions` refuses `phone` together with either (U9). |
| U2 | **Every conversation has a folder**, which is its tools' `cwd` (§4). The rows of one batch task share the task's folder (U10). The phone page's composer attaches files and pasted tables, as the assistant's does. |
| U3 | It applies to **every operator run**: the phone page, the assistant's `subagent` calls, batch-task rows, schedules, and outside agents' tasks over MCP. The MCP case was confirmed after its risk was spelled out (§6). |
| U4 | **T6 is lifted.** The phone agent's system prompt is built pi's way, from its definition's body and the active tools' snippets and guidelines, as the assistant's is. Its goldens are re-recorded in a commit of their own. |
| U5 | **T9 stands:** no path boundary for the file tools, phone runs included. |
| U6 | A definition names its extensions. Custom definitions do not get new ones on their own. Settings › Agents offers files and datasets as checkboxes, and the built-in `operator.md` names them. |
| U7 | The phone agent takes pi's general rules (`buildRules`) with the built prompt, as the assistant does. |
| U8 | The split between the assistant and the phone conversation goes: one registry, one start path, one prompt builder, one compose, one compaction. What differs between them is the definition and nothing else (§1–§5). |
| U9 | **`kind` goes from definitions.** Whether an agent needs a phone, where it shows (a phone's page, or All phones) and whether its replies are kept whole all follow from whether its extensions include `phone`. People can write their own agent without `phone`. |
| U10 | **A batch task's rows share one folder**, `workspaces/<job>/`, each writing into `out/<row>/`. Their system prompt stays one, so its cache is shared. Every other conversation has a folder of its own. |
| U11 | **One compaction for every conversation, pi's:** each session compacts itself, its tool results cut to 2,000 characters for the summary. Automan keeps two additions. The person's words (the newest 20, up to 2,000 characters each) and the steps they approved (the newest 50) stay verbatim, for every conversation. The phone extension fills pi's custom-instructions slot of the summary request with "Done on the phone (cannot be undone): never repeat these" (`pi/core/compaction/compaction.ts:706-718`). |
| U12 | **`~/.automan/AGENTS.md` and `APPEND_SYSTEM.md`** are read, for every agent, and both only add to the prompt. **`SYSTEM.md` is not read:** in pi it replaces the preamble and drops the tool list (`pi/core/system-prompt.ts:152-154`). Automan has two built-in agents and any the person writes, and each one's identity is its definition's body. There is no walk up from the `cwd`, since every `cwd` is inside the home. |
| H1 | **One home folder, `~/.automan`, on every system** (§9). It replaces Application Support on macOS, AppData on Windows, and the XDG folders on Linux. |
| H2 | **Secrets are files in the home, and the OS keychain is no longer used** (§11). Model credentials go in `auth.json`, in pi's exact format. Phone PINs and lock-screen passcodes go in `phones/pins.json`, and the traffic CA's key stays the file `traffic-ca.key`. Each file is 0600. |
| H3 | **The file tools may read `~/.automan`**, the secret files included, as T9 has it. Writes stay blocked there, except in the conversation's own folder. The owner chose this knowing that text injected on a phone's screen, or an outside agent's task, can lead the agent to every PIN and key. The Settings texts and `DESIGN.md` say so plainly (§11). |
| H4 | **`AUTOMAN_HOME` is for tests and development only.** People's data is always in `~/.automan`. A socket path too long is an error, and the error does not suggest the variable. |
| H5 | **`--fake` is a whole home of its own**, `~/.automan/fake`: its lock, socket, token, history and every operator store. It runs beside the real Automan, and the subcommands that talk to it take `--fake` too. |
| H6 | **`settings.json` is saved pi's way:** re-read, and only the keys that changed written back, so unknown keys survive. `providers.json` keeps its name, because its shape is Automan's, not pi's `models.json`. |
| H7 | **No migration, one notice.** Nothing reads or moves the old folders or keychain items. When an old folder exists, the first start says once where the data now lives, where the old data is, and that phones, PINs and keys are set again. An old Automan still running in the background is asked to quit through its old socket or pipe, as an app takes over from a daemon today (`apps/desktop/cmd/automan/running.go:63-70`). |
| H8 | `~/.agents/skills` is not read for now. |
| H9 | **No check of presence before a saved PIN is used**, on any system. Touch ID, the Windows password prompt and the Linux keyring's prompt go. A saved PIN unlocks the phone when Automan needs it. |
| U13 | **The orchestrator merges into the assistant** (§7). Send task's Planner option, `DistPlan`, the plan proposal, `orchRun`, `orchestrator.md`, `orch*.go` and the planner's job page (`apps/desktop/ui/orchestra.go`) go. Two built-in definitions remain: `assistant` and `operator`. Saved Planner templates and jobs are not migrated (H7). |
| U14 | **The assistant delegates with pi's `subagent` tool**, in pi's shape: `agent` and `task` for one, `tasks` for parallel, `chain` for a sequence with `{previous}` (`packages/coding-agent/examples/extensions/subagent/index.ts:597-606`). `phone` takes the place of pi's `cwd`. **It is asynchronous**, unlike pi's: it returns the tasks' ids at once. `subagent_status` lists this conversation's tasks. `subagent_wait` waits for one or more, and returns early when a task needs the person or the person writes. `subagent_steer` and `subagent_cancel` act on one task. They replace `task_run`, `task_status` and `task_wait`. A chain returns one id per step. |
| U15 | **The permission mode decides** whether starting work on phones asks. Rules mode asks once per `subagent` call, listing each phone and its task. Auto and Full access ask nothing. Read only refuses. This is a new rule: today `task_run` asks in no mode (`gate.go:198`, `internal/policy/tools.go:24-34`). A task never runs in a looser mode than the assistant's. The rule "work on several phones is proposed, never started" (`desk.md:23`) goes. |
| U16 | **A busy phone queues** the task until it is free, ahead of batch rows, as the orchestrator's tasks queue today (`orchsub.go:203`). Two tasks on the same phone in one `parallel` call run one after the other. |
| U17 | **No total budget per goal.** Each task has its limits and the assistant's turn has its own. The conversation shows what its tasks cost in total. |
| U18 | **`parallel` has no limit** on its tasks. pi's 8 tasks and 4 at once guard local processes (`index.ts:38-39`), and each phone already runs one task at a time. |
| U19 | **Removing the orchestrator ships with H and A**, as the first commit of A, so that the new home never holds Planner jobs, Planner templates or conversations of the old names. |
| N1 | **Names say what a thing is**, as pi's do (`AgentSession`, `subagent`, `parentSession`, `resolveAgent`), with no metaphors. *Desk* goes from code and docs. The main built-in definition is `assistant` (`agents/assistant.md`), after pi's "a coding assistant running inside pi" (`pi/core/system-prompt.ts:156`). In code, `assistantAgent` names the agent and a bare *assistant* means a model's reply. §8 lists the renames. |
| H10 | **The phones' core takes the same layout** in its sandbox, with no migration and the same one-time notice in the phone apps. The phone apps session builds it (phase P). |

## What exists

### Why the phone conversation cannot use the tools

The phone conversation and the desk (the assistant's conversation today) split in six places. pi has none of these splits.

| Split | Automan now | pi |
| --- | --- | --- |
| Registry | Three, each built by hand: the phone's `registry()` (`internal/operator/extensions.go:264`), the desk's `deskRegistry()` (`desk.go:104`) and the orchestrator's (`orch.go:260`). A table of allowed names per kind sits above them (`extensions.go:38-42`), and `checkExtensions` refuses any name outside it. | One tool registry per session, built from the extensions and the built-in tools (`pi/core/agent-session.ts:3719-3790`). |
| `cwd` | Only the desk has one. Being a desk *is* having a folder: `func (ru *run) desk() bool { return ru.folder != "" }` (`desk.go:43`). Only `deskOptions` sets `Cwd` (`desk.go:52`). | Every session has one (`pi/core/agent-session.ts:551`, `pi/core/sdk.ts:192`). The file tools are made for it (`:3845`). |
| System prompt | The phone agent's is forced (`prompt.go:58`, `systemPrompt`), so no tool's snippet or guideline reaches it. The desk's is built (`desk.go:77`, `harness/runtime/host.go:143-160`). | Built from the active tools' snippets and guidelines (`pi/core/agent-session.ts:1821-1847`). A forced prompt is an opaque escape hatch (`pi/core/system-prompt.ts:202`). |
| Which tools are on | A definition's `tools:` counts for operators and the orchestrator, each with its own list of names (`checkTool`, `definition.go:479-500`). The phone extension enforces it with `SetActiveTools` (`extensions.go:327`). | The host filters the registry (`pi/core/agent-session.ts:562`, `:3726`). Plan mode filters `getActiveTools()` (`examples/extensions/plan-mode/index.ts:110-116`). |
| Compose and compaction | Chosen per conversation: `compose` and `phoneSummary` for a phone (`runner.go:248-251`), `deskCompose` and `deskSummary` for the desk (`desk.go:52`). | One compaction for every session: tool results cut to 2,000 characters, then the model's summary (`pi/core/compaction/utils.ts:95`, `:150`). |
| Start | `startDesk` and `continueDesk` (`desk.go:262`, `:377`) sit beside `Start` and `continueRun`, although T19 says neither should exist (`agent-tools.md:359`). | One `prompt`. |

`ru.desk()` is read in 22 places in `internal/operator`, tests aside. Each one is a place where the split shows.

### Where Automan keeps its data

One function sets the roots: `api.DefaultDirs()` (`internal/api/dirs.go:45-85`). `AUTOMAN_HOME` is the only override, and it gives `$AUTOMAN_HOME/{config,data,run}`.

| Root | macOS | Windows | Linux |
| --- | --- | --- | --- |
| Config | `~/Library/Application Support/Automan` | `%APPDATA%\Automan` | `$XDG_CONFIG_HOME/automan` |
| Data | the same folder | `%LOCALAPPDATA%\Automan` | `$XDG_DATA_HOME/automan` |
| Run | the same folder | `%LOCALAPPDATA%\Automan`; the socket is a named pipe | `$XDG_RUNTIME_DIR/automan`, else `/run/user/<uid>`, else `~/.local/state` |
| Cache | `~/Library/Caches/Automan/adb` | `%LOCALAPPDATA%\Automan\adb` | `~/.cache/automan/adb` |

What each root holds:

- **Config:**
  - `settings.json` (`apps/desktop/cmd/automan/app.go:96`);
  - `rules.yaml` and `apps.yaml`;
  - `agent-token` (0600);
  - `providers.json` (`app.go:166`), which holds no keys;
  - `update.json`;
  - `network-phones.json`, `phone-identities.json` and `companion-manual-phones.json`.
- **Data:**
  - `automan.db` and `media/`, `recordings/` and `files/<phone>/`;
  - `transcripts/<yyyy-mm>/<id>.jsonl`, each with its `<id>.files/`;
  - `desk/<id>/`, `jobs/`, `datasets/`, `templates.json`, `memory.json`, `agents/`, `skills/`, `schedules.json`;
  - `model-usage.json` and `model-learned.json`;
  - `telemetry.json` and `crashes/`;
  - `automan.log`, `daemon.log` and `update.log`;
  - `updates/` and `automan.lock`;
  - the iOS helper's folders.
- **Secrets** are kept outside the folders, in the OS keychain (`internal/secret`), under the service `app.automan.desktop` (`secret.go:72`):
  - `pin:<device>`: a phone's PIN or lock-screen passcode;
  - `model-key:<service>`;
  - `traffic-ca-key`, on macOS only. Elsewhere the key is the file `traffic-ca.key` (0600).

  With no keychain, nothing can be saved at all (`system_stub.go:6`; Settings shows "unsupported").

Smaller problems:

- `agents/` holds both the definitions and the setup backups and `Automan.mcpb` (`internal/agents/setup.go:120`, `bundle.go:228`).
- `--fake` moves only the gateway's history; every operator store still uses the real data folder (`app.go:153-234`).
- `OwnDirs` (`app.go:232`) leaves out the run folder and the cache.
- No single doc maps the folders. `docs/notes/gateway.md:161` covers only part of them.
- `settings.json` is overwritten whole on each save (`app.go:410-420`). An update rolled back (`internal/update/swap.go:72-75`) saves once and drops the newer version's keys.
- The Settings page promises "Your PIN stays in your Mac's Keychain. Agents never see it." (`apps/desktop/cmd/automan/locales/en.json:8869`, `:8873`; `docs/DESIGN.md:80`, `:483`). H2 and H3 end that promise.
- v0.0.2–v0.0.6 are public releases on GitHub, and they auto-update.

### pi's home

From `pi/config.ts`, `pi/core/settings-manager.ts`, `pi/core/auth-storage.ts` and `pi/core/package-manager.ts`:

- **The root.**
  - `package.json` names the folder: `"piConfig": {"configDir": ".pi"}`. `APP_NAME` and `CONFIG_DIR_NAME` come from it (`pi/config.ts:602-611`).
  - `getAgentDir()` returns `$PI_CODING_AGENT_DIR` when set, else `join(homedir(), ".pi", "agent")` (`pi/config.ts:637-652`).
  - It is the same on every system, with no XDG and no AppData.
  - `--agent-dir` sets the variable at startup. The path is never cached when the module loads (`:627-636`).
- **What it holds.** Each path has a helper in `pi/config.ts:655-695`.
  - Settings and keys: `settings.json`, `auth.json`, `models.json`.
  - Folders: `themes/`, `prompts/`, `sessions/`, `skills/`, `extensions/`, `bin/` (tools pi downloads), `npm/` and `git/` (installed packages).
  - Instructions: `AGENTS.md`, `SYSTEM.md`, `APPEND_SYSTEM.md`.
  - Other files: `keybindings.json`, `trust.json`, `crashes.json`, `mcp.json` and `pi-debug.log`.
- **Sessions.** A session records its `cwd` in its header, and sessions are filed by working folder: `sessions/--<cwd with / \ : as ->--/<timestamp>_<id>.jsonl` (`pi/core/session-manager.ts:592-596`, `:1099-1100`). The folder can be moved by `--session-dir`, then `PI_CODING_AGENT_SESSION_DIR`, then the `sessionDir` setting.
- **Settings.**
  - Global settings merge deeply with a project's `.pi/settings.json`, and the project's value wins (`settings-manager.ts:67-84`, `:145`). Arrays are replaced.
  - Unknown keys are kept: a save writes back only the keys that changed, under `proper-lockfile` (`:199-247`, `:614-642`).
  - Old keys are migrated when the file loads (`:399-472`).
  - Writes are not atomic.
- **Secrets.**
  - `auth.json` is plain JSON keyed by provider, created 0600 in a 0700 folder and written under a lock (`auth-storage.ts:37`, `:71-157`).
  - pi uses no keychain.
  - A key may be `!command`, which runs a command whose stdout is the key, or `$VAR` (`pi/core/resolve-config-value.ts:88-151`).
  - A stored key owns its provider. The environment is used only when nothing is stored (`packages/ai/src/auth/resolve.ts:28-91`).
  - The file is a `Record<providerId, Credential>`, each credential tagged `api_key` (`key`, `env`) or `oauth`, and checked entry by entry (`auth-storage.ts:17`, `:230-253`; `packages/ai/src/auth/types.ts:17-37`). It re-reads the file by its revision before a change (`auth-storage.ts:409-410`).
- **Instructions.** `AGENTS.md` (or `CLAUDE.md`) from the agent dir, then one from each folder from the root down to the `cwd`. `SYSTEM.md` replaces the preamble and drops the tool list (`pi/core/system-prompt.ts:152-154`); `APPEND_SYSTEM.md` adds to the prompt (`pi/core/resource-loader.ts:262-310`, `:1253-1273`).
- **Compaction.** One way for every session: tool results are cut to 2,000 characters for the summary request, and the model writes the summary (`pi/core/compaction/utils.ts:95-150`). `session_before_compact` lets one extension replace the whole compaction (`pi/core/extensions/types.ts:1541-1544`).
- **Skills.** pi looks in this order, and the first skill of a name wins (`package-manager.ts:538-556`, `:2658-2825`; `skills.ts:438-459`):
  1. packages;
  2. the skills named in settings;
  3. the project's `.pi/skills`;
  4. `.agents/skills` in each folder from the `cwd` up to the git root;
  5. `~/.pi/agent/skills`;
  6. `~/.agents/skills`.


## Design: one conversation path

### 1. One registry (`internal/operator`)

- **One table of extensions, by name.** `extensions(s *stretch) map[string]extensions.Extension` replaces the phone's `registry()` (`extensions.go:264`), the desk's `deskRegistry()` (`desk.go:104`) and the orchestrator's map (`orch.go:260`).
- **Guards run on every stretch.** `protectedPaths`, `permissionGate` and `limits` are not named in definitions. The Runner puts them first on every stretch, so no definition can leave them out. Without this rule, a custom definition could name `files` without `protectedPaths`, and the agent could write `auth.json` (`gate.go:103-112`).
  - `permissionGate` also hides the tools that are not read-only while the mode is Read only. This moves out of `filesExtension` (`files.go:21-36`), so a definition with only `datasets` is filtered too.
- **What definitions name.** The others: `phone`, `guides`, `notes`, `memory`, `skills`, `finish`, `files`, `datasets`, `subagent` and `jobs`.
  - `extensionNames` keyed by kind goes (`extensions.go:38-42`).
  - `checkExtensions` refuses an unknown name, and `phone` with `subagent` or `jobs` (U1): an agent on a phone does not delegate.
- **What a Runner offers.** `files`, `datasets`, `subagent` and `jobs` are *capabilities*, and `Options.Extensions` lists those the embedder offers.
  - The desktop app offers all four.
  - The phones' core (`internal/standalone`) offers none: it has no datasets, and no phones to hand work to.
  - A capability the Runner does not offer is left out of the stretch, and the built prompt (§3) names only the tools that are there.
- **`kind` goes** (U9). `Definition.Kind`, `KindOperator`, `KindDesk`, `KindOrchestrator` and the `kind:` key of definition files go. What it decided now follows from the extensions. These places read it today:

  | Place | Becomes |
  | --- | --- |
  | which registry, prompt and stretch set-up (`operator.go:126`, `:145`, `deskStretch`) | one path for every definition |
  | the kind check (`operator.go:140-142`), `conversation.go:50`, `jobs.go:206`, `orchsub.go:148` | `phone` needs a device; a definition without it takes none |
  | `definition.go:134-135`, `:421-430` (custom definitions only of kind operator) | any definition |
  | `screenNote` (`extensions.go:412`) | inside the phone extension |
  | a turn of text ends the Run (`extensions.go:429`, `operator.go:489`, `end.go:26`) | when the definition has no `finish`, as in pi |
  | the mode note (`mode.go:207`) | a sentence from each extension that has one (§3) |
  | the step's intent and card (`operator.go:470`, `resume.go:148`) | by the tool that was called |
  | the message's attachments and context (`conversation.go:373`, `agents.go:233`, `extra.go:90`) | files and pasted tables with `files` or `datasets`; selected phones, group and dataset with `subagent` or `jobs` |
  | `conversation.go:50-53`: a phone-less definition refused for MCP, schedules and batch rows | kept, as a definition without `phone`: the assistant is never unattended, and outside agents never get `subagent` |
  | a step's note kept whole (`agents.go:307`) | when the definition has no `phone` |
  | the session header's desk flag (`record.go:15-16`, `resume.go:80`, `:105`) | the header's `cwd` and the definition's name |
  | the panel (`desk.go:328`, `:340`) | a phone's page with `phone`, All phones without |

- **What the UI changes** (phase A):
  - Settings › Agents loses its kinds (`apps/desktop/ui/asksettings.go:142`, `definitions.go:90-96`, `:250`, `:296`).
  - All phones offers the definitions without `phone`, `assistant` first. Today the desk is a constant there (`apps/desktop/ui/desk.go:23`).
- **What stays** is the phone's own business, read as `ru.hasPhone()`:
  - `Local` (`operator.go:94`);
  - the gateway's record (`operator.go:513`);
  - the phone's lease (`operator.go:606`, `conversation.go:441`);
  - whether the conversation can be continued (`resume.go:126-130`).

  `ru.desk()` goes.
- **The orchestrator** goes (U13, §7).

### 2. One start

- `startDesk` and `continueDesk` go (`desk.go:262`, `:377`).
  - `Runner.Start(cfg, Request)` starts any definition, and `continueRun` continues any conversation.
  - The phone is taken and released only with `phone`.
- The registry keeps every conversation in one map, keyed by id. Looking a conversation up by device stays, for those with `phone`.
- `Desks()` becomes the conversations of the definitions without `phone`.

### 3. One prompt and one tool filter

- **Prompt.** Every definition builds its prompt through `extensions.BuildSystemPromptOptions`, as the desk does today:
  - the definition's body is the preamble;
  - `~/.automan/AGENTS.md` fills `ContextFiles`, and `~/.automan/APPEND_SYSTEM.md` fills `AppendSystemPrompt` (`harness/runtime/system_prompt.go:74-79`). `CustomPrompt`, pi's `SYSTEM.md`, stays empty (U12);
  - the runtime adds the tools with their snippets and guidelines, the skills, pi's `buildRules` (U7) and `<cwd>`;
  - the extensions add their own sections:
    - the phone extension adds Automan's phone rules (`prompt.go:41`), the schedule's rules (`scheduledPrompt`) and a batch row's (`unattendedRowPrompt`, `operator.go:273`);
    - the notes extension adds the notes.

    Their names never clash with the runtime's own `tools`, `rules` and `skills` (`harness/runtime/system_prompt.go:44-50`, `:72`, `:98-101`). Automan's phone rules are `phone_rules`.
- **What goes.** The forced prompt (`systemPrompt`, `prompt.go:58`), the `{{rules}}` mark (`definition.go:38`, `:443`) and `orchestratorRules` (`prompt.go:60-62`), which goes with the orchestrator.
- **The first screen.** The phone extension adds the first screen and the first message through `before_agent_start` (`extensions.go:336-337`).
- **Tool filter.** A definition's `tools:` is a filter the host applies to the whole registry, as pi's `defaultTools` is (`pi/core/agent-session.ts:562`, `:3726`; `settings-manager.ts:128-133`).
  - With no `tools:`, every registered tool is on.
  - A list of only `-name` entries takes those away from all.
  - Any other list names exactly the tools that are on, with patterns.
  - `operator.md`'s line becomes `tools: [-phone_app, -phone_device, -phone_files, -phone_logs]`.
  - `checkTool` (`definition.go:479-500`) checks names against the registry and loses its per-kind branches.
  - The phone extension's `SetActiveTools` goes (`extensions.go:327`).
- **Mode note.** One note per stretch, built from a sentence by each extension that has one:
  - the phone extension's, which is today's `modeText`;
  - the files extension's: "overwriting or deleting a file outside your folder asks the person first";
  - the datasets extension's: "deleting a dataset or rows asks the person first".

  `deskModeText` goes.

### 4. Every conversation has a folder

- **One rule: a folder lives as long as its owner.** It is made when the conversation (or batch task) starts, and removed only with it. The file tools stay as T7 ported them.
- **Where.**
  - `~/.automan/workspaces/<id>/` is the tools' `cwd`. Attachments go in `files/`, and what the agent makes goes in `out/` (`deskcontext.go:129`).
  - **A batch task's rows** share `workspaces/<job>/` (U10). The folder is the job's. Each row is told in its first message to write into `out/<row>/`, so the rows' system prompt stays one and its cache is shared. Anthropic's request sends the system prompt as one cached block (`harness/ai/api/anthropic_messages.go:139`).
  - Files copied *from* phones stay where the gateway keeps them (`phone-files/<phone>/`, `jobstore.go:524-533`): they are the phone's, not the agent's.
- **Removal.** `removeConversation(id)` removes the session file, its pictures and the conversation's own folder, but never a job's folder. It replaces three places:
  - `Delete` (`conversation.go:483-512`);
  - the sweep of sessions at start, `sweepTranscripts` (`resume.go:201-235`), which today spares desks (`:220`) and now spares the conversations without `phone`: those go only when the person deletes them;
  - the jobs' pruning (`jobstore.go:530-540`), which also removes `workspaces/<job>/` with the job.
- **How long folders last.** A phone conversation's session goes when the gateway lets go of its tasks, under History's retention (`internal/gateway/retention.go:16-18`). Its folder goes with it. The phone page says so where it shows the conversation's files.
- **The session file.**
  - Its header records `cwd` (`pi/core/session-manager.ts:1085-1100`). A resumed conversation takes its folder from the header, not from its id (`resume.go:105-107`).
  - Sessions stay filed by month, `sessions/<yyyy-mm>/<id>.jsonl` ([Deviations](#deviations-from-pi)).
  - A session's pictures move from `<id>.files/` to `<id>.pictures/`, so that `files` means one thing.
- **Options.**
  - `Options.DeskDir` becomes `Options.WorkspacesDir`.
  - `protectedPaths.Own` is the conversation's folder (`gate.go:68-71`).
  - The phones' core gets `workspaces/` in its own home.

### 5. One compose and one compaction

- **Compose.** `compose` and `deskCompose` merge into one, which keeps what each has:
  - the first message stays a `<task>`, which the summary reads (`operator.go:396`, `summary.go:103`);
  - the person's messages are `<message>`s with what was attached and selected (`deskMessages`);
  - an agent's messages carry `from="agent"`, and a question about the screen carries `screen="asked"` (`prompt.go:126-157`);
  - the phone extension adds the screen through `before_agent_start` and `context`.

  `deskMessage` becomes `personMessage`, for any conversation. `Extra.forDesk` goes: files and pasted tables are taken where the definition has `files` or `datasets`, and phones, groups and a dataset where it has `subagent` or `jobs`.
- **Compaction** (U11). Each session compacts itself one way, pi's: tool results are cut to 2,000 characters for the summary request (`pi/core/compaction/utils.ts:95`, `:150`), whatever tool made them.
  - **The person's words and approved steps stay verbatim**, for every conversation (`summary.go:19-35`).
    - An approved step is read from a structured mark, not from a line of the result's text (`summary.go:82`, `:164-170`).
    - `permissionGate` puts the mark in the details of a result it asked for and got approved; today a file approval leaves none (`gate.go:217-221`).
    - The phone's own approvals put the same mark.
    - A file whose text holds such a line is then not counted as an approval.
  - **"Done on the phone (cannot be undone)."** The phone extension fills pi's custom-instructions slot of the summary request with this section (`pi/core/compaction/compaction.ts:706-718`; today `summary.go:235`, `:264`, `:280`, `:310`). The model that writes the summary does not see the agent's prompt, so the section must come in this request.
  - **What goes:** `phoneSummary`'s status line and 500 characters, `deskSummary`, and `Options.Compaction` per conversation. The summary prompts become pi's.
  - **What `compaction.Hooks` keeps:** `TurnStart`, `Details` and `CustomInstructions`.
  - **`session_before_compact`** stays what it is in pi: one extension may replace the whole compaction. No extension of Automan's uses it.

### 6. The phone agent with files and datasets

- **Definition.** `operator.md` has:
  - `extensions: [phone, guides, notes, memory, skills, finish, files, datasets]`, with the guards always on (§1);
  - `tools: [-phone_app, -phone_device, -phone_files, -phone_logs]`.
- **Prompt.**
  - The body loses what the built prompt now gives.
  - Every tool's guidelines are kept as written, such as the datasets' "show the person first" (`datasets.go:113`, `:120`).
  - Where the phone agent's text is not read during a task (`prompt.go:36`), the phone extension adds one guideline: "When a guideline says to show the person something first, ask with phone_request_approval."
  - The goldens of the phone agent (`operator_golden_test.go`, `TestRecordedOperator`) and of the phones' core are re-recorded in one commit of their own. The real-phone evaluation runs before it merges (U4).
- **Approvals.** They go through `convUI.Confirm` (`convui.go:35-51`), with the diff.
  - Today `Ask` is `AskDesk`, which files every question as `KindDesk` with no phone (`internal/gateway/desk.go:21-23`). The UI shows such a question as a general item (`apps/desktop/ui/dock.go:20`).
  - A phone conversation's question names its phone, so that it shows on that phone's thread. This changes `internal/gateway` and `internal/approval`, with the renames of §8 (`internal/gateway/desk.go`, `client.go:478`, `internal/gwtext/gwtext.go:989`, `internal/webapproval/webapproval.go:833`). Those are the main session's and the desktop client's files ([WORKING.md](../WORKING.md)).
  - Runs with no UI (`uiOf` nil, `convui.go:26`) are refused what would ask (`gate.go:216`). These are batch rows and unattended schedules. In Full access nothing asks.
- **Risks the owner accepted** (U3, U5, H3):
  - The screen is untrusted (`prompt.go:41`), yet read tools pass in every mode with no path boundary. Text injected on a phone's screen can lead the agent to read a file, the secret files included, and type it into the phone.
  - An outside agent's task over MCP can have Automan read a file and return it in its summary.
- **Datasets in batch tasks.** While a batch task runs over a dataset, the dataset tools refuse to change it (`in_use`; `datasetFree`, `jobwrite.go:127-141`, called at `datasets.go:570`). A row cannot change its own task's data.
  - Rows that write another dataset at once go through the Store's read, change and save with the time it read. A row whose save comes second gets the Store's error, and the agent reads the dataset again.
- **The phones' core.** It offers no capabilities (§1), so its prompt names none. Its goldens change through §3 and §5, and those commits go to the phone apps session.

### 7. The assistant and its subagents

pi has one main agent and the `subagent` tool, which hands a task to an agent definition in an isolated context (`packages/coding-agent/examples/extensions/subagent/`). Automan has the same shape:

- the **assistant** is the main agent;
- the **operator** is a subagent definition whose `cwd` is a phone.

The orchestrator implemented the same shape a second time, as a fixed flow of planning and then supervising. It goes (U13).

#### The orchestrator today

- **Entry.** Its only entry is `StartJob` with `Dist == DistPlan` (`jobs.go:178-179`, `orch.go:89`). It is reached from:
  - Send task's Planner option (`apps/desktop/ui/sendtask.go:281`);
  - running a template (`apps/desktop/ui/tasks.go:212`);
  - Run again (`apps/desktop/ui/results.go:348`).
- **Schedules** are refused (`orch.go:94-97`). The schedule form does not know this (`apps/desktop/ui/schedules.go:954-956`) and gives the wrong reason; the bug goes with the orchestrator.
- **Two sessions.** It runs a plan, then a supervised run (`orch.go:161`, `:648`).
- **`subagent`.** It already follows pi's single, parallel and chain (`orchsub.go:47-156`).
- **Rows.** Its tasks are rows (`SubTask`) of a Job with ids given in advance (`orchsub.go:80`, `jobs.go:46`). They queue on a busy phone ahead of batch rows (`orchsub.go:203`, `claims.go:7-11`).

#### Two extensions

The desk's `tasks` extension (`desktasks.go`) splits in two, named for what they hold. Neither goes with `phone` (U1).

- **`subagent`**: `phones_list`, `subagent`, `subagent_status`, `subagent_wait`, `subagent_steer` and `subagent_cancel`.
- **`jobs`**: `job_propose`, `job_status`, `job_wait`, `job_control`, `job_stop`, `job_continue` and `job_write_back`.
  - `job_propose` gains what the orchestrator's `batch` had: `install`, `clear_after_row`, `retry` and `apps` (`orchbatch.go:22-77`).
  - The person still starts a batch task from its card.

#### `subagent` (U14)

- **Shape.**
  - `{agent?, phone, task, mode?}` runs one task.
  - `{tasks: [...]}` runs tasks in parallel, with no limit on their number (U18).
  - `{chain: [...]}` runs tasks one after another.
- **Fields.**
  - `agent` is a definition with `phone`, and `operator` when left out. pi requires it (`index.ts:581`).
  - `phone` takes an id, a name or `"selection"`.
  - `mode` is a permission mode no looser than the assistant's, and the assistant's when left out (`desktasks.go:166-180`).
- **Ids.** The call returns at once with one id per task, a chain's steps included, as the orchestrator does (`orchsub.go:93`).
- **Chain.** A chain stops at the first step that does not end done, and the rest are skipped, as pi's and the orchestrator's do (`index.ts:742-753`, `orchsub.go:286-303`).
- **`{previous}`** is the summary the step before gave with `finish`:
  - its tags stripped;
  - wrapped in `<summary>`;
  - up to 8 KB;
  - "(there is no task before this one)" for the first step.

  These are today's rules (`orchsub.go:27-30`, `:230`, `:293`).
- **On whose behalf.** A task runs on the assistant's behalf, `From: assistant`, as the orchestrator's run as its own (`orchsub.go:238`, `:417`). What the assistant sends a task never carries the person's authority.
- **On the phone's page.** Each task is a phone conversation, shown there as `task_run`'s are today. The assistant's thread shows one card per call, with each task's state.

#### The task record

The assistant's session keeps its tasks as custom entries, as `task_run` keeps them today (`entryTaskStarted`, `desktasks.go:42`). Nothing goes into a Job.

- **The entry.**
  - Each task has one entry: its id, given when the call returns; its phone, agent and mode; its place in a chain; its state.
  - The states are queued, running, needs you, done, failed, cancelled and skipped.
  - A later entry updates the state and, at the end, records the task's cost.
- **The queue.**
  - A task for a busy phone waits in the phone's queue, ahead of batch rows (U16). The Runner's claims start it when the phone is free (`claims.go:7-11`).
  - Two tasks of one `parallel` call on the same phone run one after the other. The orchestrator refuses them today (`orchsub.go:64`).
- **When the turn ends.** The assistant's turn may end while its tasks run, as with `task_run`. Tasks and chains go on: the chain's next step starts from the Runner, not from the model.
- **Restart.** Queued tasks and steps not started are marked skipped, as the orchestrator's are (`jobs.go:631-633`). Running tasks are Interrupted, as any phone conversation's are.
- **Cost** (U17). The conversation's total is its own cost and its tasks' costs. These are read from the entries, so a task whose session History has removed still counts.

#### The other tools

- **`subagent_status`**: with no id, every task of this conversation with its state; with ids, those. It replaces `task_status` (`desktasks.go:364-382`), and is how the assistant finds its tasks again after a restart or a compaction.
- **`subagent_wait`** takes one or more ids, and a time of at most 600 seconds. It returns:
  - when every task ended;
  - when one needs the person, with what it needs;
  - when the person writes to the assistant (`desktasks.go:419-422`).
- **`subagent_steer`** and **`subagent_cancel`** act on one task. `Runner.SteerFor` and `Cancel` (`agents.go:139`, `:163`) accept the tasks an outside agent handed in (`agents.go:92-100`), and now also those a conversation started, checked against its entries. The orchestrator's own versions (`orchsub.go:351`, `:395`) go.

#### Asking (U15)

`permissionGate` asks about starting work on phones in Rules mode only:

| Mode | `subagent` |
| --- | --- |
| Read only | refused |
| Rules | asks once per call |
| Auto | runs |
| Full access | runs |

- **The rule is new.** Today the gate reads only `ReadOnly` and `Destructive` (`gate.go:198`), and every non-destructive tool runs in Rules and Auto (`internal/policy/tools.go:24-34`). So `task_run` never asks.
  - `ToolAct` gains `OpenWorld`, from the tool's hint, and `ToolVerdict` asks for it in Rules.
  - `question()` (`gate.go:246-287`) gains `subagent`.
- **The question** lists each phone and its task.
  - `approval.Request` gains a list of `{phone, task}`.
  - The approval card, the web approvals page and `internal/gwtext` show it in three languages.
  - These are the main session's and the desktop client's files ([Who owns what](#phases)).
- **No unattended assistant.** An assistant's conversation always has the person. Definitions without `phone` cannot be started by MCP, schedules or batch rows (`conversation.go:50-53`, kept in §1).

#### What goes, and what moves

- **Code that moves** before the orchestrator's files are deleted:
  - `ConfirmJob` (`orchbatch.go:84`, used by `apps/desktop/ui/jobs.go:1768`) and `lookAt` (`orchbatch.go:176`) move to the job code;
  - `waitItem`, `waitShare`, `fail`, the `arg*` helpers, `tableNamed` and `columnList` (`orchtools.go:63-284`) move to the `subagent` and `jobs` extensions;
  - so do `summaryBlock`, `cutBytes` and `previousMark` (`orchsub.go:18-33`), and `maxSummaryBytes` (`orchestrator.go:45`).
- **Code that goes.**
  - `orch.go`, `orchestrator.go`, `orchsub.go`, `orchtools.go`, `orchbatch.go` and their tests: 3,932 lines.
  - `DistPlan`, `Job.Proposal`, `Job.Orch`, `Job.Parent`, `Job.PlanTranscript` and `Job.Transcript` (`jobstore.go:116-119`, `:536`).
  - The types `Orchestrator`, `OrchKind`, `OrchLine` and `Order` (`jobstore.go:159-272`).
  - `resumePlanned` (`jobs.go:419`), and `SteerJob`, `EditProposal` and `TakeReturnedJob`.
  - `Planned()` and its branches: `jobs.go:398`, `:581`, `:631`, `:1022`, `:1085`, `:1096`; `jobspec.go:345`, `:558`, `:668`; `jobedit.go:281`; `jobheld.go:73`; `jobresult.go:153`.
- **UI that goes.**
  - `orchestra.go` and `goalBody`.
  - The Planner branches: `apps/desktop/ui/jobs.go:186`, `:513`, `:671`, `:734-744`, `:793`, `:1321`, `:1398`; `tasks.go:449`; `results.go:150`, `:155`; `sendtask.go:436`, `:679`; `run.go:226-265`.
- **Texts that go.** `apps/desktop/cmd/automan/locales/en.json:14317-14683`, `:10189` and `:17153`, and the same keys in the other locales.
- **Docs that change.**
  - `README.md:138` and its translations;
  - `docs/WORKING.md:17`;
  - `harness.md:16`;
  - `client.md:564`;
  - `builtin-agent.md:285-293`;
  - `fleet-tasks.md` D2 and `:185-200`.
- **Who does not use it.** Nothing in `internal/mcp`, telemetry or `internal/standalone` uses the orchestrator.

### 8. Names

Names say what a thing is, as pi's do (N1). Most `desk*` names go with the split (§1–§5). The rest are renamed to follow this repo's style: Go files are written joined (`rightpanel.go`, `panelhead.go`), and locale keys carry the prefix of their area.

**`assistant`.** It also names the model's turns in the harness (`ai.AssistantMessage`), as in pi. Code that means the agent says `assistantAgent` or uses the definition's name constant. A bare *assistant* in code means a model's reply.

| Today | Becomes |
| --- | --- |
| `agents/desk.md`, `deskName`, `KindDesk` | `agents/assistant.md`, `assistantAgent`; no kind |
| `ru.desk()`, `Status.Desk`, `taskState.Desk` (`config.go:124`, `run.go:112`, read at `apps/desktop/ui/thread.go:126`) | gone; `ru.hasPhone()`, `Status.HasPhone` |
| `startDesk`, `continueDesk`, `StopDesk` | gone; `Start`, `Continue`, `Stop` |
| `deskCompose`, `deskSummary`, `deskPrompt`, `deskModeText`, `deskStretch`, `deskRegistry`, `deskOptions`, `deskFree`, `deskEnd` | gone, in the one path |
| `deskMessage` | `personMessage` (`messageWith` is taken: `internal/mcp/tasks.go:604`) |
| `deskContext`, `deskcontext.go` | `messageContext`, `messagecontext.go` |
| `desktasks.go`, the `tasks` extension | `subagent.go` and `jobtools.go`, the `subagent` and `jobs` extensions (§7) |
| `desknames.go` | `toolnames.go` |
| `deskCard`, `deskCardOf` | `startedCard`, `startedCardOf` |
| `deskStepText`, `deskStepIntent`, `deskStepStatus` | `stepText`, `stepIntent`, `stepStatus` |
| `Desks()` | `Conversations(hasPhone bool)` |
| `DeskDir`, `deskFolder` | `WorkspacesDir`, `workspace` |
| `approval.KindDesk`, `gateway.AskDesk`, `internal/gateway/desk.go`, `Binding{Session: "desk:…", Tool: "desk"}` (`internal/gateway/desk.go:20-22`) | `approval.KindConfirm`, `gateway.Confirm`, `internal/gateway/confirm.go`, `"confirm:…"`, `"confirm"`, after pi's `ctx.ui.confirm` |
| `internal/gwtext`'s `deskTitle` and `reDesk*` (`gwtext.go:989`, `:1009-1028`) | `confirmTitle`, `reConfirm*` |
| session header `meta.desk` | gone; `cwd` and the definition's name |
| `apps/desktop/ui/desk.go`, `deskAgent` (`:23`) | `allphonespanel.go`, `assistantAgent` |
| `apps/desktop/ui/deskcomposer.go` | merged into `composer.go` in phase D |
| `apps/desktop/ui/deskneed.go` | `confirmneed.go` |
| locale keys `desk*`, `gwDesk*` (about 19), `deskStep` | `assistant*`, `gwConfirm*`, `threadStep` |
| `orchRun`, `KindOrchestrator`, `orchestrator.md` | gone (§7) |

The words *desk* and *orchestrator* leave `agent-tools.md`, `builtin-agent.md`, `fleet-tasks.md` and `client.md` as each phase reaches them.

## Design: `~/.automan`

### 9. The home folder

- **The package.** `internal/home` is a leaf package. It holds `Home`, a value with one method per path, resolved once at start and passed down. This is how pi resolves `agentDir` and passes it on (`pi/main.ts:610`, `:650`; `settings-manager.ts:192`).
  - Today `internal/api` holds the roots, and the adb cache, which cannot import it, reads the environment itself (`internal/driver/android/adb/tools.go:473-474`).
- **Resolving it.** `home.Resolve()` is `$AUTOMAN_HOME` when set (`~` expanded, made absolute), else `filepath.Join(os.UserHomeDir(), ".automan")`. The default is the same on every system:
  - macOS: `/Users/<name>/.automan`;
  - Linux: `/home/<name>/.automan`, with `XDG_*` not read, as pi does not read it;
  - Windows: `C:\Users\<name>\.automan`, from `%USERPROFILE%`.
- **`--fake`** resolves to `<home>/fake`, a whole home of its own (H5), as pi's `--agent-dir` gives one.
  - `app`, and every subcommand that talks to a gateway, take `--fake`: `daemon`, `mcp`, `devices`, `task`, `needs`, `decide`, `token` and `quit` (`apps/desktop/cmd/automan/main.go:115-139`, `:202`). Today `mcp --fake` only picks fake phones (`shim.go:25`); now it picks the fake home.
  - A fake home never updates itself and keeps no quit marker (`update.go:21-29`, `quitmark.go:35`).
- **`AUTOMAN_HOME`** is for tests and development (H4).
  - An app started from the Dock or the Start menu does not see a variable set in a terminal, but an `automan mcp` that an agent starts there does. People who set it would get two homes and two gateways driving the same phones.
  - `automan help` stops listing it (`main.go:207`).
  - `refreshSkills` keeps skipping a home set this way (`agents.go:43`).
- **The phones' core** uses the same `internal/home`, given its sandbox folder as the root (H10, phase P).
- **Permissions.** The home is 0700 and made at start. On Windows, it inherits the profile's ACL, which grants only the user, SYSTEM and Administrators.
- **What the root gains.**
  - MSIX packaging virtualizes `AppData` and nothing else in the profile. An MSIX-packaged agent, such as the Claude and Codex apps on Windows, reads `%USERPROFILE%\.automan` as it is, so the agent token and the skills folder become reachable to it. The named pipe stays (`dirs.go:105-123`).
  - On Linux, the runtime folder no longer changes between starts (`dirs.go:87-103`): the lock and the socket live under one root.
- **What the root costs** (H1, accepted with it).
  - Windows roaming profiles carry `%USERPROFILE%` but not `AppData\Local`. History and recordings, which sit in `LOCALAPPDATA` today on purpose (`dirs.go:66-70`), would roam.
  - A Linux home on a network or FUSE file system may not take a Unix socket. The start fails with the path in the error.
  - Backups take the home, secret files included. On macOS, `cache/` and `run/` are excluded from Time Machine with the `com.apple.metadata:com_apple_backup_excludeItem` attribute, as `~/Library/Caches` is excluded today.

### 10. The layout

```
~/.automan/                       0700
  settings.json                   the app's settings, saved pi's way (H6)
  auth.json                       0600: model credentials, pi's format (§11)
  providers.json                  model providers and models (Automan's shape)
  model-learned.json              what the model services told us
  model-usage.json                model usage by day
  rules.yaml, apps.yaml           the gateway's policy
  agent-token                     0600; its own file, made by whichever process needs it first
  AGENTS.md, APPEND_SYSTEM.md     the person's instructions, when written (U12)
  phones/                         pins.json (0600), network.json, identities.json, companion-manual.json
  agents/                         agent definitions (*.md) only
  skills/                         <name>/SKILL.md, off.json
  memory.json                     notes
  datasets/                       <id>.json, <id>/ (pictures)
  templates.json, schedules.json
  jobs/                           <id>.json, <id>.rows.json
  sessions/<yyyy-mm>/             <id>.jsonl, <id>.pictures/
  workspaces/<id>/                a conversation's or batch task's folder: files/, out/
  history/                        automan.db, media/
  recordings/                     unless Settings › Recordings names another folder
  phone-files/<phone>/            files copied from phones
  traffic-ca.crt, traffic-ca.key  the traffic CA; the key 0600
  integrations/                   setup backups, Automan.mcpb
  telemetry.json, crashes/
  logs/                           automan.log, daemon.log, update.log
  updates/                        downloads, update.json
  cache/                          adb/, WebDriverAgent/, DeveloperDiskImages/
  run/                            automan.lock, automan.sock, HelperRuns/, update-restarting, quit-by-person, old-home-told
  fake/                           the --fake home, laid out the same
```

- **Names.**
  - Files whose role and shape are pi's take pi's names: `settings.json`, `auth.json`, `sessions/`, `skills/`, `AGENTS.md`, `APPEND_SYSTEM.md`.
  - Files that only share a role keep Automan's names: `providers.json` (H6), and `model-usage.json` and `model-learned.json`, which the phones' core shares (`internal/standalone/core.go:181`, `:186`).
- **Where things move.**
  - `HelperRuns/`, the restart marker and the quit marker move to `run/`, because they are run state, not cache (`internal/driver/ios/provider.go:45-48`, `quitmark.go:38-40`). The restart marker then no longer has to sit beside `update.json` (`running.go:71`, `:82`).
  - The setup backups and `Automan.mcpb` leave `agents/` for `integrations/` (`internal/agents/setup.go:120`, `bundle.go:228`).
- **Socket path length.**
  - `~/.automan/run/automan.sock` fits macOS's 103 bytes for home folders up to about 76 bytes, and Linux's 107 for up to about 80 (`dirs.go:128-133`). `fake/` adds 5.
  - A longer one is an error naming the path (H4).
- **Protected paths.** `OwnDirs` is `[~/.automan]` (`app.go:232`), which covers `run/` and `cache/` too. The conversation's own folder stays the exception (`gate.go:109`). Reads pass (H3).

### 11. Secrets

- **`auth.json`** is pi's file in shape: a `Record<providerId, Credential>` (`pi/core/auth-storage.ts:17`, `:230-253`; `packages/ai/src/auth/types.ts:17-37`).
  - Each credential is `{"type":"api_key","key":…}` or `{"type":"api_key","env":…}`, and `oauth` once Automan supports it. It is checked entry by entry, as pi checks it.
  - A key may be `!command` or `$VAR`, resolved as pi's `resolve-config-value.ts:88-151` does. A `!command` is a shell command the person wrote, not the agent, so T8 (no `bash` tool) is untouched. The agent cannot write the file, because writes in the home are protected (§10).
  - A stored key owns its provider. The environment is used only when nothing is stored (`packages/ai/src/auth/resolve.ts:28-91`).
- **`phones/pins.json`** holds each phone's PIN or lock-screen passcode by device id.
- **`traffic-ca.key`** stays the file it is on Linux and Windows today (`internal/traffic/ca.go:31-32`), now on macOS too.
- **Writing.** These files are written only by the process that runs the gateway and the UI together. Settings and unlocking are in that process (`apps/desktop/ui/unlock.go:333`).
  - That process is the only one: on macOS and Linux it holds an `flock` (`internal/api/lock_unix.go:15-21`), and on Windows it owns the pipe (`lock_other.go:7-11`).
  - Inside it, each file has one mutex. A write goes to a temporary file, which is synced and renamed into place. A torn write would otherwise lose every PIN; pi writes in place.
  - The agent token stays its own file, because the shim, `automan task` and the gateway may each make it (`dirs.go:189-213`).
- **The package.** `internal/secret` becomes the file store, with `Supported`, `Has`, `Save`, `Delete` and `Get`.
  - `Reveal` and the presence checks go (H9): `keychain_darwin.go`, `presence_darwin.go`, `credman_windows.go`, `presence_windows.go`, `password.go`, `secretservice_linux.go` and `system_stub.go`.
  - Secrets now work on every system. Today, with no keychain, they cannot be saved (`system_stub.go:6`).
  - Unlocking a phone takes the saved PIN with `Get` (`app.go:532-549`).
- **What the person is told** (H3, H9). The texts that promise the keychain, the check of presence, and that agents never see the PIN are rewritten in the three locales (`apps/desktop/cmd/automan/locales/*.json`, `platformUnlockKeepMac`, `platformUnlockKeepOther` and the Touch ID and password prompts).
  - The new text says the PIN is kept in a file in `~/.automan` on this computer, which programs and agents on it may read, and that Automan uses it without asking.
  - `DESIGN.md:80` and `:483` change to match.
- **The proxy password** stays in `settings.json` (`network-proxy.md:12`).

### 12. Settings

- `settings.json` keeps Automan's keys and shape, but is saved pi's way (H6; `pi/core/settings-manager.ts:226-254`, `:614-642`):
  - the file is re-read;
  - only the keys this run changed are written back, and keys it does not know are kept;
  - the write is done under the mutex of §11, with a temporary file and a rename.
- A version that an update rolled back (`internal/update/swap.go:72-75`) then keeps the newer version's keys.
- There is no project scope or merge, because Automan has no projects.

### 13. No migration, one notice

Nothing reads the old folders or the keychain items, moves them or falls back to them (H7).

- **The notice.** On the first start in a new home, Automan looks for the old roots, only to see whether they exist:
  - `~/Library/Application Support/Automan`;
  - `%APPDATA%\Automan` and `%LOCALAPPDATA%\Automan`;
  - `$XDG_CONFIG_HOME/automan` and `$XDG_DATA_HOME/automan`.

  If one is there, it shows one notice:
  - the data now lives in `~/.automan`;
  - the old data is at *path*;
  - phones, PINs and model keys are added again;
  - agents that use Automan are restarted. A shim of the old version keeps polling the old socket and answers that Automan is not running (`shimconn.go:83-90`).

  `run/old-home-told` keeps the notice from showing twice.
- **An old Automan still running.** On that first start, Automan also calls `quit` on the old socket or pipe, as the app takes over from a daemon today (`running.go:63-70`), and then starts. Otherwise a daemon of the old version, started by an agent, would drive the same phones beside it.
- The release note says the same as the notice.
- The phone apps show the same notice for their own old layout (H10).

## Deviations from pi

| Where | pi | Automan | Why |
| --- | --- | --- | --- |
| Sessions | filed by `cwd`; `sessionDir` may move them | filed by month; `cwd` in the header; no `sessionDir` | a `cwd` here is one conversation's |
| `SYSTEM.md` | replaces the preamble | not read | several agents, each with its own body (U12) |
| Context files | agent dir and each folder from the root to the `cwd` | the home only | every `cwd` is inside the home |
| Guards | extensions like any other | always on, not named | a definition must not drop them (§1) |
| Extensions together | any | `phone` with `subagent` or `jobs` refused | U1 |
| `subagent`'s `agent` | required | `operator` when left out | the one subagent most calls want |
| `parallel` | at most 8, 4 at once | no limit | U18 |
| Compaction | results cut, model summary | the same, and the person's words and approved steps kept verbatim | U11 |
| Model providers | `models.json` | `providers.json`, Automan's shape | H6 |
| Writes of settings and secrets | in place, under `proper-lockfile` | temporary file and rename, under one process's mutex | one writer; a torn write loses PINs |
| `!command` keys | output kept for the process, a failure too | only a success kept; a failure runs again at the next use | Automan runs for days, started at login before a password manager unlocks |
| Secrets beyond model keys | none | `phones/pins.json`, `traffic-ca.key` | phones and traffic capture are Automan's |
| `~/.agents/skills` | read last | not read | H8 |
| Project scope (`.pi/`, trust) | yes | none | no projects |
| `--agent-dir` | any folder | `--fake` only | H4 |
| `subagent` | waits for the children | returns ids; `subagent_wait`, `subagent_steer`, `subagent_cancel` | a phone task can wait long for the person (U14) |
| `subagent`'s `cwd` | a folder | `phone` | an operator works on a phone |

## Phases

Each phase ends with `make check` green.

- **H** and **A** are built in parallel and released together. A removes `kind:` from definitions, and their files decode strictly (`definition.go:366`, `:385`, `harness/frontmatter/frontmatter.go:35-37`). A definition with `kind:` would be refused, and the new home starts without the old definitions only if H ships with A.
- **A** begins by removing the orchestrator and Planner (U19, §7), so that nothing has to port it first.
- **B** follows A, **C** follows B, and **D** follows C. **O** follows A and may run beside B.
- **P** is the phone apps session's, after H.

| Phase | What | Goldens |
| --- | --- | --- |
| **H** | §9–§13: `internal/home`; the layout; `internal/secret` on files, without presence; settings saved pi's way; `--fake` as a home; the notice and the old daemon's quit; every caller moved; the texts of §11 in three locales; the docs of [Docs to update](#docs-to-update) | none |
| **A** | §1, §2, §4: one table, guards always on, capabilities, `kind` gone from code, files and Settings › Agents; one start; folders for conversations and batch tasks; `removeConversation`; `cwd` in the session header | none |
| **B** | §3 (the tool filter and the mode note), §5: one compose, one compaction, approvals marked in details | the phone's summary requests, re-recorded in their own commit |
| **C** | §3 (the prompt), §6, U12: the built prompt for every definition; `AGENTS.md` and `APPEND_SYSTEM.md`; `operator.md` with `files, datasets`; Settings › Agents with the checkboxes; approvals on the phone's thread (with the main session) | re-recorded in their own commit; evaluated on a real phone |
| **D** | The phone page: the composer attaches files and pasted tables (`apps/desktop/ui/composer.go`); the thread shows file and dataset steps (`stepText`, `threadStep`); `deskcomposer.go` merges into `composer.go` and the approval's diff | none |
| **O** | §7, §8: the `subagent` and `jobs` extensions, the task record, `subagent_*`, the Rules question; `job_propose` with the orchestrator's options; the renames. The orchestrator's removal is A's first commit (U19) | the assistant's, re-recorded with its tools |
| **P** | The phones' core on `internal/home`, its layout and its notice (H10) | the core's, with the phone apps session |

**Who owns what** ([WORKING.md](../WORKING.md):10-21). Phase H touches files owned by:
- the main session: `internal/api`, `internal/gateway`, `internal/mcp`, `apps/desktop/cmd/automan`;
- the driver sessions: the adb cache and the iOS helper's folders;
- the desktop client session: `apps/desktop/ui`;
- the auto-update session: the update paths.

Phases A, C and O touch the main session's `internal/gateway`, `internal/approval`, `internal/gwtext` and `internal/webapproval` (§6, §7, §8), and the desktop client's `apps/desktop/ui`.

Each change goes through its owner. The phone apps session gets a note of §1, §3, §5 and §9 before phases A, B, C and P reach `internal/standalone`.

## Docs to update

In phase H:

- `docs/notes/gateway.md:19`, `:30`, `:161`, `:276`
- `docs/notes/platform.md:3-17`
- `docs/notes/client.md:163`, `:206`, `:218`, `:373`
- `docs/notes/builtin-agent.md:108`
- `docs/ACCEPTANCE.md:58`, `:85`
- `docs/TELEMETRY.md:77`, `:119-130`
- `docs/notes/traffic-capture.md:37-42`
- `docs/notes/android.md:177`
- `docs/notes/ios.md:787`
- `docs/mcp.md:16`, `:88`, `:146`
- `docs/notes/agents.md:13`
- `docs/DESIGN.md:80`, `:483`

Other places in phase H:

- the package comments `internal/secret/secret.go:1-13` and `harness/models/providers.go:5-6`;
- `scripts/smoke.sh:27`;
- `scripts/secretcheck/main.go:44`;
- the diagnostics' log paths (`internal/telemetry/diagnostics.go:75-77`).

`harness.md` and `agent-tools.md` change in phases A–C, for T6, T19 and the kinds.

## Tests

- **H.**
  - `home.Resolve` with and without `AUTOMAN_HOME`, in the path forms of the three systems.
  - `--fake` alone in its home: lock, socket and token apart.
  - Two processes making the agent token at once.
  - `auth.json` read and written in pi's shape, with `!command` and `$VAR` keys.
  - A PIN saved and used without a prompt.
  - A failed write that leaves the old file whole.
  - Settings with an unknown key that survives a save.
  - The notice shown once, and an old daemon asked to quit.
  - The socket path limit.
- **A.**
  - A definition with `phone` and one without, through one `Start`.
  - `phone` with `subagent` or `jobs` refused, and a definition file with `kind:` refused.
  - Guards present on a definition that names none.
  - A capability not offered: left out, and its tools absent.
  - `removeConversation` removing the session, its pictures and the conversation's folder, but not a job's.
  - Batch rows sharing one folder and one system prompt.
  - A resumed conversation taking its folder from the header.
  - `protectedPaths` with `Own` inside the home: reading `auth.json` passes, writing it is refused.
- **B.**
  - A phone conversation and an assistant conversation compacted through the same code: results cut to 2,000 characters, the person's words verbatim, "Done on the phone" in the phone's request only.
  - An approval mark from the gate and from the phone; a file holding the old marker line not counted.
- **O.**
  - `subagent` single, parallel and chain, with `{previous}` filled from the summary before.
  - A busy phone queues; two tasks on one phone run one after the other.
  - `subagent_wait` on several ids, returning early when a task needs the person and when the person writes.
  - Rules mode asks once per call, listing the phones; Read only refuses; a looser mode is refused.
  - `phone` with `subagent` refused, so an operator cannot call it.
  - The task record: ids given at once, states updated, cost kept after History removed a task's session.
  - Restart: queued tasks and unstarted chain steps skipped.
  - `subagent_status` with and without ids.
  - `subagent_steer` and `subagent_cancel` on a task the conversation started, and refused on one it did not.
- **C.**
  - A phone conversation calls `dataset_read` and `write`.
  - A write outside its folder asks in Rules mode and is refused in a batch row.
  - Read only offers only read tools, with and without `files`.
  - `~/.automan/AGENTS.md` and `APPEND_SYSTEM.md` reach every definition's prompt.
  - A phone conversation's approval shows on its phone.

## As built

| Where | Plan | Built |
| --- | --- | --- |
| §1 | `screenNote` into the phone extension in A | moved in C, with the golden re-recording |
| §1 | the phone extension only | `Runner.Stop` takes a conversation id; callers look up `Active(device)` |
| §3 | context file `AGENTS.md` | pi's names in pi's order: `AGENTS.override.md`, `AGENTS.md`, `CLAUDE.md` and capitalised forms |
| §3 | tool list | phone tools carry their MCP titles as snippets |
| §3 | `tools:` filter | a definition that lists tools lists `skill` and `finish` too; tools keep registration order |
| §4 | phones' core gets `workspaces/` | none: the core keeps no sessions; its home is `<app folder>/.automan` |
| §5 | phone compaction text in the custom-instructions slot | carried per stretch in `StretchHooks.CompactionInstructions` |
| §5 | approvals marked in details | tool results keep `details` (as pi), scrubbed like text |
| §6 | approvals on the phone's thread | also: a pending question marks the phone busy and is withdrawn on Take over |
| §7 | steer and cancel | `subagent_steer` is open-world and asks in Rules (U15); Stop all cancels queued tasks; a queued task refuses a mode looser than the assistant's at start; tasks run on the phones resolved for the question |
| §7 | restart | cleanup when the assistant conversation is opened; a continued task is followed only while its assistant conversation is held |
| §9 | `!command` result cached | successes only (Automan runs for days); command in its own process group, killed whole on timeout |
| §9 | MyGo's files | in the home: `ui/`, `logs/crash.log`, `cache/` |
| §11 | presence checks removed | unlock windows stay, without asking; one `Options.PIN` |
| iOS read (v0.0.6 bug) | — | a screen of no app may be pictured for OCR (owner), unless the last named app is blocked or the lock state is unknown; the recorder's own reads at most once every 10 s |
