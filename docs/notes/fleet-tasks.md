# Tasks on many phones

One **task** that runs on many phones, in place of the former New task (goal), New batch task and From template. Status: phase 1 built (2026-12-06); phase 2, sync operation, not built. Where the build departs from the design below, [As built](#as-built) says so. Rows, limits, files and the grant: [builtin-agent.md](builtin-agent.md#tasks-on-many-phones).

## Decisions (owner's)

| # | Decision |
| --- | --- |
| D1 | **Sync operation** is phase 2: the person drives one phone and the selected phones follow, by element first and by coordinates when no element matches. |
| D2 | One form, **Send task** (发任务): a full page, opened from Tasks and from Edit on a plan card of the desk. Its composer under the wall went with [agent-tools.md](agent-tools.md) T24: All phones' right panel is the desk's conversation, which proposes tasks on the selection. **How to split** offers three ways:<br>• Every phone (`each`).<br>• By data (`rows`): free phones pull rows.<br>• Planner (`plan`): the orchestrator proposes, and the person confirms before anything runs. |
| D3 | **Output fields** (带回结果) with a name and a type: text, number, yes/no or image.<br>• A field the model is unsure of puts the row in Review; a field it can't read stays empty.<br>• Write-back sends the values to the dataset in one action, and can be undone.<br>• Dataset columns have kinds, and a written-back column records its run. |
| D4 | A phone may be in several tasks and runs one row at a time; the rest wait in a per-phone queue, shown as "+N queued". The same holds when schedules collide. |
| D5 | **Unattended runs:** a row that needs the person is held (30 min by default) and the person is notified. Meanwhile the phone runs its next row. With no answer in time, the row ends **Unattended** (无人处理) and can be run again. Nothing is allowed automatically. |
| D6 | Groups may overlap. Tags are only for filtering. The sidebar shows groups when there are many phones. |
| D7 | **Allow all** answers open approvals with the same task, rule, tool and title.<br>• An approval the task's *current* mode does not lift is answered per phone: payments, and Automan's own asks (installs, clears, unblocking an app, credentials, files, logs).<br>• Full access lifts these, so they can be allowed in bulk, including ones opened before the switch.<br>• Read only asks nothing. |
| D8 | The phone page and the wall coexist. A task leaves a run card in each phone's chat: the rows on this phone, Open task, Stop this phone. Double-click on the wall opens the phone page. |
| D9 | **Needs you** (待你处理) in the sidebar gathers the needs of every task and phone, grouped by task, with similar approvals merged and their countdowns. A task's page keeps one line of its own, which opens Needs you on the task (a strip of cards until 2026-12-09). |
| D10 | Editing a running task's instruction asks once, on save:<br>• Only the rows not started (default).<br>• Also run the ended rows again (done, failed, review), with a warning about duplicates for tasks that post or pay.<br>Running rows finish on the old version. Each row records its version. |
| D11 | Unattended payments: in Full access they run without asking; in the other modes they are denied at once, never held. |
| D12 | Held rows reach the person through the desktop notification and the web approvals page. No phone push in phase 1. |
| D13 | xlsx import through `excelize/v2`. |
| D14 | Dataset limits: 200 datasets, 10,000 rows, 50 columns, 20 MB a file. The grid scrolls virtually. |

## Names

| UI (en / zh) | Code |
| --- | --- |
| Task / 任务 | `operator.Job` |
| Row / 行 | `operator.SubTask` |
| Phone wall / 手机墙 | All phones (`apps/desktop/ui/view.go`), extended in `apps/desktop/ui/wall.go` |
| Send task / 发任务 | `apps/desktop/ui/sendtask.go` |
| Needs you / 待你处理 | `apps/desktop/ui/needs.go` |
| Group, Tag / 分组, 标签 | `history` tables, via the gateway API |
| Template, Schedule / 模板, 定时 | `operator.Template`, `schedule.Schedule` |

## Data model

### JobSpec

`internal/operator/jobspec.go`. It replaces the current spec and `GoalSpec`, with no compatibility (unreleased): on the first start of the new build, the job and template files are deleted.

```go
type JobSpec struct {
	Title         string
	Dist          Dist          // each | rows | plan
	Instructions  []Instruction // versions, the last is current
	Outputs       []OutputField
	Source        Source
	NameColumn    string
	Target        Target
	Assign        Assign // queue | column | round_robin
	PhoneColumn   string // Assign column
	Concurrency   int    // 1..len(phones); 0 is all
	Retry         int    // attempts after a system error, 0..MaxRetry
	Trial         bool   // one row on one phone, then ContinueJob
	Agent         string
	Apps          []string
	Mode          policy.Mode
	PerRow        Limits
	Total         float64
	Install       *InstallSpec
	ClearAfterRow bool
	Unattended    *Unattended // nil: the person started it
}

type Instruction struct {
	Version int
	Text    string // {{column}} variables, at most 8,000 characters
	At      time.Time
	Rerun   bool // D10: this version ran the ended rows again too
}

type Source struct {
	Kind    SourceKind // none | rows | dataset | job | ask
	Dataset string
	Job     string // an ended job: its source columns and outputs as columns
}

type Target struct {
	Phones []string // device ids
	Group  string   // resolved to Phones when the job starts
}

type Unattended struct {
	Wait   time.Duration // D5: 30 min by default, 1 min..24 h
	Notify bool
}
```

- **Source kinds**

  | Kind | What it is |
  | --- | --- |
  | `rows` | Pasted text or a file (CSV, TSV, JSON, xlsx), kept in the job's rows file. |
  | `ask` | Templates only: the run asks for the data. |
  | `job` | Reads the results of an ended job. |

- **`Dist each`:** one row per phone, with no data. A target of one phone, with no outputs and no Trial, starts an ordinary chat task on that phone, as All phones' box does today.
- **`Dist plan`:** see [Planner](#planner).
- **Assign**
  - `column`: a row goes to the phone whose name or id is in `PhoneColumn`. A row that names no phone of the job is skipped ("No phone of the task is named").
  - `round_robin`: each row's phone is fixed when the job starts, and again for rows that `AddRows` adds. `AddPhones` does not move rows that are already assigned.
- **Retry** is automatic only after a system error. A failed row that is not one runs again only through the person's Retry failed.
  - A row's attempt records a cause, `SubTask.Cause`, set where the operator ends it: `system` (the model service failed, but not a refused key; the phone or gateway session dropped; Automan closed), `setup` (an install failed, the first connection was refused) or `task` (finish failed, a limit, a refusal). Today all three can end as `runtime.Error`.
  - Only `system` retries.
- **Who sets `Unattended`:** a template schedule sets it at each run. Templates do not keep it; the schedule does.

### Outputs

```go
type OutputField struct {
	Name string    // 1..40 characters, no {{ }}, unique
	Type FieldType // text | number | bool | image
}

type Value struct {
	Text   string   `json:",omitempty"` // text, or the raw text of an unsure number or bool
	Number *float64 `json:",omitempty"`
	Bool   *bool    `json:",omitempty"`
	File   string   `json:",omitempty"` // image: a file in the row's folder
	Unsure bool     `json:",omitempty"`
}
```

- **Limits:** at most 20 fields, and a text value of at most 2,000 characters.
- **Field names:**
  - A field may not be named like a source column, unless that column was written back from a field of the same type. A run over a dataset can then refresh it.
- **`finish`:** a row's finish tool gets `outputs`, an object with one typed property per field built from `Outputs`, and `unsure`, the names of the fields the model doubts.
  - The tool is assembled for job rows in `definition.go`, next to where finish is chosen today.
  - The operator checks the values: a number or bool that does not parse is kept as `Unsure` with its raw text.
  - An image value names a file the row saved. A path outside the row's folder is refused, and the model is told so.
- **Outcome:** finish `done` with any `Unsure` field ends the row `SubReview`. A field missing from `outputs` stays empty.

### Rows (SubTask)

New fields: `Values map[string]Value`, `Version int`, `Cause string`, `RowID string` (the id of the dataset row; empty for `each` and `plan`) and `Held *Held{Rule, App, Title, Shot, Until}`.

Earlier attempts' values stay in the row's attempt history, and the results show them struck through.

| State | Meaning | Job live while one exists | On restart |
| --- | --- | --- | --- |
| `SubQueued` | not started | yes | Queued |
| `SubWaiting` | its phone is claimed by another job or a task (D4) | yes | Queued |
| `SubRunning` | on a phone | yes | Interrupted (as today) |
| `SubHeld` | waiting for the person's answer, off the phone (D5) | yes | Held; past `Until` → Unattended |
| `SubReview` | done, a field unsure | no | Review |
| `SubUnattended` | held past `Until` | no | Unattended |
| `SubDone` / `SubFailed` / `SubSkipped` / `SubStopped` / `SubInterrupted` | as today | no | as today |

- **Job states:** a job with Held rows stays Running (the countdown is the job loop's); its phones are free for other work.
- **Updates:** `finalState` and `loadJobs` (`jobs.go`) learn the new states.
- **The sweep** keeps a job that has Review or Held rows.
- **`Out`** (the phones the person removed) moves from `jobRun.out` into `Job`. It is kept on disk, and Resume and Retry no longer clear it.

### Per-phone queue (D4)

- `phonesFreeLocked` and `ErrPhoneInJob` are removed: a phone may be in any number of live jobs.
- **`Runner.claims`:** one per device, holding the claimant and a FIFO of waiters.
  - The claimants are a job's row, a planner's task, a single-task schedule, and the person's or an agent's task that Ask Automan runs.
  - A job's scheduler calls `claim(device, who)` before starting a row and releases it when the row ends. Waiters are served in the order they asked, so a phone alternates between jobs row by row.
  - A schedule or a person's task asks too and is served ahead of the next job row, so it never loses to the 250 ms job tick.
- **Tasks outside the runner** (an outside agent's own MCP session, the person's control of the mirror) are seen as busy, as today: jobs wait.
- **`schedIn`:** `Ready` becomes "online and claimable by this job". `Away` keeps its meaning.
- **Away** (`awayAfter`, 1 minute): in Queue, the phone's rows go to the others. In Column and Round robin they wait. The phone stays in the job and takes rows again when it is ready.
- **Removed phones:** Stop this phone, or Remove, puts the phone in `Job.Out`, and only **Rejoin** brings it back.

### Running jobs: Runner methods

| Method | Does |
| --- | --- |
| `AddPhones(id, devices)` | Adds phones. Install jobs check for Android, as at start. |
| `RemovePhone(id, device)` | Stops the phone's row (no retry) and puts the phone in `Out`. |
| `Rejoin(id, device)` | Takes a phone out of `Out`. |
| `AddRows(id, rows)` | Appends rows (the `rows` and `dataset` sources). For a dataset source, the rows are added to the dataset first; then the job takes them by `RowID`, and records the dataset's new time. |
| `SetConcurrency(id, n)` | Applies to the next row a phone starts. |
| `SetJobMode(id, mode)` | Applies to the next row; a running row keeps its mode. |
| `EditInstruction(id, text, rerun bool)` | D10: appends a version. With `rerun`, the ended rows are queued again on it. |
| `ContinueJob(id)` | Ends the trial, and the remaining rows start. |
| `AcceptRow(id, row, values)` | Review → Done, with the person's values. |
| `AnswerHeld(id, row, allow bool)` | D5 (below). |
| `WriteBack(id, fields)`, `UndoWriteBack(dataset)` | D3 (below). |

Pause and Retry failed work for plan jobs too.

### Planner

Replaces goal jobs (`StartGoal`, `GoalSpec`). The orchestrator (`orch*.go`) runs in two stretches.

1. **Planning:** tools `phones`, `rows`, `skill` and `propose`.
   - `propose { tasks: [{phones, instruction}], note }` ends the stretch.
   - The job waits as `JobProposed` and shows the plan with Confirm, Edit and Stop.
2. **Running**, after Confirm: today's tools (`subagent`, `batch`, `wait`, `steer`, `cancel`, `finish`), with the confirmed plan in its first message.
   - `subagent` may only use the plan's phones.
   - A new `batch` still waits for the person (`ConfirmJob`).

Further rules:

- A planner's task claims its phone like a row: a busy phone queues it instead of refusing it (`orchsub.go`).
- `batch` builds the new spec (`Instructions`, not `Steps`).
- Each subtask's finish takes the job's `Outputs`. The plan job's results are its subtasks' rows.

### Unattended rows (D5)

The approval itself keeps the gateway's 60 s deadline (remote-approvals.md, rule 5). Holding a row is not an approval: it is a decision on the row, taken later.

1. **Starting unattended.**
   - `jobRef` gets `unattended`, and `mcp.Server.ConnectJob` passes it into `AgentInfo.Unattended`, which exists already but which the job connection does not set today.
   - Such a session has no `phone_handoff`.
   - Payments (owner's decision): in Full access the mode lifts them and they run without asking, attended or not. In the other modes, the gateway denies payment-class asks at once, on every phone of the job; they are never held. This replaces the schedule host's polling of one phone and its keyword match (`schedule.IsPayment`). The unattended prompt's ban on paying (`scheduled.go`) is left out in Full access.
2. **An ask** opens with the 60 s deadline and notifies the person (below). If answered in time, the row goes on.
3. **No answer.**
   - The gateway records the unanswered approval on the task's status (`Status.Unanswered{Rule, App, Title, Shot}`), and the operator ends the attempt.
   - The row becomes `SubHeld` with `Until = now + Wait`, and the phone's claim is released.
4. **`AnswerHeld(allow)` before `Until`.**
   - **Allow:** the row is queued for a new attempt, on any phone of the job, with a fresh transcript. Its first message gives the earlier attempt's summary and says what the person allowed.
   - That attempt gets a **row allowance**: the rule, in the app, for that attempt only.
   - Deny ends the row Failed.
5. **No answer by `Until`:** the row ends `SubUnattended`, and Retry failed runs it again.
6. **The row allowance** is new: `gateway.Jobs` gains `Allowed(lease, rule, app) bool`, answered from the job's allowances.
   - It is consulted where the gateway would ask the person, and only when that rule is the only one asking.
   - It never answers payments, uninstalls, or finance and password-manager apps. It ends with the attempt.
   - This is gateway code: its owner per docs/WORKING.md reviews it.
7. **Notification**, at each held row:
   - On the desktop, the system notification (as `notifySchedule` does).
   - Held rows are also listed on the web approvals page (remote-approvals.md) when it is on. Answering there needs the passkey, as approvals do.
   - No push to a phone in phase 1 (owner's decision). Web Push comes later, on the same page (remote-approvals.md "Later").
8. **Not schedulable:** a job with an install (its grant is the person's).

### Approvals (D7)

- `approval.Request` gets `Job`, `Row` (from `AgentInfo`) and `Classes []policy.AskClass` (from `Verdict.AskClasses`, where the gateway opens the approval). `NeedView` gets the same fields.
- **Merge key:** `Job + Rule + Binding.Tool + Title`, for `Kind action` only. Agent first connections, `phone_request_approval` and handoffs are never merged. Needs you bunches a task's handoffs with the same words into one card itself, answered phone by phone with One by one, never all at once.
- **Per phone:** the request has an `AskPayment` or `AskFixed` class that the job's current mode does not lift (`Mode.lifts`, exported as `Lifts`).
  - The UI computes it when it draws, from `Runner.JobMode(id)`, so a mode switch changes it at once.
  - Rules and Auto: payments and Automan's own asks are per phone, and the person's own rules can be allowed in bulk.
  - Full: nothing asks, and requests opened before the switch become bulk.
- **Allow all** calls `Gateway.Decide` for each need of the group. There is no new gateway method.

### Device groups and tags (D6)

New tables in `history.db`. The schema is changed in place, with no migration before the first release.

```sql
CREATE TABLE IF NOT EXISTS device_groups (
	id      TEXT PRIMARY KEY,
	name    TEXT NOT NULL UNIQUE,
	created INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS device_group_members (
	group_id  TEXT NOT NULL,
	device_id TEXT NOT NULL,
	PRIMARY KEY (group_id, device_id)
);
CREATE TABLE IF NOT EXISTS device_tags (
	device_id TEXT NOT NULL,
	tag       TEXT NOT NULL,
	PRIMARY KEY (device_id, tag)
);
```

- **API**
  - `history`: `Groups`, `SaveGroup`, `DeleteGroup`, `AddMembers`, `RemoveMembers`, `Tags`, `SetTags`.
  - The gateway API (`api.go`, `client.go`) exposes them to the UI.
  - `DeviceView` gets `Groups` and `Tags`.
- **Removing a phone** deletes its memberships and tags.
- **Limits:** 100 groups, names of 1 to 40 characters, 20 tags per phone, tags of 1 to 24 characters.
- **Resolution:** a group is resolved when the job starts. A member added later joins only through Add phones.

### Datasets

| Change | Detail |
| --- | --- |
| Column kinds | `text`, `number`, `bool`, `image`. Every cell is plain text to the person, the jobs and the agent.<br>• Kinds are checked on edit and import.<br>• Number and bool cells keep their text form.<br>• Image cells name a file in `datasets/<id>/files/`. |
| Row ids | `Table.RowIDs []string`: random, stable across edits, kept in the file. Job rows keep `RowID`. |
| Written-back column | `Column.Source *Origin{Job, Title, At}`, shown in the header. |
| Append import | `Merge(t, incoming, key)`: a row with the same key cell is updated, and the others are appended. New columns are added. Without a key, everything is appended. |
| xlsx | The first sheet, with headers in the first row, read through `github.com/xuri/excelize/v2` (owner's decision). Export stays CSV and JSON. |
| Files | `datasets/<id>.json`, as today. New: `datasets/<id>/` holds `files/` and `undo.json`. `Delete` removes the folder, and the store's listing ignores it. |
| Edits | `Table` methods return a changed copy: `SetCell`, `InsertRow`, `DeleteRows` (returns `Removed`) and `RestoreRows`, `DuplicateRows`, `SortRows` (stable; numbers and bools by value, text by the app language's collation, empty and unreadable cells last), `InsertColumn`, `DeleteColumn`, `RenameColumn`, `SetKind`, `Rename`. |
| Limits | 200 datasets (was 50), 10,000 rows (1,000), 50 columns (30), 2,000 characters a cell (unchanged), 20 MB a dataset file. |

**Write-back (D3):** `Runner.WriteBack(id, fields)`.

1. Only for an ended job whose source is a dataset.
2. **Refused** while another job over that dataset is live, interrupted or proposed: that job adds rows only to the dataset as it saw it (`ErrDatasetChanged`). The message names the job.
3. **Columns:** each field becomes a column of its kind. A column of the same name that this field wrote before is updated; any other column of that name asks first.
4. **Matching:** by `RowID`. Rows deleted since are counted and skipped. Review rows are written once accepted. Unsure values are never written.
5. **Image values** are copied into `datasets/<id>/files/` before the job's sweep can delete them.
6. **One save.** The values it replaced go to `undo.json`, one level. Undo restores them, until the dataset's next edit.

### Templates and schedules

- **Templates.** `Template{ID, Name, Spec}` keeps the whole spec, with nothing dropped: target, source, outputs, install, clearing.
  - A `Source.Kind ask` or an empty target is asked for when the template runs.
  - At most 200 templates.
- **Schedules.** `schedule.Schedule` gets `Template string` and `Target{Phones []string, Group string}` (types of `schedule`'s own).
  - Validation: exactly one of `Task` and `Template`. A template schedule has a target, and a task schedule has `Device` (empty on the Android core, as today).
  - A template schedule's run calls `StartJob` with the template's spec, the schedule's target and `Unattended{Wait, Notify}`, set by the schedule form's "When it needs you" field.
  - Refused when the template has an install.
- **Host.Run** returns as soon as the job starts, with the job's id in `Run.Job`. The run's end, summary and cost are recorded when the job ends (`Report`), so one held job never stalls the other schedules.
- **Host.Check** for a template schedule only checks that the target resolves to at least one known phone. Busy phones queue (D4).
- **Desktop only.** The Android core's schedules stay single tasks.

## Desktop UI

| Screen | Code | Content |
| --- | --- | --- |
| Phone wall | `apps/desktop/ui/view.go`, `apps/desktop/ui/wall.go` | • Thumbnails in three sizes.<br>• Status and tag chips.<br>• Selection: click, Shift-click, marquee, ⌘A, Esc, a whole group.<br>• While phones are selected, a dark toolbar floats over the bottom of the wall (`wallToolbar`, `selectionToolbar`): how many, Add to group, Add tag, Install app, Select all and ×. Sync shows there in phase 2.<br>• On each tile: the row it runs and "+N queued".<br>• A tile that waits for the person has a halo and a label: Needs approval (amber) or Your turn (violet, a handoff, a lock or a setup step; `deviceAsk`).<br>• The header's chip "N need you" with View opens Needs you.<br>• Double-click opens the phone page.<br>• The right panel is the desk's conversation ([client.md](client.md#all-phones-right-panel-the-desk)); its dock holds only the requests about no phone. |
| Send task | `apps/desktop/ui/sendtask.go` (replaces `newtask.go`, `newjob.go`, `jobtemplates.go`) | **Full page:** the target chip (`Runner.TargetOf`: the selection, else the group shown, else the idle phones), the instruction with variables, How to split, the data and its preview, assign, outputs editor, mode, limits and total, concurrency, retry, agent, apps, install and clearing, templates. The grant card sits beside it, as today. |
| Run page | `apps/desktop/ui/jobs.go` | • Needs line (`jobNeedsLine`): how many things the task waits for and of which kinds, One by one for two or more handoffs, and Go, which opens Needs you on the task. The planner's pane (`orchestra.go`) has the same line.<br>• Screens / Table views.<br>• Row drawer: inputs, outputs, steps, Take over, Retry, Accept.<br>• Header: version chip, Edit instruction, concurrency, mode, Pause, Stop.<br>• Add phones, Add rows, Rejoin.<br>• Planner: the plan with Confirm, and `orchestra.go`'s pane. |
| Results | `apps/desktop/ui/jobs.go` | • Output columns in the accent color.<br>• Failures grouped by reason.<br>• Write-back banner with Undo.<br>• Retry failed, Run again, Save as template, Schedule.<br>• Export, outputs included, image values as paths. |
| Needs you | `apps/desktop/ui/needs.go`, `queue.go` | • Sidebar entry with a count.<br>• Grouped by task, then Phones for requests outside tasks; filter chips per task and Phones when there are several (`needsShown`, `openNeeds`).<br>• Approvals merged by key into one card with the phones as rows and the countdown: Deny all and Allow all (its menu: this time only, for this task). Where the mode does not lift a request (D7), each phone's row has Deny and Allow instead.<br>• A task's handoffs with the same words in one violet card with One by one (Go for one).<br>• Held rows: "Row paused", time left, Deny and Allow. Review rows: "Check the result", View and Looks right.<br>• One by one opens each phone's page in turn under a bar (n / total, Skip, Exit), moves on once a request is answered, ends when the person leaves the phone, and returns to where it started after the last. See [client.md](client.md#needs-you-and-one-by-one). |
| Tasks | `apps/desktop/ui/tasks.go` | Running, Templates, Schedules, History. |
| Datasets | `apps/desktop/ui/datasets.go`, `datasetsimport.go` | • Header: Paste a table and Import a file buttons; append import with a key, xlsx.<br>• Head: the name (a click edits it), rows · columns, Undo for write-back, Export CSV, ⋯ (Rename, Delete dataset).<br>• Edit bar: the chosen cell's column and row, and its whole text in a field that edits it.<br>• Grid: as tall as its rows. A header is the kind's icon, the name and the source; a click opens its menu (Rename, kind, Sort ascending/descending, Insert column left/right, Delete column); + at the header's end adds a column and edits its name. Number columns right-aligned. A double click, Enter or F2 edits a cell in place. New row under the grid adds a row and edits its first cell.<br>• Rows: the row number turns into ⋯ under the pointer; right-click a row too. Menu: Insert row above/below, Duplicate, Delete, for every row chosen. Rows chosen by their numbers (Shift, ⌘) show the dark selection toolbar (`selectionToolbar`, shared with the wall) and take Backspace/Delete and Esc. Deleting rows shows a toast with Undo (`RestoreRows`).<br>• The grid draws only the visible rows (D14). |
| Phone page | `apps/desktop/ui/thread.go`, `rightpanel.go` | • Run card: task, rows on this phone, state, Open task, Stop this phone.<br>• The phone's requests as cards above the box; a task's approval that other phones wait for too says how many, with Answer together, which opens Needs you on the task (`sameElsewhere`).<br>• Other phones' requests are one line under the panel's head. |
| Sidebar | `apps/desktop/ui/view.go` | Groups when there are more than 8 phones. Needs you. |

The UI rules of builtin-agent.md hold: labels and states, no explanatory sentences, full-row selection. Every new string goes in `en.json`, `zh-Hans.json` and `ja.json`, with a label in `apps/desktop/ui/errors.go` for each new exported error.

## Out of scope

- Jobs over MCP, and on the phone cores (the Android standalone core and the iPhone app).
- `.ipa` installs: pending the owner's decision.
- **Anti-abuse stance, unchanged:** no CAPTCHA solving, no fingerprint changes, no proxy per phone. Sync operation passes each phone's rules and approvals.

## Phase 2: sync operation (D1)

- One leader phone, any number of followers.
- **Element first:** a tap or typed text on the leader's mirror resolves to the element under it (id, text, class, its index among matches). Each follower acts on the same element through its own gateway session.
- **Coordinates as fallback:** with no match, the follower acts at the same coordinates, scaled to its screen.
- **Pausing:** a follower with no match and a different screen is paused and marked.
- Approvals are D7's.
- It gets a note of its own before it is built.

## Phases

| Phase | Content |
| --- | --- |
| 1a | The spec and store (`Dist`, `Instruction`, `Source`, `Target`, Assign column), the new row states and restart, outputs and finish, claims, Away, Out and Rejoin, end kinds and retry, Trial, the Runner methods except the D3 and D5 ones, the planner. |
| 1b | Groups and tags; approval fields, merging and Allow all; Needs you; unattended (session flag, held rows, row allowance, notification, `AnswerHeld`); template schedules. |
| 1c | Datasets (kinds, row ids, merge, xlsx, folders, limits) with `WriteBack`, `AcceptRow` and AddRows over a dataset; the wall, Send task, run page, results, the phone page's run card, the sidebar. The old screens are removed. |
| 2 | Sync operation. |

## Limits: old → new

| Limit | Old | New |
| --- | --- | --- |
| Steps and their text | 20 steps, 2,000 characters each | One instruction of 8,000 characters |
| Datasets, rows, columns | 50, 1,000, 30 | 200, 10,000, 50 (20 MB a file) |
| Templates | 50 | 200 |
| Live jobs per phone | 1 | Any, one row at a time |
| Phone away for 1 min | Leaves the job | Its rows go to other phones; it takes rows again when back |
| Concurrency | One phone at a time, or all | 1..N |
| Automatic retry | After any failure, 0–3 | After system errors, 0–3 |
| An unattended ask | Denied after 60 s, the row fails | Denied after 60 s, the row is held for `Wait` |
| Output fields | none (summary only) | 20 |

## Removed in phase 1

- The UI files `apps/desktop/ui/newtask.go`, `apps/desktop/ui/newjob.go` and `apps/desktop/ui/jobtemplates.go`, their tests, and the entries New task, New batch task and From template.
- From `operator`: `GoalSpec`, `StartGoal`, `JobSpec.Steps`, `JobSpec.Dataset` and `JobSpec.Phones` (now `Source`, `Target`), `phonesFreeLocked`, `ErrPhoneInJob` and its label, and the in-memory `jobRun.out`.
- The schedule host's payment polling (`apps/desktop/ui/schedules.go`) and `schedule.IsPayment`. The session flag and the payment class replace them; single-task schedules move to the same flag.

## As built

Departures from the design above, each the conservative choice.

| Area | As built |
| --- | --- |
| Source | `Source` carries pasted rows (`Columns`, `Rows`). A planned job cannot be a source (`ErrSource`). |
| Rows | Review rows count as done when the job ends. Number outputs are kept as plain digits. |
| Planner | Planning and running are two transcripts; a plan cut off by a restart is made again. A planner cannot be scheduled (`ErrNotSchedulable`). Retrying an ended planned job runs its tasks without the orchestrator. |
| Held rows | Allow ends the held attempt Failed and queues a new one; a row bound to a phone (Every phone, Column, Round robin) runs again on its phone. `Allowed` matches the app by name or id. |
| Edit instruction | Refused on Proposed and Interrupted jobs; rerunning an ended job asks for the grant as Retry failed does, and fails with `ErrPhoneGone` when a phone is gone. |
| Write-back | Replacing a column of another kind empties the cells it cannot take; Undo restores them. |
| Gateway | An unattended payment is refused as `approval_denied`. The row allowance never answers unblocking or the gateway's own asks (files, logs, traffic, settings, recordings). Unanswered is recorded for Ask actions and `phone_request_approval` only. Group names and tags ignore case. |
| Wall | Large tiles by default; a click selects, a double click opens; offline phones cannot be selected. Target: the selection, else the group shown, else the idle phones. Install app opens Send task with Every phone. |
| Send task | The page lives under Phones. Attaching data switches to By data; leaving By data drops the data. One phone with Every phone, no outputs, no Trial, no total and default settings starts a chat task; the page fills in the total, so that is rare. Edit on a desk's plan card opens it filled from the proposed batch task, which a task started from it discards. Planning (`PlanJob`) and starting run off the main thread. |
| Needs you | Allow all allows once; its menu allows for the task where every request takes that. A per-phone group has Deny and Allow on each phone's row, no Deny all (until 2026-12-09 it had Deny all too). Looks right on a card opens the drawer when a number or yes/no is unsure; `AcceptRow` refuses unparsed values. |
| Web approvals | Held rows are listed next to approvals with Allow and Deny, each with its own passkey assertion (`internal/webapproval/held.go`, wired in `apps/desktop/cmd/automan/webmirror.go`). |
| Run page | Planned jobs hide Edit instruction, mode and Pause. |
| Datasets | `Save` refuses a table older than the stored one. |
| Schedules | `Wait` in minutes and `Notify`; a task schedule sets neither, nor `Target`. The dialog refuses a template that installs (`JobSpec.NeedsGrant`). The Android core's payment check is the gateway's. |

