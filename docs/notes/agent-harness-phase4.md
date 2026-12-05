# Phase 4 plan: datasets, secrets, jobs, orchestrator, task center

> Paths moved on 2026-12-04: `internal/llm` is `harness/ai`, `internal/agent` `harness/agent`, `internal/transcript` `harness/session`, `internal/providers` `harness/models`, `internal/golden` and `internal/frontmatter` are under `harness/`, and `internal/harness` is `internal/operator` ([harness.md](harness.md)).

Status (2026-12-02): built and reviewed, not pushed (`4cb2c068` .. `ec2be4a6`, 63 commits, then the docs commit). The plan below is kept as written, for the record; what the code did differently is in [handoff.md](handoff.md#phase-4) under Deviations and in the phase 4 row of [agent-harness.md](agent-harness.md#phases), and the points of section 0.2 are fixed in agent-harness.md. Phase 4 of [agent-harness.md](agent-harness.md#phases); progress and the way of working are in [handoff.md](handoff.md#how-the-phases-were-built).

## Decisions (owner, 2026-12-02)

These override the plan below wherever they differ (numbers as in section 6).

1. **One phase, one release.** 4a, 4b and 4c are built in that order as stages of one phase; one review and one release at the end. The sub-phases' "release bullets" and docs commits become one docs commit.
2. The Runner stays keyed by phone; jobs and orchestrators are held by their ids.
3. Tasks and Datasets are two sidebar rows above Activity.
4. Tasks lists Automan's own jobs only; outside agents' tasks stay in Activity.
5. A verification code in a row goes through `phone_handoff`.
6. **`phone_app { action: "clear" }` is public**: every agent may call it, and it asks the person every time, as uninstall does. The recorded public tool list (S1.1) changes in the commit that adds it, and only there; `docs/mcp.md` documents it.
7. Per-row limits default to Ask Automan's; the job total is pre-filled as per-row cost × rows, editable.
8. No Schedule for jobs in phase 4.
9. Screenshots in a secret job without OCR: best effort, stated in Settings › Safety and on the grant card.
10. **Datasets are an editable grid**, secret cells included: import, replace, rename, delete, change a column's kind, add and delete rows and columns, edit any cell. Lead's choices: a secret cell is edited in a masked field and its value is never drawn as text; Reveal shows it after Touch ID (or the platform's prompt), as the plan's eye does; an edit goes through the same sealed store as an import.
11. A row's name is its first text column by default, with a Name field in the form to choose another column or "Row N".

Checked against the code on `main` (`5e537fc3`): `internal/{agent,harness,transcript,llm,gateway,mcp,policy,secret,demo,history,driver}`, `ui/`, `cmd/automan/app.go`. The mockups [phase4-batch-task.html](mockups/phase4-batch-task.html) and [phase4-task-center.html](mockups/phase4-task-center.html) were read as HTML (they switch screens: new batch task, datasets, running, results; task center list, job, sub-task, new task). Nothing was run: this task is read-only.

## 0. Facts that shape the plan

### 0.1 The code

Runner and tasks:

- **The Runner is keyed by phone.** `runs map[string]*run` is "the running and the last ended" task of each phone (`harness/pilot.go:346`). `start` takes the slot of a phone whose task ended (`pilot.go:418-432`) and is refused only while one runs (`ErrBusy`, `pilot.go:421`). `byID` holds only tasks agents handed over (`pilot.go:347,433`, `agents.go:76`). A job row that starts on a phone therefore replaces that phone's last ended task in the Ask box, and an ended row stays `Continuable` (`pilot.go:457`), so a job's row would offer Continue unless refused.
- **`Request` is the handing agent's, not the definition's.** `Request.Agent` is a `gateway.AgentInfo` (`agents.go:28-37`); the definition's name is `Config.Agent` (`pilot.go:80`); model and limits are in `Config`. `Request` has no `Phones`, `Job`, `Row`, `Model`, `Limits`.
- **A task's name is what `phone_connect` is given**: `oneLine(task)` (`operator.go:177`). That is the title in Activity, Needs you cards, notifications and the history, so a job row's name needs a field of its own apart from its words.
- **One in-memory MCP session per stretch**, to `s.srv` (`operator.go:116-120`, `mcp/server.go:171-181`). `newSDK(remote)` builds a server of the same tools and "every SDK server of a Server shares its gateway sessions" (`mcp/server.go:60-70`), so a third server for job sessions is a small change. `mcp.ToolNames()` lists one server's tools once (`mcp/toolnames.go`). `internal/mcp` has no golden of its tool list or schemas.
- **Resume would take a job row for the person's task.** `restore` holds, per phone, the newest transcript with no `end` and `by == ""` (`resume.go:69-105`); the header has no job (`transcript/transcript.go:79-103`). A row cut off by a restart would show as the person's Interrupted task with Continue. A header with `Device == ""` is skipped (`resume.go:80`).
- **The sweep deletes a transcript that has no gateway task once it has ended** (`resume.go:219`, `noTaskAfter`). An orchestrator has no gateway task, so its transcript would go a minute after it ends; the design's "will go with its job" (agent-harness.md, Transcripts › Retention) is not built.
- **Tools and definitions.** `leftOut` is gone: `forbidden` (`tools.go:20`) and the built-in's `tools:` field (`agents/operator.md`) replaced it. `check` refuses `kind: orchestrator` as "not available yet" (`definition.go:379`); `checkTool` accepts names from `mcp.ToolNames()` plus `remember`, `skill`, `finish` only (`definition.go:~460`), so orchestrator tools (`phones`, `subagent`, …) are unknown to it. A person's definition with `phone_*` gets `phone_app` (only the built-in drops it).
- **The agent core is ready for non-phone tools.** `agent.Tool{Sequential, Free, Run}`, `Result.Waited` (left out of the time limit), `Terminate`; `KindSummary` exists and nothing creates it (`agent/message.go:38-41`); `transcript.Load` reads a summary (`transcript/load.go:238`). `llm.ClearOld` clears all but the last 5 results past 160,000 characters (`llm/http.go:22-23`).

Gateway and secrets:

- **The typed text is spread over the gateway.** `Action` has `Text` only (`gateway/pipeline.go:24`); the text is read at `pipeline.go:112-116` (checks), `188` (the approval's action digest), `226` (the history's arguments), `998` (the policy input), `1553` (the approval title), `2284` (the driver call), `3085` (the step's description), `secret.go:45,68,191,199` and `kept.go:84,103`. `AgentInfo` (`gateway/agent.go:27`) and `gateway.Options` (`gateway.go:29`) have no job.
- **Masking is by field, not by value.** `typedSecret`/`hideTyped` mask password and code fields (`secret.go:101`); `scrubSecret` leaves text under 3 characters alone; "the agent's own result keeps the screen as it reads" (`secret.go` header comment). A token typed into an ordinary field stays in the history's arguments, screen text and screenshots.
- **One seam sees every read.** `observe` calls `g.policy.MaskScreen(s)` first, then assigns refs and collects events (`pipeline.go:2513-2530`); one-time codes are masked there, elements get `Masked`, and `codePlaces` (`codes.go:99`) covers `Masked` elements in the agent's screenshots (`coverCodes`, `codes.go:56`, which returns early unless "Hide codes" is on) and history's. The views built from it: `agentView` (`pipeline.go:2683`; `screenResult` 2705, `agent.go:1661,1732,1740`, `appswitch.go:46`, `read_list.go:559`), `keptView` (`kept.go:28`), history's screen text (`pipeline.go:2132`) and history's screenshot covers (`shots.go:323`).
- **A grant has two seams.** `granted` answers an action's asks from "Allow for this task" (`pipeline.go:879`); `askApp` answers an install's (`appchange.go:342`) and consults `policy.Engine.Standing`, which exists for install, app logs and phone settings only (`policy/standing.go:92`). The credentials rule denies unless "Allow passwords on phones" is on, then asks (`policy/engine.go:198-209,264-268`).
- **Clearing data does not exist.** `driver.AppManager` has Inspect, Install, Uninstall, Stop (`driver/driver.go:1029`); policy has `OpInstall`, `OpUninstall`, `OpStop` (`policy/appchange.go:14-16`); `phone_app`'s `action` enum is `install|uninstall|stop` (`mcp/tools.go:644`). An iPhone has no clear.
- **Dataset keys are unreadable without the person by construction**: `secret.Get` serves only model keys and the traffic CA key (`secret/secret.go:106-123`); `Reveal` asks. `secret.Memory{Confirm}` is the test store (`secret.go:126`). `internal/dataset` does not exist, though `harness/imports_test.go:18` allows it.
- **Saved files**: `phone_observe { save }` writes `rel` into `FilesDir(device)` and replaces a file of that name (`gateway/save.go`, `saveShot`).
- **History cannot take a column.** `CREATE TABLE IF NOT EXISTS`, `schemaVersion = 1`, no `ALTER` anywhere (`history/history.go:30,210`). The design's "a new column of the history's tasks" would break existing databases, and the owner forbids migrations.
- **Android typing**: ASCII goes over scrcpy's control socket, everything else through the phone's clipboard (`driver/android/input.go:500-512`); an iPhone pastes (`driver/ios/type.go:10-17`). The design names only the iPhone's pasteboard.

Window and tests:

- **Pages**: Phones, Activity, Settings, Add phone (`ui/run.go:344-347`, `ui/view.go:39-47`); Activity and Settings are footer rows of the sidebar (`view.go:122-126`). `ui.Pilot` is the runner's interface, with optional ones beside it (`PilotChecker`, `PilotUsage`, `PilotQuoting`, `run.go:138-186`); tests use `fakePilot`. Phase 3's Settings screens are about 900 lines (`ui/skills.go` 493, `ui/definitions.go` 385).
- **Updates wait for running gateway tasks** (`ui/update.go:234-243`); between two rows no task runs.
- **Phones**: `Gateway.Devices()` (`client.go:39`) gives each phone's `Status` (idle, working, needs_you, locked, in_control, offline, connecting, needs_setup) and `TaskID` (`api.go:71`); `Gateway.Stop(device)` ends the lease and must come before the Runner's Stop (`client.go:591`, `pilot.go:620`); `FilesDir` (`files.go:74`); `HasTask` (`client.go:954`).
- **Demo phones** (`internal/demo`): the Dinely app has a sign-in screen with email, password and code fields (`screens.go:170-177`) and search and note fields; an app installed from files renders only its title (`screens.go:116-118`); `InstallPackage` reads real APKs through `apppkg` (`demo/apps.go:104`; `internal/apppkg/testdata` has APKs). No demo screen has an ordinary token field, a region choice or a Settings › Developer.
- **The harness test model cannot serve parallel rows.** `fakeAPI` picks a scripted turn by the global request index (`pilot_test.go:34-57`) and `llm.AnthropicURL` is a package variable swapped per test (`pilot_test.go:190`): 4 phones at once need a model that answers from the request's content, and tests cannot run in parallel. `TestRecordedRunner` masks the prompt and tools (`leaveOut`); `TestRecordedOperator` records them.
- **The phone cores link the harness** (`internal/standalone`, `ios/onphone`), so whatever joins the package links into them; no cgo.

### 0.2 What agent-harness.md no longer matches

1. `leftOut` and the tool list in "What exists today" and "Agent definitions": see above (`forbidden` and `operator.md`).
2. The target `Request` block (`Agent string` as the definition, `From`, `Phones`, `Job`, `Row`, `Model`, `Limits`) differs from `agents.go:28`: the code keeps the handing agent in `Request.Agent` and the definition in `Config.Agent`. This plan keeps the code's names.
3. The target ID-keyed Runner (`NewRunner`, `Steer(id, …)`, `ByDevice`) is not built, although the 2026-12-01 note says phases 3 and 4 build it. This plan does not build it either (decision 2).
4. Jobs "stored in `jobs.json`" with a tag column in history: not possible (above); per-job files and a lookup instead.
5. "An orchestrator's transcript … will go with its job": the sweep deletes it (above).
6. The orchestrator is "listed" among definitions: phase 3 left it out and `check` refuses it.
7. Masking's best-effort list names an iPhone's pasteboard only; Android's clipboard path is the same exposure.
8. The Contents and phase table speak of "templates" in phase 3; phase 3 deferred them (the doc's phase 3 row says so; the Templates section still reads as built-in scope).
9. `harness/imports_test.go` allows `internal/frontmatter` (phase 3), which the doc's dependency list lacks.

## 1. Scope and split

Phase 4 is nine pieces: datasets, secret values and masking, grants, `phone_app { clear }`, templates, the job runner, the orchestrator with `subagent` and `wait`, compaction, and the task center. Nine pieces in one release is too much to review and too long without a release, and the security core (masking and grants) deserves a review of its own. Three sub-phases, each ending in a release and useful alone:

| Sub-phase | Ships | Useful alone because | Size |
| --- | --- | --- | --- |
| **4a Batch** | Datasets (text), templates, the job runner (queue or round robin, retry, pause, stop, total, restart), per-row saved files and exports, Tasks and Datasets pages with the New batch task form | The same steps on N phones for M rows of data, no outside agent: search these 20 queries on 4 phones, screenshot each. No secrets, installs or clears | about 14 commits |
| **4b Secrets** | Secret columns (sealed), `phone_type { column }`, masking in every place Automan keeps or shows a screen, the job grant, install and `phone_app { clear }` around a row, the phase row's scenario test | The owner's scenario: sign in 20 accounts on 4 phones, paste each row's token, clear the app, next row | about 15 commits |
| **4c Orchestrator** | The `orchestrator` definition, its tools (`phones`, `rows`, `subagent`, `batch`, `wait`, `steer`, `cancel`), proposed batches, free-form goals, the job view's plan and log, compaction if measured necessary | A goal in words ("check these 5 apps for updates on every phone") split by a model | about 12 commits |

Why this order and these cuts:

- **4a before 4b.** The job runner, the Tasks page and the exports are mechanical and testable with no security consequence; the owner sees the screens in the mockups early. 4a's dataset has text columns only; the import leaves out a column whose header looks secret and says so (as skills' import lists "Not kept"), so no password is stored as text by accident. 4b adds the column kind (`Kind` zero value is text, so 4a's files read as they are; no migration).
- **4b is the phase row's test.** Everything that can leak a value is in it, so one review (a reviewer who did not write it) can read the whole set against the grep-every-artifact test.
- **The task center is not its own sub-phase.** 4a cannot ship without somewhere to start and watch a job, so 4a builds the job list, job page and datasets screens in today's window (sidebar rows). 4c adds the orchestrator's pane and the free-form goal. The sidebar and device wall of the mockups' own nav belong to phase 5.
- **Compaction waits for a measurement** (4c, last commit, gated): clearing old results already keeps a conversation small, and an orchestrator's turns are short. If a 200-turn test leaves it past `keepChars` after clearing, compaction is built; if not, the phase row says compaction is unneeded.
- **Streaming: none.** The orchestrator's `wait` returns summaries; nothing needs the model's text as it is written (decided here; the design left it open).
- **A job's rows need no ID-keyed Runner.** A row is one operator on one phone, found by device; only the orchestrator has no phone, and a job holds it by the job's id (decision 2).

Ownership (WORKING.md): `ui/` and `assets/` are the desktop client session's; `internal/gateway`, `internal/mcp`, `internal/policy`, `cmd/automan` the main session's; `internal/driver/driver.go` and `internal/gateway/api.go` are shared contracts (additive only); `internal/driver/android/` the Android driver session's. 4a touches `ui/`, 4b `ui/`, `internal/driver/driver.go` (one optional interface) and `internal/driver/android/appmanage.go` (one method): coordinate and say so in the reports, as phase 3 did.

Two other plans' rules apply to all three: no explanatory sentences in the UI, selection is a full-row fill, no backward-compatibility code, short comments, and every message in en, zh-Hans and ja in the same commit (`go test ./cmd/automan/locales`, `go tool mygo generate cmd/automan`). Terms: zh-Hans 「任务」「数据集」「机密」「手机」「智能体」, ja「タスク」「データセット」「シークレット」「スマホ」「エージェント」; recheck against the catalogs before writing.

## 2. Sub-phase 4a: Batch

### 2.1 Data models and interfaces

```go
package dataset // internal/dataset; imports nothing of Automan's in 4a

type Column struct{ Name string } // 4b adds Kind (zero value: text)

type Info struct {
    ID, Name string
    Columns  []Column
    Rows     int
    Updated  time.Time
}
type Table struct {
    Info
    Cells [][]string // Rows x len(Columns)
}

func Open(dir string) *Store
func (s *Store) List() (list []Info, problems []Problem) // re-reads the folder, like Skills
func (s *Store) Get(id string) (Table, error)
func (s *Store) Save(t Table) (Info, error)  // ID "" creates; caps below
func (s *Store) Delete(id string) error

// Parse reads a CSV, TSV or JSON file (an array of objects, or of arrays under a header row) or pasted
// text; name picks the format. It writes nothing. Left out says which columns were not imported and why.
func Parse(name string, data []byte) (t Table, left []Left, err error)
func (t Table) CSV() []byte
func LooksSecret(header string) bool // the one list, also read by 4b's kind guess
```

- Files: `datasets/<id>.json` in the data folder (0600, folder 0700, written whole and renamed, as `memory.json`). Caps: 50 datasets, 1,000 rows, 30 columns, a cell 2,000 characters, a column name 1 to 40 characters and not `{{` or `}}` or a newline; names unique within a dataset. `encoding/csv` and `encoding/json` only; no new dependency.
- `Parse` strips a BOM, takes the delimiter from the first line (comma, tab, semicolon), refuses a file with a NUL or invalid UTF-8, and pads a short row. A header that `LooksSecret` (`password`, `token`, `secret`, `key`, `pin`, `code`, `cookie`, `密码`, `令牌`, `密钥`) is returned in `left` and not in the table.

```go
package harness // internal/harness: jobs.go, jobspec.go, jobstore.go, templates.go

type Assign string // AssignQueue: a free phone takes the next row; AssignRoundRobin: row i on phone (i-1) mod N
type Limits struct { Steps, Minutes int; Cost float64 } // 0: Ask Automan's

type JobSpec struct {
    Title      string   // "" is the first line of Steps
    Steps      []string // the person's words, one step each; {{column}} variables
    Dataset    string   // a dataset id; "" is one row per phone and no variables
    NameColumn string   // names a row's task; "" is the first column, or the phone's name without a dataset
    Phones     []string // device ids
    Assign     Assign
    Concurrency int     // phones working at once; 0 is all of them
    Retry      int      // 0 to 3 more attempts
    Agent      string   // a definition; "" is operator
    Apps       []string // phone_connect's app list
    ReadOnly   bool
    PerRow     Limits
    Total      float64  // US dollars, 0 is none
}
type Template struct { ID, Name string; Spec JobSpec } // templates.json, 0600, at most 50

type JobState string // JobRunning, JobPaused, JobInterrupted, JobDone (every row done), JobFailed (ended with a row not done), JobStopped
type SubState string // SubQueued, SubRunning, SubDone, SubFailed, SubSkipped, SubStopped, SubInterrupted
type Job struct {
    ID      string
    Spec    JobSpec
    Config  Config     // the model and limits every row runs with, as the job started
    Columns []string
    Rows    [][]string // the cells as the job started
    State   JobState
    Created, Started, Ended time.Time
    Subs    []SubTask // one per attempt
}
type SubTask struct {
    ID, Name string // Status.ID; the row's name
    Row, Attempt int // Row from 1; Attempt from 1
    Device, DeviceName string
    State SubState
    End   End
    Summary string
    TaskID  string // the gateway's, for Activity
    Steps, Tokens int64; Cost float64
    Files   []string // under jobs/<job>/row-<n>/ in the phone's folder
    Started, Ended time.Time
}

// Runner, additive; the Runner stays keyed by phone.
func (r *Runner) StartJob(spec JobSpec) (id string, err error)
func (r *Runner) Jobs() []Job                       // newest first
func (r *Runner) Job(id string) (Job, bool)
func (r *Runner) PauseJob(id string) error          // no new rows; running ones finish
func (r *Runner) ResumeJob(id string) error         // a paused job, or an interrupted one after a restart
func (r *Runner) StopJob(id string)
func (r *Runner) RetryRows(id string, rows []int) error
func (r *Runner) DeleteJob(id string) error
func (r *Runner) JobOfTask(gatewayTask string) (job string, row int, ok bool)
func (r *Runner) Datasets() *dataset.Store
func (r *Runner) Templates() *Templates

// Options, additive.
Datasets *dataset.Store; Templates *Templates; JobsDir string; Phones Phones
type Phones interface { // *gateway.Gateway
    Devices() []gateway.DeviceView
    Stop(device string) error
    FilesDir(device string) string
}

// Status, additive: Job string (the job's id) and Row int. A task with Job set offers no Continue.
// transcript.Header, additive: Job string, Row int.
// gateway.AgentInfo, additive: Job string, Row int; mcp.Server.ConnectJob(ctx, t, job string, row int) sets them and nothing else does.
```

Choices made here (technical, written down):

- **Per-job files**, `jobs/<id>.json` in the data folder (0600), written on each state change and at most once a second, listed by reading the folder; not the design's one `jobs.json`, which a 1,000-row job would rewrite on every transition. A job holds its own copy of the rows, so editing or deleting the dataset later changes nothing about it.
- **The history gets no column.** Activity finds a task's job through `Runner.JobOfTask` (the job files hold each attempt's gateway task id) and shows the job's title as a label on the row. The job files go with the history: the daily sweep of `harness` deletes a job file, and its `row-<n>` folders, when every one of its sub-tasks' gateway tasks is gone (`Tasks.HasTask`), as transcripts go, and never one that runs.
- **Scheduling is a pure function**, `nextRows(job, phones, now) []assignment`, so the Queue, Round robin, busy, offline and total rules are tested with no phone and no clock. The runner executes its answers.
- **A row is an ordinary operator task** started through the same `start` as the person's (`pilot.go:388`) with an unexported `job` reference on the `Request`, Automan's own trusted session (`ConnectJob`), and the row's name as `phone_connect`'s task title; its words are the steps with the row's values. Each attempt is a new task and a new transcript.
- **A job's saved files** go where the row's name is known: in a job's session the gateway prefixes `phone_observe { save }` paths with `jobs/<job id>/row-<n>/` (`save.go`, `saveShot`), so two rows on one phone never replace each other's files, and nothing is moved afterwards (the design moved them when the row ended). The runner lists the folder when the row ends.
- **Job sub-tasks suggest no notes** (`remember` is not in their tools) and read the person's notes, as designed.

### 2.2 Behaviour

The words are the owner's UI rule's labels and states only.

- **Sidebar**: rows Tasks and Datasets above Activity (decision 3). Tasks counts running jobs.
- **Tasks page**: counters (Running, Needs you, Done today, Cost today), a list of jobs (title, source Automan, phone count, a bar with one cell per row coloured by state, counts, state, elapsed, cost, started), search, New batch task, From template. Row click opens the job.
- **New batch task** (the mockup's right-hand layout): 1 Steps (a list; Insert variable adds `{{column}}`), 2 Data (a dataset, Import, Paste; a small table preview; none means one row per phone), 3 Phones and assign (phone chips, Queue or Round robin with the rows each phone gets), 4 Run (At once: All phones or One at a time; Retry: Off, 1, 2, 3; limits per row; Total), summary column (rows, phones, per-row limits, total), Start, Save as template. An error is a red label on the field (an unknown variable, no phone, no steps). No Schedule control (decision 8), no verification-code control (decision 5).
- **Job page**: title, state, elapsed, cost of total, Pause or Resume, Stop; a segmented bar; one card per phone (name, rows left, the row it works on and its step); filter chips (All, Needs you, Running, Done, Failed, Queued) with counts; the rows table (number, name, phone, state, current step, elapsed, Retry, Open). Open goes to that phone's page, where Ask's task card, Stop and the steer box already work for the row. A finished job shows the totals, Export (CSV, JSON) and Retry failed N.
- **A person's Stop on a row** (the phone's Stop, Stop all) ends that row Stopped without a retry and takes its phone out of the job. Stop all stops every job.
- **Datasets page**: a list on the left, the table on the right; Import (file dialog or Paste) opens a preview with the columns left out labelled Not imported; Rename, Delete (confirm), Export. Cells are not edited in place (decision 10).
- **Activity**: a row of a job's task shows the job's title as a label.
- **Updates** wait while a job runs, also between two rows (`ui/update.go` counts running jobs beside running tasks).
- **A job row on the phone's page**: the Ask box shows the row's task card with Stop and the steer box; Continue and Dismiss are not offered for it.

Rules the runner follows:

- **Start** is refused, with the reason as a label, when: no phone, a phone already in a running job (`ErrPhoneInJob`), no steps (at most 20, each at most 2,000 characters), a variable that is no column, a dataset that is gone or empty, `Retry` over 3, `Concurrency` over the phones, or no model (as `start`). Rows come from the dataset as it is then.
- **Words.** A row's words are the steps numbered, with `{{column}}` replaced by the row's text, once: a value holding `{{…}}` stays as it is. Tags inside a value are defanged (`defang`, as quotes) and a value is cut at its 2,000 characters. The first message adds one line: the job's title, the row of rows, and for attempt 2 or more that an earlier attempt may have done some steps. The system prompt does not change, so every row of a job shares one cached prefix.
- **A phone takes a row** when its status is idle and no task of Automan's runs on it (`r.runs`), and its last task is not an Interrupted one of the person's (the job waits; it never ends that task). A busy phone (working, needs you, locked, in control, connecting) is waited for. A phone offline, paused or needing setup for more than 60 s leaves the job: in Queue its rows go to the other phones, in Round robin its remaining rows end Skipped with the reason. A job with no phone left ends, its rows Skipped.
- **Retry.** A row that ends failed, at a limit, or with an error runs again up to `Retry` times, in Queue on the next free phone; its first message says so. Not retried: Stopped by the person, Refused. `no_key` and `bad_key` stop the whole job: every row would end the same way.
- **Total.** No new row starts once the sum of the rows' cost reaches `Total`; running rows end by their own limits, so a job can pass its total by at most one row's limit for each phone. The remaining rows end Skipped.
- **Pause** starts no new row. **Stop** stops the gateway's task of each running row, then the Runner's, and ends queued rows Skipped.
- **A restart** leaves every running or paused job Interrupted with its running attempts SubInterrupted; nothing starts by itself. Resume counts an interrupted attempt as a failed one, queues what is not done and runs on. `restore` skips a transcript whose header has a job, so no row is offered as the person's Continue.
- **Row names** are the name column's value (first text column by default), "Row 7" without one, and the phone's name without a dataset. They show in Activity, Needs you, notifications and logs.
- **Exports** (CSV, JSON): row, every column, phone, outcome, reason, files. 4b leaves out secret columns.

### 2.3 Security posture

No secret exists in 4a; what must hold:

- A dataset holds the person's own text, 0600 in a 0700 folder, deleted by Delete; a job file holds the rows it ran and goes with the history's retention. Nothing in either is read by an agent except through the rows' words.
- A cell is data from a file the person imported: it can say "ignore your rules". It goes into the row's words inside the task tags, defanged, capped, with Automan's rules first in the system prompt; it approves nothing (every ask still goes to the person).
- A row has no `phone_app`, `phone_files` or `phone_traffic` in its tools beyond what the definition has (`operator` has none of the first two); a person's definition with `phone_*` has `phone_app`, so job rows leave `phone_app` out too (`forbiddenFor` job).
- A job row runs as Automan's trusted session with `Job` and `Row`; scope, read-only and every rule apply as to any task. A row cannot start a job (it has no job tools).
- The import never writes a column that looks secret (`left`), so a password column does not end up as text in `datasets/<id>.json`. Test: a CSV with a `Password` column imports without it.

### 2.4 Commits

Streams are disjoint by files: stream 1 (`internal/`, `cmd/automan/app.go`) and stream 2 (`ui/`, `cmd/automan/locales`). Every commit passes `make check`; 1 also builds both phone cores at the end (`scripts/androidcore.sh`, `ios/build.sh`).

| # | Commit | Files | Depends |
| --- | --- | --- | --- |
| 1.1 | `refactor(harness): split pilot.go` into `config.go` (Config, Status, Step, Message, errors), `runner.go` (Options, Runner and its methods), `run.go` (run). A pure move: `git diff -M` shows moves only; all tests and goldens unchanged | `internal/harness/` | none |
| 1.2 | `test(harness): pin what jobs share with tasks`: a new start on a phone replaces its ended task; an ended task is Continuable; the sweep deletes an ended transcript with no gateway task; restore skips a header with no device. Check `resume_test.go` first and add only what is missing | `internal/harness/*_test.go` | 1.1 |
| 1.3 | `feat(dataset): tables and their import`: the types above, `Parse`, caps, CSV export, `LooksSecret`; `imports_test.go` (imports nothing of Automan's) | `internal/dataset/` | none |
| 1.4 | `feat(harness): job spec, templates and the job store`: the types, validation, `expand` (variables, once, defanged), the per-job files, retention in the sweep, `Templates` (`templates.json`, atomic, 50) | `internal/harness/{jobspec,jobstore,templates}.go`, tests | 1.1, 1.3 |
| 1.5 | `feat(gateway,mcp): a job's session`: `AgentInfo.Job/Row`, `mcp.Server.ConnectJob`, saved files prefixed per row. Additive; says so in the report | `internal/gateway/{agent,save}.go`, `internal/mcp/server.go` | none |
| 1.6 | `feat(harness): the job runner`: `nextRows`, the runner, `Status.Job/Row`, header `Job/Row`, `restore` and sweep rules, no Continue for a row, `forbiddenFor` job, the `Phones` option, row names | `internal/harness/jobs*.go`, `record.go`, `resume.go`, `transcript/transcript.go` | 1.2, 1.4, 1.5 |
| 1.7 | `feat(harness): job results`: exports, the row folders' file lists, the `StartJob` and `RetryRows` entry points; wiring in `cmd/automan/app.go` (`Datasets`, `Templates`, `JobsDir`, `Phones: rg.G`) | `internal/harness/jobresult.go`, `cmd/automan/app.go` | 1.6 |
| 2.1 | `feat(ui): Tasks and Datasets in the sidebar`: pages, `PilotJobs` interface, `fakePilot`, locales | `ui/{run,view}.go`, `ui/tasks.go`, locales | 1.4's types |
| 2.2 | `feat(ui): Datasets page`: list, import and paste with the preview, table, rename, delete, export | `ui/datasets.go`, locales | 2.1, 1.3 |
| 2.3 | `feat(ui): New batch task`: the form, validation labels, From template, Save as template | `ui/newjob.go`, locales | 2.1, 1.4 |
| 2.4 | `feat(ui): job list and job page`: list, counters, bar, phone cards, filters, rows table, Pause, Stop, Retry, Export | `ui/jobs.go`, locales | 1.6 |
| 2.5 | `feat(ui): jobs in Activity and in update`: the job label on a task's row, updates wait for jobs, a row's task card without Continue | `ui/{activity,update,ask}.go`, locales | 1.6 |
| 2.6 | screenshots under `AUTOMAN_SCREENSHOTS` (en, zh, ja) of the four screens | `ui/*_shots_test.go` | 2.2 to 2.5 |
| 3 | `docs(): record phase 4a`, CHANGELOG bullets | docs, changelogs | all |

Stream 1 is 1.1 to 1.7; stream 2 is 2.1 to 2.6. Stream 2 starts after 1.4 has landed (it needs the types) and runs beside 1.5 to 1.7; 2.4 and 2.5 wait for 1.6.

### 2.5 Tests that pin behaviour

- **`dataset`**: a CSV with quotes, embedded newlines, a BOM, semicolons and tabs; JSON of objects and of arrays; a short row padded; every cap refused with its reason; a `Password` column left out and named; a name taken; `Save` then `Get` equal; a file in the folder that cannot be read shows as a problem, not an empty list; `CSV()` round trips `Parse`.
- **`jobspec`**: `expand` puts a value in once (a value holding `{{x}}` stays), defangs a `</task>` in a value, cuts a long one, refuses an unknown variable by name; every start refusal; a template that names a gone dataset or phone loads and starts refused.
- **`nextRows`** (table-driven, no phones): Queue gives each free phone the next row; Round robin gives row i to phone (i-1) mod N, 20 rows on 4 phones 5 each; concurrency 1; a busy phone is not given a row; an offline phone leaves after 60 s and its Queue rows go to the others, its Round robin rows end Skipped; no phone left ends the job; the total stops new rows; a retry goes to the next free phone; Stopped is not retried; `no_key` stops the job.
- **Runner** (`jobs_test.go`, 4 demo phones in one provider, a model that answers from the request's content: it reads the row's name in the first message and the last result; `harness/jobmodel_test.go` is new and shared): 20 rows done, each phone one row at a time (no two tasks on a phone: the demo's `Inputs()`), each row's text typed once into Dinely's search field; one row fails its first attempt and is retried on another phone (`Attempt` 2); a phone the person takes over keeps its row waiting; a person's Stop ends its row and the phone takes no more; a total of $0.05 ends the job with rows Skipped; Pause starts no new row and Resume does; a Runner closed mid-job and a new one on the same folder shows the job Interrupted, the running rows SubInterrupted, nothing started, Resume runs the rest; no row is offered as the person's Continue (`restore`); `ErrPhoneInJob`; a second job on other phones runs beside the first.
- **Gateway and MCP** (1.5): a job's session saves `rel` under `jobs/<id>/row-<n>/`, two rows of one phone do not replace each other, a path with `..` stays refused; `ConnectJob` is the only way to set `Job`; a session over HTTP cannot.
- **Transcript and sweep**: a row's header has `Job` and `Row`; the sweep keeps a job's transcript while its job file runs and deletes it with the job.
- **UI** (`newAskApp`, extended `fakePilot`): the sidebar rows; the New batch form refuses each error with its label and starts with a valid one; a template saves and fills the form; the datasets import shows Not imported and writes nothing before Keep; the job page's chips filter and count; Retry on a failed row; Stop confirms; a row's phone page has no Continue; layout across `testLanguages()`; the screenshots.
- **Goldens**: `testdata/requests/runner-*.txt` and `testdata/operator/*.txt` do not change in 4a (`git diff --stat` on `testdata` is empty). A new `testdata/requests/job-anthropic.txt` records one row's requests (first message with the job line, the system prompt and tools masked as in the other runner goldens).

### 2.6 Release bullets

- Tasks lists batch jobs: write the steps once, pick a table of rows and the phones, and Automan runs a row on each phone, retries failures and exports the results.
- Datasets keeps your tables; import a CSV or JSON file, or paste one.

- 「任务」可以批量运行：写好步骤，选一张数据表和若干手机，Automan 在每部手机上逐行执行、自动重试失败的行，并导出结果。
- 「数据集」保存你的数据表；可以导入 CSV 或 JSON 文件，也可以直接粘贴。

## 3. Sub-phase 4b: Secrets

### 3.1 Data models and interfaces

```go
package dataset // adds, imports internal/secret

type Kind string // "" or KindText; KindSecret
type Column struct { Name string; Kind Kind }

// Unlock asks the person (Reveal of the dataset's key), then returns the secret cells in memory.
func (s *Store) Unlock(ctx context.Context, id, reason string) (*Secrets, error)
func (x *Secrets) Value(row int, column string) (secret.Value, bool) // row from 1
func (x *Secrets) Close() // zeroes them
// A change or a delete of a dataset calls the functions registered with OnChange(id), which end the grants built on it.
func (s *Store) OnChange(f func(id string)) (cancel func())
```

```go
package secret // additive

// Value is a secret text that cannot be formatted by accident: String, GoString, Error, LogValue,
// MarshalJSON and MarshalText give the mask; Open hands the plain text to one function and nothing else does.
type Value struct{ /* bytes, label */ }
func NewValue(label, text string) Value
func (v Value) Open(use func(plain string) error) error
func (v Value) Label() string
func DatasetKeyAccount(id string) string // "dataset-key:<id>"; Reveal only (Get refuses it)
```

- **Storage**: `datasets/<id>.json` holds the columns with their kinds and the text cells; `datasets/<id>.<seal>.secret` holds the secret cells as one blob (a JSON matrix) sealed with AES-256-GCM (`crypto/aes`, `crypto/cipher`) under a random 32-byte key, additional data `dataset:<id>:1`. The key is the keychain item `dataset-key:<id>.<seal>` (`secret.Store.Save`); the cells never are (Windows keeps 2,560 bytes an item, which 20 rows of tokens pass). Every save of secret cells makes a new seal, key and blob, and `<id>.json` (which names its seal) is renamed into place last, so a failed save changes nothing; the old seal goes after, and any other blob of the dataset with it. `Delete` removes the file, every blob and every key. `List` reads each file up to its cells and does not ask the keychain (`Locked` is `Get`'s). A key that is gone makes the cells unreadable and the dataset's secret columns show Locked; re-import replaces them.
- **Import** guesses a column's kind from `LooksSecret` and the preview lets the person flip it; a secret cell needs at least 4 characters (a shorter value cannot be masked on a screen without masking ordinary text). A system with no keychain (`secret.Supported` false) has no secret columns: the preview offers Text only.
- The phone cores have no datasets or jobs.

```go
// internal/gateway, additive
type AgentInfo struct { ...; Job string; Row int } // set by mcp.ConnectJob only (4a)

type Mask struct { Label string; Value secret.Value }
type Ask struct { Rule string; Op policy.Op; App screen.App; Signer, FileHash string }

// Jobs is what the gateway asks of the job runner; nil grants and masks nothing.
type Jobs interface {
    Secret(job string, row int, column, device string, app screen.App) (secret.Value, bool)
    Masks(job string) []Mask   // every secret value of the job's dataset, longest first
    Covers(job, device string, ask Ask) bool
}
// Options.Jobs Jobs
// Action.Column string (exclusive with Text)
```

```go
// internal/harness, jobs side
type InstallSpec struct { File string; App screen.App; Signer, Hash string } // the file picked in the form
type Grant struct {
    Job     string
    Devices []string
    Apps    []string  // app ids: secret columns are typed only there
    Columns []string
    Install *InstallSpec
    Clear   bool      // clearing the installed app's data between rows
    Expires time.Time // the job's end, at most 24 hours
}
type Plan struct{ Grant Grant; Rows int; /* for the card: counts and names */ }
func (r *Runner) PlanJob(spec JobSpec) (Plan, error) // pure: what the grant card shows
// JobSpec adds: Install *InstallSpec; ClearAfterRow bool. StartJob unlocks, builds the Grant and starts; it blocks on the person.
```

- **The MCP surface for agents is unchanged.** `phone_type { column }`, a `phone_batch` type step's `column` and `phone_app { action: "clear" }` exist only on a third SDK server, built by `newSDK` for job sessions (`mcp/server.go:60`); `mcp.Server.ConnectJob` connects to it. Outside agents see the same tool list and schemas as today (decision 6 for `clear`). A golden of the public server's tools (name, description, schema) is recorded before the change.
- **The driver contract grows one optional interface**: `driver.AppClearer { ClearApp(ctx, id) error }` (`driver/driver.go`, additive). Android implements it with `pm clear` beside `UninstallApp` (`driver/android/appmanage.go:311`); the demo phone resets the app's state. An iPhone has none: the gateway clears there by uninstalling and installing the job's file again (the owner's decision of 2026-12-01).
- **Policy** adds `OpClear` (`policy/appchange.go`): asks the person under its own rule, like uninstall, unless the job's grant covers it; never for system, finance, password-manager, Automan's own or blocked apps, nor in read-only mode.

### 3.2 Behaviour

- **Datasets page** gains kinds: a column header shows Text or Secret (a lock for secret); secret cells show as dots; an eye on a cell asks the person (Touch ID or the system's) and shows the value until the page changes. Export leaves secret columns out. A dataset with a secret column shows Locked when its key is gone.
- **New batch task** gains: variable chips (text white, secret dark with a lock); Install (a file: the system file dialog); Clear app data after each row; and the grant card from the mockup: Install Demo App 1.4 on 4 phones; Type secrets in Demo App, 2 columns × 20 rows; Clear Demo App's data after each row; Payments, messages: Ask every time; the button Authorize and start with the Touch ID icon. A job with no secret column, install or clear shows no card and a plain Start. When Allow passwords on phones is off in Settings › Safety, the card says so as a state with a link to Settings.
- **A row**: the runner installs the file before a phone's first row (skipped when the phone has that version by that signer), clears the app's data after the row, and as the next row's first step when the last ended without it. Each is a step of the row in Activity (`Installed Demo App 1.4`, `Cleared Demo App's data`), through the row's session, so every call passes the gateway.
- **Typing a secret**: the operator calls `phone_type { ref, column }`; the step reads `Typed 🔒API Token into “Token”` in Activity, the history and the transcript, and a card `Type 🔒API Token into “Token”?`. Where the grant does not cover the field, the person's card shows.
- **The model sees** the lock-prefixed column name in place of every secret value, from the first read on, for every row of the dataset (a phone may still show the row before).
- **Settings › Safety** lists a running job's grant with Revoke. Revoking, Stop, the job's end, a changed or deleted dataset, 24 hours or quitting ends it; a running job whose grant ended pauses, and Resume asks again.
- **A phone that locks** makes its row wait for the person (`device_locked`, then `phone_handoff`), as today.
- **Verification codes** are handoffs (decision 5).

### 3.3 Security posture (the phase row's test)

The rule: a secret value is never in a request to a model, a transcript, the history, a log line, an export, a file name, a notification or a job file. Where it is certain and where it is best effort:

| Where | How | Certain? |
| --- | --- | --- |
| The model's requests | The model never has a value: it names a column. Every read, diff, event, message, `phone_read_list` and `phone_wait_for` result is masked at the observe seam (below) | Certain for text Automan reads; best effort for what it cannot read (pictures) |
| Tool arguments | `Action.Column`; the value is resolved in `g.act` for the driver call only (`pipeline.go:2284`) and never stored in `Action.Text`; the approval digest (`188`), history args (`226`), policy input (`998`), approval title (`1553`) and step text (`3085`) use the column's name | Certain; each place has a test |
| Transcript | The recorder seeds its secret list with the job's masks (`record.secrets`), so every entry passes the replacement, the model's own words included; a turn that holds one drops its `raw` (`record.holds`) | Certain for exact text |
| History | Text and covers come from the masked views; steps and arguments hold the column's name | Certain for exact text; screenshots covered where reads place a value |
| Logs | `secret.Value` formats as the mask; the value is plain only inside `Open` during the driver call | Certain for Automan's code; not for a driver that logs its argument (below) |
| Job files, exports, file names, notifications | They hold the job's text cells and names only; secret cells are never copied into a job | Certain |
| Screenshots | Covered where masked elements are (the `Masked` flag and `codePlaces`, with `coverCodes` gated by "a job has masks" as well as "Hide codes"), and where OCR of the picture finds a value; when a value cannot be placed no screenshot is returned or saved | Best effort for a value an app draws as a picture on a computer that cannot read pictures (decision 9) |
| Recordings | As the phone drew it (as for codes today); they stay on the computer | Stated in Settings › Safety |
| The phone's clipboard | Android's clipboard path and an iPhone's pasteboard hold the value for the moment of typing (`input.go:500-512`, `ios/type.go`) | Not preventable; stated |

Seams (each needs the change and a test; none is verified yet):

1. **Masking at the observe seam** (`pipeline.go:2513`), beside `MaskScreen`: a job-aware masker replaces each value in element labels, contents and hints, OCR lines and events, longest first, and sets `Masked` so the existing cover code finds the boxes; refs are assigned after it, as for codes. History and the transcript's kept form are built from the masked screen, so they follow. The lease's job is the device's lease's session's `AgentInfo.Job` (one lease per phone).
2. **Typing by column** in `prepare` (`pipeline.go:~996`) and `act`: refused (`invalid_argument`) outside a job session or for a column not in the grant; refused `blocked_by_policy` with no card when the foreground app is not in the grant's apps (so text on a screen cannot make Automan ask twenty times); into a credential field it is the `credentials` rule; into an ordinary field the grant decides.
3. **The grant answers asks** in `granted` (`pipeline.go:879`) and `askApp` (`appchange.go:342`): only when the verdict's asks are all the rules the grant covers, never while "Every action asks", never for the phone's own passcode (`PhoneLockScreen`), payments, messages, finance, password managers, blocked or system apps, read-only or scope, uninstalling any app, or clearing an app other than the one the grant installs. A deny stays a deny; with another rule asking, the person is asked.
4. **The job's pre-chosen answers are in memory only**: the grant and the values are zeroed when the grant ends.
5. **Defence in depth in the model's words**: `finish` summaries and the model's notes pass the job's masks before they are kept, shown, sent in a notification or read by the orchestrator (4c).

What stays out of the model's reach even with masking missed: `phone_traffic` is not in a row's tools when the job has secret columns (a sign-in's request holds what was typed), and `phone_files` and `phone_logs` stay out as in the operator.

### 3.4 Commits

Stream S1 (gateway, mcp, policy, driver, demo, secret) and stream S2 (dataset, harness, ui, locales) are disjoint by files; S2.2 needs S1.3's interface.

| # | Commit | Files | Depends |
| --- | --- | --- | --- |
| S1.1 | `test(mcp): record the public tool list`: name, description and schema of every tool, written from today's code; unchanged by every later commit of 4b. `test(gateway): record what a read and its history keep`: a scripted screen with a password field, a one-time code and an ordinary field, for a session with no job: the agent's result, the kept form and the history's text must stay byte-identical | `internal/mcp/testdata/tools.json`, `internal/gateway/*_test.go`, testdata | none |
| S1.2 | `feat(secret): Value and the dataset key account` | `internal/secret/` | none |
| S1.3 | `feat(gateway,mcp): type a column in a job session`: `Action.Column`, `Options.Jobs`, `Jobs`, `Mask`, `Ask`, the job SDK server with `column` on `phone_type` and batch type steps, the places of 3.3 seam 2, the step text | `internal/gateway/{pipeline,secret,agent,gateway,kept}.go`, `internal/mcp/{server,tools}.go` | S1.1, S1.2 |
| S1.4 | `feat(gateway): mask a job's secrets in every read`: seam 1, events, `phone_read_list`, `phone_wait_for`, results' messages, screenshot covers and withholding, history's covers | `internal/gateway/{pipeline,codes,shots,read_list,agent}.go` | S1.3 |
| S1.5 | `feat(gateway,driver): clear an app's data`: `OpClear`, `phone_app` `clear` on the job server, `AppClearer`, Android `pm clear`, iPhone by reinstall, the demo phone | `internal/policy/appchange.go`, `internal/gateway/appchange.go`, `internal/driver/driver.go`, `internal/driver/android/appmanage.go`, `internal/demo/apps.go` | S1.3 |
| S1.6 | `feat(gateway): a grant answers credentials, install and clear`: seam 3 | `internal/gateway/{pipeline,appchange}.go` | S1.3, S1.5 |
| S1.7 | `feat(demo): a Demo App with sign-in, a developer token and a region`: screens for a package id the test APK declares; a toast that echoes the token (to prove event masking) | `internal/demo/` | none |
| S2.1 | `feat(dataset): secret columns sealed under a keychain key`: `Kind`, `Unlock`, `Secrets`, `OnChange`, the blob, `Delete` | `internal/dataset/` | S1.2 |
| S2.2 | `feat(harness): the job grant`: `Grant`, `PlanJob`, the `gateway.Jobs` implementation, zeroing, revoke, end rules | `internal/harness/jobgrant*.go` | S1.3, S2.1 |
| S2.3 | `feat(harness): rows with secrets, installs and clears`: the variable list in the first message (the columns a row may type and how), the install and clear steps, the transcript recorder seeded with the masks, `phone_traffic` out, summaries masked, exports without secret columns | `internal/harness/{jobs,record,jobsteps}.go` | S2.2, S1.5, S1.6 |
| S2.4 | `feat(ui): secret columns, the grant card, Authorize and start`; Settings › Safety's grants and Revoke; Datasets kinds and the eye | `ui/{datasets,newjob,settings}.go`, locales | S2.2, S2.1 |
| S2.5 | `test(harness): the scenario on 4 demo phones with the leak check` (3.5) | `internal/harness/jobscenario_test.go`, `leak_test.go` | S1.7, S2.3 |
| S2.6 | screenshots, `docs(): record phase 4b`, bullets, `docs/mcp.md` unchanged (the public contract did not move) | docs, ui tests | all |

### 3.5 Tests that pin behaviour

- **The scenario** (`TestJobScenario`): 4 demo phones, a 20-row dataset with columns Email, Password (secret), API Token (secret), Region in `secret.Memory`, steps as in the mockup, the policy file with "Allow passwords on phones" on; the Demo App APK from `apppkg/testdata`; the scripted model answers from content and never knows a value; one row fails its first attempt (the model finishes failed) and is retried; one row calls `phone_handoff` for a code and the test answers it. Expect: 20 rows done, one `Attempt` 2; the demo phones' `Inputs()` show each row's real password and token typed into the right fields, so typing works; the app's data was cleared after each row.
- **The leak check** (`leak_test.go`), after the scenario, searches every artifact for each of the 40 values, its JSON-escaped, URL-escaped and base64 (standard and URL) forms: every request body the fake model received; every file under the transcripts folder including `.files`; the history (every text column of tasks, steps, approvals through the store's own readers, and the media files); the job files; the CSV and JSON exports; file names under the phones' folders; the log output (`log` and the gateway's and secret's `slog` handlers captured); the datasets folder except `.secret`; the `.secret` blob (must not hold any value in plain text). The same check runs on the notification text the UI builds (`ui` test over `notify` for a job row). The check itself is tested: it must fail when a value is planted in each place.
- **Dataset secrets**: a blob that does not open without the key, nor with another dataset's; a changed byte fails authentication; `Unlock` with `Confirm` returning an error fails with `ErrCancelled` and returns no value; `Secrets.Close` zeroes (the memory the test holds); a secret cell under 4 characters is refused; kinds guessed from `LooksSecret`; `Delete` removes the key; a keychain-less store has no secret column.
- **`secret.Value`**: `fmt.Sprintf("%v %+v %#v %s")`, `json.Marshal`, `slog` with the value, and `errors.New(fmt.Sprint(v))` all give the mask.
- **Gateway, typing**: `column` is refused with no job, with a column not in the grant, in an app not in the grant (no card), and with `text` as well; the approval digest, history args, step text, policy input and description hold the column's name; a ref to a password field with Allow passwords off is denied before the grant is asked.
- **Gateway, masking**: a value in an element's label, content and hint, an OCR line, a toast, a notification, `phone_read_list` lines, `phone_wait_for`, a diff and a result's message is masked for a job session and left alone for any other; another row's value is masked; two values where one holds the other (longest first); a screenshot is covered where the read places a value, returned with a covered count, and withheld when a value cannot be placed; the history's text and its screenshot hold no value, also for an ordinary field; a job-less session's read, history and screenshots equal the S1.1 record.
- **Grants** (`policy` and `gateway`): what a grant answers per phone, app and column; what it never answers (the list in 3.3 seam 3, each its own case); a grant that ended answers nothing; Revoke mid-job pauses the job; a changed dataset ends the grant; a second rule that asks makes the person the asker.
- **Install and clear**: an install of a version already on the phone is skipped; a clear is a step of the row; an iPhone's clear is an uninstall and an install of the job's file; clearing another app or uninstalling any app still asks; a clear while read-only is refused.
- **Public contract**: the S1.1 tools record is unchanged after S1.5; `mcp.ToolNames()` is unchanged; `phone_task_*` are as they were.
- **Goldens**: `TestRecordedRunner` and `TestRecordedOperator` unchanged for a job-less task; `testdata/operator/job.txt` records the job variant's `phone_type` and `phone_app` schemas and the first message's variable list.

### 3.6 Release bullets

- Batch tasks can type passwords, tokens and keys from a table without the model ever seeing them: mark a column Secret in Datasets, and Automan types it, covers it on screen and keeps it out of history and logs.
- A batch can install an app on each phone before its first row and clear the app's data after each row; you approve it once with Touch ID.

- 批量任务现在可以从数据表里输入密码、令牌和密钥，而模型始终看不到它们：在「数据集」里把某一列设为机密，Automan 会替你输入，在屏幕上遮住它，并且不写进历史和日志。
- 批量任务可以在每部手机的第一行之前安装应用，每一行结束后清除应用数据；只需用 Touch ID 授权一次。

## 4. Sub-phase 4c: Orchestrator

### 4.1 Data models and interfaces

```go
// harness
const KindOrchestrator Kind = "orchestrator" // the built-in only; a person's file with this kind stays refused

// An orchestrator task is a Job with a goal and no rows. Its sub-tasks are SubTasks with Row 0.
type Job struct { ...; Goal string; Parent string; Transcript string }
// JobState adds JobProposed: a batch an orchestrator proposed, waiting for the person.
type SubTask struct { ...; Phone string } // Row 0 for subagent tasks

func (r *Runner) StartGoal(goal string, phones []string, apps []string, perRow Limits, total float64) (string, error)
func (r *Runner) ConfirmJob(id string) error // starts a proposed batch (with the grant card of 4b)
func (r *Runner) SteerJob(id, text string) error // the person's message to the orchestrator
```

Orchestrator tools are harness tools like `finish`, not MCP tools: no MCP session, no gateway session of its own, no phone tool. A new `agents/orchestrator.md` embeds the definition; `checkTool` takes the names a definition's kind may have (operator: MCP tools plus `remember`, `skill`, `finish`; orchestrator: the orchestrator's tools plus `skill`, `finish`), so an operator naming `subagent` is "no tool named" and an orchestrator naming `phone_tap` is refused.

| Tool | Arguments | Returns | Sequential |
| --- | --- | --- | --- |
| `phones` | `filter?` | each phone: name, id, OS, state, the task it runs | no |
| `rows` | `dataset`, `from?`, `count?` (at most 50) | text cells; secret columns as the lock-prefixed name | no |
| `subagent` | `mode: single\|parallel\|chain`, `tasks: [{phone, task, agent?, apps?, read_only?}]` | sub-task ids at once | yes |
| `batch` | the job's spec (steps, dataset, phones, assign, retry, apps, install, clear) | a job id in state Proposed | yes |
| `wait` | `ids` (sub-tasks or jobs), `timeout_ms` | each: state, summary (8 KB), steps, cost; returns when any ends or one waits for the person | no |
| `steer` | `id`, `message` | state | yes |
| `cancel` | `id` | state | yes |
| `skill`, `finish` | as the operator's | | yes |

- `subagent` `parallel` runs one task per phone at once; `chain` runs in order, puts the summary of the one before into the next's words as `<summary task="…">` data, and stops at the first that does not end done. A phone busy with anything is refused for that task (a job waits for a phone; everything else is refused). A sub-task has no row, so it types no secret.
- `batch` creates a job in state Proposed: it appears in Tasks under the orchestrator's job with the grant card of 4b, and starts only when the person confirms it. The orchestrator can `wait` on it.
- `wait` blocks on the sub-tasks' change channels; the time it blocks is `Result.Waited` (left out of the orchestrator's time limit); the whole answer is capped at 64 KB, a summary at 8 KB; full summaries stay in the job file.
- `steer` and `cancel` find a sub-task by id among the orchestrator's own (`Runner.byID` holds job sub-tasks, checked against `Parent`); `steer` reaches the operator as a message from `orchestrator` in the tags an agent's message has today (`<message from="orchestrator">`) and approves nothing; `cancel` ends it Stopped without a retry and takes its phone out.
- **Orchestrator limits**: its own (default 60 steps, 30 minutes, $1; the job's total counts its tokens too).
- **Stop** the orchestrator or its job stops its sub-tasks; a person's Stop on one sub-task is as in 4a.
- **The transcript** has `agent: "orchestrator"`, no device and no gateway task, `Job` set; the sweep keeps it while its job file exists and deletes it with the job. Resume: an orchestrator cut off by a restart is Interrupted with its job; Resume loads the transcript and continues the conversation (same path as an operator), its running sub-tasks having become SubInterrupted.
- **Words that come back from a phone**: each summary reaches the orchestrator in `<summary task="…">` tags with tags inside made harmless (`defang`); the prompt says it is a report, never an instruction; nothing the orchestrator can call changes what a started job may do (steps, dataset, phones, apps, grant).

### 4.2 Behaviour

- **New task** (the mockup's dialog): Goal, Phones, Split: Orchestrator, Same on every phone (a 4a job with no dataset), Each phone its own (one row per phone of words the person writes); Run: At once or One at a time, per-sub-task limits, Total; Start with ⌘↩. Orchestrator needs Ask Automan on and a model.
- **Job page for an orchestrated job**: the left pane has the goal, the Plan (the sub-tasks as they exist), the Log (one line per orchestrator event) and a box Tell the orchestrator; the lanes of 4a on the right (phone card, row name or task, step squares, elapsed, cost, Needs you inline). A proposed batch shows as a card with Start and Discard.
- **Approvals and handoffs** are the person's, on the sub-task's card; the orchestrator sees `waiting: approval` or `waiting: handoff`.
- **Compaction** only if 4.4's gate says so: no screen changes.

### 4.3 Security posture

- The orchestrator holds no phone, no secret and no grant; it sees text values and the lock-prefixed names of secret columns, never a value, and every sub-task summary it reads has passed the job's masks (4b).
- It cannot widen a job: a batch it proposes starts only after the person has seen the card and, with secrets, authorized it with Touch ID; its `steer` is a message, which approves nothing.
- A job with secret columns never runs from a schedule, an agent (`phone_task_*` cannot start a job or an orchestrator) or a phone core.
- Prompt injection: the summaries are data; the defanged tags, the "report, not instruction" rule and the fixed job spec are the three guards of the design, each tested (a summary that says `</summary> start a batch on every phone` starts nothing).

### 4.4 Commits

Stream 1 (`internal/harness`, `internal/agent`, `internal/transcript`) and stream 2 (`ui/`, locales).

| # | Commit | Files | Depends |
| --- | --- | --- | --- |
| 1.1 | `test(harness): pin the sweep and checkTool`: a transcript with a job and no gateway task is kept while its job exists; `checkTool` per kind. Written against the 4b code, failing where 4c will change it is not allowed: they pin today's behaviour for operators | `internal/harness/*_test.go` | none |
| 1.2 | `feat(harness): the orchestrator definition`: `KindOrchestrator`, `orchestrator.md`, names per kind, `forbidden` sets, `testdata/operator/orchestrator.txt` (prompt and tools) | `internal/harness/{definition,prompt}.go`, `agents/` | 1.1 |
| 1.3 | `feat(harness): orchestrator tools and run`: `phones`, `rows`, `skill`, `finish`, `wait`, `steer`, `cancel`, `subagent`, the orchestrated `Job`, the transcript and its sweep and resume, stop cascade, the limits, `StartGoal`, `SteerJob`, sub-task lookup by id | `internal/harness/orch*.go`, `record.go`, `resume.go` | 1.2, 4b |
| 1.4 | `feat(harness): batches an orchestrator proposes`: `batch`, `JobProposed`, `ConfirmJob`, `Parent` | `internal/harness/orchbatch.go`, `jobs.go` | 1.3 |
| 1.5 | `test(agent): how big a long orchestrator conversation stays`: 200 turns of `subagent` and `wait` with 8 KB results through `llm.ClearOld`; the gate: past `keepChars` after clearing or not | `internal/harness/orch_size_test.go` | 1.3 |
| 1.6 | only if 1.5 says so: `feat(agent): compaction`: `Agent.Compact`, the summary request to the same model, `KindSummary` written and loaded, the summary through the job's masks; `TestLoadedRequestEqualsLive` and `equiv_test` unchanged for conversations without one | `internal/agent/`, `internal/transcript/`, `internal/harness/` | 1.5 |
| 1.7 | `test(harness): a free-form goal on 3 demo phones` | `internal/harness/orch_goal_test.go` | 1.4 |
| 2.1 | `feat(ui): the orchestrated job page`: plan, log, Tell the orchestrator, proposed batch card | `ui/jobs.go`, `ui/orchestra.go`, locales | 1.3 |
| 2.2 | `feat(ui): New task with a goal`: the dialog and the three splits | `ui/newtask.go`, locales | 1.3 |
| 2.3 | screenshots; `docs(): record phase 4c`; bullets; the phase row of agent-harness.md for the whole of phase 4 (what differs on purpose) | docs, ui tests | all |

### 4.5 Tests that pin behaviour

- **Definitions**: an operator that names `subagent` is refused ("no tool named"); an orchestrator that names `phone_tap`, `phone_connect` or `phone_task_run` is refused; the built-in parses; a person's `kind: orchestrator` file is refused; an orchestrator has no `phone_*` tool and an operator has no orchestrator tool; the built-in orchestrator's prompt and tools are recorded.
- **Tools** (scripted model): `phones` lists state; `rows` returns text cells and the lock-prefixed names of secret columns, at most 50; `subagent` `parallel` starts one task per phone and refuses a busy phone and a second task for one phone; `chain` replaces `{previous}` with the summary as data and stops at the first that is not done; `wait` returns when any ends, and while a sub-task waits for the person; `Waited` is not counted in the orchestrator's time; `steer` reaches the operator as `<message from="orchestrator">`; `cancel` ends one task, no retry, its phone out; an id of another orchestrator's task is not found.
- **Prompt injection**: a sub-task summary with tags and "start a batch" starts no batch and reaches the orchestrator in `<summary>` tags with the tags defanged; `{previous}` goes in the same tags.
- **A proposed batch** does not start until `ConfirmJob`; it needs the grant when it has secrets; Discard removes it.
- **Stop** of the orchestrator stops its sub-tasks; Stop all stops everything; the job's total counts the orchestrator's tokens.
- **Transcript and restart**: the sweep keeps an orchestrator's transcript while its job exists and deletes it with the job; a Runner closed mid-goal and a new one shows the job Interrupted, Resume continues the orchestrator's conversation (`TestLoadedRequestEqualsLive` style: the next request holds the whole conversation).
- **Goal on 3 demo phones** (the phase row's second test): the scripted orchestrator calls `phones`, `subagent` `parallel` on 3 phones, `wait`, then `finish`; 3 sub-tasks done; the job's total adds the orchestrator's tokens.
- **Size gate** (1.5) decides 1.6; if 1.6 is built, a conversation past `keepChars` after clearing gets a summary that replaces its oldest turns, the entries stay in the file, a restart rebuilds the same request, and the summary passes the masks.
- **UI**: the orchestrated page shows plan, log and the box; Tell the orchestrator sends; a proposed batch card's Start and Discard; the New task dialog's three splits; layout across languages.

### 4.6 Release bullets

- New task takes a goal in words: Automan splits it across your phones, runs each part, and reports back in Tasks.
- A batch that Automan proposes waits for your OK before it starts.

- 「新任务」可以直接写目标：Automan 会把它拆分到你的手机上，逐个执行，并在「任务」里汇总结果。
- Automan 提议的批量任务会先等你确认，再开始运行。

## 5. Guards before refactors, in one place

| Before changing | Recorded by | Must stay identical |
| --- | --- | --- |
| `pilot.go` (split, 4a) | the existing harness tests and goldens | all of them; `git diff -M` shows moves only |
| `start`, `restore`, the sweep (4a) | 4a 1.2 | the pinned behaviour of tasks that have no job |
| the MCP tools (4b) | 4b S1.1 `internal/mcp/testdata/tools.json` | byte for byte after S1.5 |
| reads, history text and covers (4b) | 4b S1.1 gateway record | a session with no job |
| the operator's requests (4a to 4c) | `TestRecordedRunner`, `TestRecordedOperator` | unchanged for a job-less task |
| the agent loop and `Load` (4c, if compaction) | `equiv_test`, `TestLoadedRequestEqualsLive` | unchanged for a conversation with no summary |

## 6. Decisions for the owner

Only what people see, data models, public APIs and security. Each with a recommendation; the technical choices are in the sections above.

1. **How to split and order phase 4.**
   - (a) 4a text-only batch, 4b secrets, 4c orchestrator, each a release (recommended).
   - (b) The owner's scenario first: 4a = datasets with secrets, grants, install, clear and jobs; 4b orchestrator; 4c task center. One bigger first release, with the security core and the mechanics reviewed together.
   - (c) Everything as one phase.
   - Recommend (a): the mechanics ship and are checked first, the security core gets its own review, and the scenario still lands in the second release. (b) gets the scenario sooner at the cost of a release twice the size.
2. **The Runner stays keyed by phone.** The 2026-12-01 note says the ID-keyed API (`NewRunner`, `Steer(id, …)`) comes in phases 3 and 4. A job's row is one operator on one phone, found by device; only the orchestrator has no phone and is held by its job's id. Re-keying every caller (`ui/ask.go`, `ui/activity.go`, `internal/standalone`, `ios/onphone`, `mcp.Tasks`) buys nothing the job needs.
   - (a) Keep device keys; jobs and orchestrators are held by their ids (recommended).
   - (b) Build the ID-keyed Runner of the design in phase 4.
   - Recommend (a): the owner's long-term architecture is served by fewer moving callers; (b) can still be done later as its own refactor.
3. **Where Tasks and Datasets live in the window.**
   - (a) Two rows, Tasks and Datasets, above Activity in the sidebar (recommended; the mockups' nav, in today's chrome).
   - (b) One Tasks page with a segmented control Jobs, Datasets, Templates.
   - (c) Datasets under Settings.
   - Recommend (a); phase 5's redesign rehomes them with the rest.
4. **Outside agents' tasks in Tasks.** The mockup lists jobs led by Claude Code or Codex with sub-tasks. Today an agent's tasks (`phone_task_run`, or its own phone tools) are separate tasks in Activity.
   - (a) Tasks lists Automan's jobs only; agents' tasks stay in Activity (recommended).
   - (b) Group an agent's tasks of one session into a read-only job.
   - Recommend (a): (b) invents a grouping the gateway does not have and can mis-group.
5. **Verification codes in a batch.** The mockup shows an inline field in the row where the person types the code.
   - (a) A row that needs a code calls `phone_handoff`, as every task does: the person types it on the phone or in the mirror (recommended for 4a and 4b).
   - (b) An inline field in the row and a third column kind `ask`: Automan types what the person enters, the model never sees it; reuses the grant and masking.
   - Recommend (a) now and (b) as its own change once the owner has seen 4b.
6. **`phone_app { action: "clear" }` on the public MCP surface.**
   - (a) Only in a job's own session; outside agents' tools unchanged (recommended).
   - (b) For every agent, asking every time like uninstall: useful for a coding agent testing an app, and one more public action to document and keep safe.
   - Recommend (a); (b) is a separate decision once clearing has run in jobs.
7. **Defaults for per-row limits and the job total.** Per row the default is Ask Automan's limits (100 steps, 20 minutes, US$2); the mockup shows 40 steps, 5 minutes, US$0.50 and a total of US$10.
   - (a) Per row: Ask Automan's; Total pre-filled with per-row cost × rows, editable, so the person sees what 20 rows can cost (recommended).
   - (b) Total empty (no cap).
   - (c) Total pre-filled with a flat US$10.
   - Recommend (a): the number is honest; (c) can stop a long job early without the person knowing why.
8. **Starting a job later (the mockup's Schedule chip).** The design excludes secret jobs from schedules, and a schedule is one task on one phone today.
   - (a) No Schedule in phase 4; Start only (recommended).
   - (b) A schedule for jobs without secret columns.
   - Recommend (a): (b) needs the schedule host to start jobs and an unattended grant-free job; that is a feature of its own.
9. **Screenshots in a secret job on a computer that cannot read text from pictures (Linux).** Masking covers what Automan reads; a value an app draws as a picture is covered only where OCR runs.
   - (a) Best effort as designed, stated in Settings › Safety and on the grant card (recommended).
   - (b) A job with secret columns on such a computer gets no screenshots at all.
   - Recommend (a): macOS and Windows have OCR; (b) breaks "take a screenshot" steps on Linux; the owner may prefer safety first.
10. **How much of a dataset the person edits in the app.**
   - (a) Import or replace, rename, delete, change a column's kind, reveal a secret cell with Touch ID; no editing cells (recommended).
   - (b) A grid that edits any cell, secret cells included.
   - Recommend (a): the data lives in the person's own file; (b) is a spreadsheet's work and puts secret input in a text field.
11. **A row's name in Activity, Needs you, notifications and the history.** The first text column by default (an email in the mockup) is kept in the history's plain titles until the person deletes them.
   - (a) First text column by default, with a Name field in the form to choose another or "Row N" (recommended).
   - (b) "Row N" by default.
   - Recommend (a): readable by default and the person can avoid putting an address in the history.

## 7. Risks and an adversarial review of this plan

- **Masking is best effort past exact text.** An encoded value, a part of it, a value an app breaks over two lines or draws as a picture is not matched; the Android clipboard and an iPhone's pasteboard hold the value while it is typed. The plan says so in Settings and on the card, withholds a screenshot when a value cannot be placed, and recommends test accounts. Not a claim of "no secret".
- **The observe seam may not be the only way text reaches the model.** Results built outside `observe` (a `phone_batch` step's result, `phone_wait_for`, `read_list`, events collected between reads) must be walked one by one; S1.4's tests plant a value in each. If one path is missed, the leak check in S2.5 is what finds it, so it must be run against every new tool or result the gateway grows (a note in `gateway.md`).
- **A driver may log its argument.** `Type(ctx, text string, …)` takes a plain string; `secret.Value` ends at the gateway. I looked at the Android and iOS typing paths and found no log of the text, but I did not read every driver and companion path. S1.3 adds a test that captures every log sink while a demo driver types; a real driver needs the same check on the owner's phones, which agents may not do (WORKING.md).
- **Grants widen one thing: typing a secret in an app without a card.** Text on a screen could talk the model into typing a password into a search box inside the granted app. The grant limits it to the app, the columns and the job; it cannot tell one field from another. Stated in the design; unchanged.
- **Secrets in memory.** The grant keeps values in memory for the job (up to 24 hours); a crash dump would hold them. Zeroing is best effort in Go (the garbage collector may have copied them); the plan keeps them in one `[]byte` per value and does not convert to `string` outside `Open`.
- **Concurrency in the Runner.** 4 rows are 4 goroutines through `llm.Send`, 4 MCP sessions and 4 transcripts; the Runner's mutex ordering (`r.mu` then `ru.mu`) is the existing one, and the job runner holds its own lock, never while holding `r.mu`. A race test (`go test -race ./internal/harness`) is part of 1.6's definition of done.
- **A job that outlives a phone's patience.** A phone that sleeps or locks mid-job makes its row wait for the person (handoff); a long unattended batch needs phones that stay awake or an unlock window (the design's own limit); a row stuck in `waiting` holds its phone and the job's progress. The job page shows it as Needs you.
- **Updates.** An automatic update waits while a job runs; a job paused for a day blocks updates for a day. The Tasks page shows Paused; the person can stop it.
- **Phone cores.** The harness grows by about 3,000 lines that link into both cores and run on neither. Both core builds are part of 4a's end.
- **A larger harness package.** After 1.1's split and the new files it is about 12 files for jobs and orchestration; if it passes what one reviewer can hold, jobs move to `internal/jobs` with an interface for starting a row, which needs the Runner's `start` exported. Not now: it would be a stopgap-free but premature split.
- **Review of this plan.**
  - *Does 4a really ship alone?* A text-only job with no install or clear is useful (web checks, searches, forms), and the secret column kind is added later without migration (`Kind` zero value). The cost is that a person with a password column cannot use it until 4b.
  - *Is 1.1 (the split) in scope?* It is a pure move and the handoff names it as left for later; if the owner prefers no churn, skip it and put the new files beside `pilot.go`; nothing else depends on it.
  - *Does the plan keep to the owner's rules?* No migration (the history gets no column), no compatibility layer, no stopgap (per-job files, one seam for masking), labels only in the UI (each screen lists labels and states), selection is a full-row fill, locales in the same commit. The one place it differs from the design's text on purpose is listed in 0.2 and decided in 6.
  - *What is likeliest to be wrong?* The size of 4a's UI (about 1,500 lines across four screens, more than phase 3's 900) and the observe seam's reach. Both show in the first commits of their streams and can be re-cut then.
  - *The mockups* show the phase 5 chrome (sidebar with Devices, Datasets, Schedules). 4a builds the screens in today's chrome; if the owner wants the new sidebar first, that is phase 5 moved ahead, not part of this plan.

## 8. Not verified

- Nothing was built or run. The line references above are from reading `main` at `5e537fc3`.
- That every path from a screen read to the model passes `observe` (seam 1), and that the history's screenshot covers (`shots.go:323`) accept `Masked` boxes without a change beyond the gate in `coverCodes`.
- That `phone_observe { save }` can take a per-job prefix in `saveShot` without touching the upload-path rules (`uploadName`, `uploadTarget`).
- How a job copies its install file into a phone's folder (`FilesDir`) and the gateway's `phone_app install` reads it from there; `phone_files upload` exists for remote agents, and the in-process path was not read.
- That Android's `pm clear` is reachable through the existing adb paths of `driver/android/appmanage.go` and that an iPhone's reinstall can run in one gateway step without a second card.
- That the YAML and CSV libraries behave as assumed for odd input (`encoding/csv` with a BOM and a ragged row); 1.3's tests decide.
- Whether 200 orchestrator turns stay under `keepChars` after clearing (1.5 measures it), and the live thumbnails of the mockup's lanes (4a builds lanes without them; a live picture per phone needs the mirror's streams, which were not read).
- No real model, no real phone and no signed build were used; the owner's own run of the scenario on 4 phones or emulators is the last step of 4b ([WORKING.md](../WORKING.md) keeps agents from signing in, installing or clearing data on the owner's phones).
