# Chat thread: implementation plan

> Paths moved on 2026-12-04: `internal/llm` is `harness/ai`, `internal/agent` `harness/agent`, `internal/transcript` `harness/session`, `internal/providers` `harness/models`, `internal/golden` and `internal/frontmatter` are under `harness/`, and `internal/harness` is `internal/operator` ([harness.md](harness.md)).

Status: plan, built on the approved proposal ([chat-thread-plan.md](chat-thread-plan.md), decisions D1–D4). UI spec: [mockups/chat-panel.html](mockups/chat-panel.html). Where this file and the proposal's sections 2–3 differ, this file wins. Lead's decisions on the planner's open questions are in section 6.

## 0. Corrections to the proposal's draft

- Conversation id = `Status.ID` (`"t"` + 12 hex, `internal/harness/agents.go:308`), passed to `transcript.Create` as `Header.ID`: transcript id and conversation id are the same. The proposal's `s_…` would change every id agents see over `phone_task_*`. Batch rows are the exception (2.2).
- Under D1 a conversation has exactly one gateway task: `TypeTask` and `Info.Tasks` go. ("One task per stretch" exists only because a restored run continues as a new gateway task, `internal/harness/operator.go:57`.)
- D1 keeps `reopenLocked`, `AgentInfo.Continue` and the mcp `continues` map; reopen moves from in-memory `g.ended` to the history store.
- No `TasksByID`: the window needs a phone's rows and one row with its steps. Additive: `HistoryQuery.Device` and an optional `Task(ctx, id)` read.
- No harness `Conversations(device)` list: the History sheet also lists outside agents' tasks, which have no transcript. It lists gateway rows joined with `Runner.ConversationOf(taskID)`.

## 1. Facts

### 1.1 Harness

- `Runner.runs` keyed by device (`internal/harness/runner.go:125`), `byID` for agents' tasks (`:126`). `start` refuses a running phone (`:220–224`), `newID()` (`:228`), orchestrator sub `ru.st.ID = j.task` (`:232–234`), replaces the phone's run (`:240`) and abandons the old (`:246–248`).
- `launch` sets `Continuable = (agent != nil || restored != nil) && TaskID != "" && job == nil` (`runner.go:265`).
- `Steer/Edit/Withdraw/Continue/ContinueQuoting/Stop/Keep/Drop/Status/Dismiss` are device-keyed (`runner.go:278–552`).
- `restore` keeps only each phone's newest transcript; skips ended, `By`, `Job`, missing definition; `MarkInterrupted` on the last task (`resume.go:69–105`). Restored runs get a fresh `newID()` (`resume.go:109–135`).
- Operator sets `taskID = ""` for restored runs (`operator.go:56–58`): a continue after restart makes a new gateway row. `TestInterruptedTaskContinuesAfterARestart` (`resume_test.go:90`) pins it (new TaskID, `len(info.Tasks)==2`).
- `createRecord` writes the header with `Task=taskID`, no ID (`record.go:153–185`); `reopenRecord` appends a `task` entry when the id is new (`record.go:191–214`); `finishRecord` writes the end.
- `agentFor`: `transcript.Load` for restored runs, otherwise `last.Snapshot()` + pending (`operator.go:319–381`).
- Unread messages are memory only: `addLocked` keeps them in `early`, ids `m%d` from `seq` (`run.go:104–115`); `pendingLocked`, `changePendingLocked` (`run.go:119–159`). Lost on restart.
- Agents: `keepFor=24h`, `keepEnded=50` (`agents.go:52–55`). `SteerFor` refuses ErrCannotContinue when `r.runs[st.Device] != ru` (`agents.go:198`), message "Automan has done another task on the phone since" (`agents.go:400`).
- Batch readiness: free when `last == nil || !Running && !(job==nil && End==Interrupted)` (`jobs.go:669–670`): an interrupted task blocks batches until dismissed.

### 1.2 Gateway

- `reopenLocked` (`internal/gateway/agent.go:979–1000`) searches only `g.ended` (capped 50 by `endLeaseLocked`, `record.go:349–352`, empty after restart). Needs `Trusted || Pilot`, same device and agent name; resets state/ended/outcome/summary; `continued=true`. Not found → nil → Connect silently makes a new task.
- `continued` (`agent.go:817`, `:827`) skips the connect step: Activity cannot show where a continuation starts.
- Read-only is set on every connect from args (`agent.go:818`); the harness sends `read_only` every stretch (`operator.go:200–201`). The history row does not store read-only or apps.
- History row (`internal/history/history.go:352–358`); `SaveTask` (`:361–373`) keeps `session_id`, `started_at` on conflict. `SaveStep` upserts on `(task_id, idx)` (`:485`): a reopened task restarting numbering at 0 overwrites earlier steps.
- `approveAgent`: `if g.opt.TrustNewAgents || s.agent.Trusted { g.allowAgent(s.agent); return nil }` (`agent.go:1235`) approves the name permanently. `ConnectFor` forces `Trusted=false` (`internal/mcp/server.go:156–159`). `agentLocked` sets `info.Pilot, info.Continue = true, s.continues[req.Session]` (`server.go:295`).
- Recording: `startVideoLocked` once per lease (`video.go:122–136`); writer path `RecordingPath(v.t.id, v.t.started)` (`video.go:486`); `recording.Create` opens `O_TRUNC` (`internal/recording/writer.go:190`); recordings table one row per `task_id`. A continued task overwrites its recording: a bug today, common under D1.
- `History` (`client.go:311–335`) has no device filter; `HistoryQuery{Search, Before, Limit}` (`api.go:299–303`). `HasTask` (`client.go:988–1001`): `g.ended` then store. `MarkInterrupted` (`client.go:1012–1029`) relabels "gateway stopped"/"disconnected".

### 1.3 Transcript

- `Version=1` (`transcript.go:44`). `Create` uses `h.ID` when set (pattern `^[A-Za-z0-9_-]+$`, `:115`), `<month>/<id>.jsonl` with `O_EXCL` (`:157–161`).
- Entry types: header, message, send, clear, state, task, end (`entry.go:16–24`).
- `List` → `Stat` per file, reading the whole file (`read.go:74–111`).
- `Load` rejects a repeated message id (`load.go:101`): durable queued messages need their own entry type.
- `Loaded.Unsent`, `Loaded.Lost` have no readers.

### 1.4 What the window renders, and what the thread needs

- `ui/ask.go`: one global `askState` (`ask.go:23–64`) per selected phone, from `Pilot.Status(device)`: running (Log messages, Pending with Edit/Withdraw, Waiting, Job/Row), ended (Summary, End, Cost, Tokens, Continuable, Met, Suggested), interrupted Dismiss (`ask.go:531–533`).
- `ui/rightpanel.go`: gateway side: `taskCard` (`:462–524`), `stepList` (`:528–610`, last 8 + "earlier N", screenshot preview) from `gateway.TaskView`; needs cards from `NeedView`.
- Activity: Interrupted Continue/Dismiss (`ui/activity.go:249–255`, `:372–379`) via `Pilot.Status(device)`.
- Other device-keyed callers: `ui/schedules.go:153–197`, `ui/memory.go:56–80`, `ui/jobs.go:78–86`, `internal/standalone/core.go:339,379,389,398,412,441,456,540`, `internal/standalone/schedules.go:184,220,310`, `internal/standalone/memory.go:108,117`, `internal/standalone/state.go:166`, `internal/standalone/control.go:275–276` ("dismiss" control command), `ios/onphone/core.go:290–291`.
- Thread items: person/agent messages (text, time, quotes, from) from `Status.Log` (`Message`, `config.go:238–251`); queued from `Status.Pending`; per-stretch steps by `StepView.At` (`api.go:165`) against stretch starts; per-stretch reply (summary, End, Met, cost, tokens) — Status keeps only the last, so `Status.Stretches` is new; memory card `Status.Suggested`; answered receipts from `panelAnswered` (`ui/panel.go:369`, UI memory); day separators computed.
- Panel width 320 (`ui/view.go:90`); mockup 400.

## 2. Target design

### 2.1 Data model

One conversation = one transcript = one gateway task (row). A stretch = one run of the model in it: the start, or a continue.

Transcript v2 (`Version=2`; `Open` and readers refuse v1):

- Remove `TypeTask`/`TaskEntry`; `Info.Tasks []string` → `Info.Task string` (header).
- New `stretch {at, by}` written when a continue starts (`by` "" = person, else agent name). The header opens stretch 0.
- New `queued {id, at, text, quotes, from}`; the same id again is an edit (last wins). New `unqueued {at, ids}`.
- `end` gains `met *bool`.
- Pending = queued ids − ids with a `message` anywhere − unqueued (set rules: order-free, so writing queued and the model reading can race). A `message` keeps its queued id.
- New `peek.go`: `Peek(path) (Brief, error)` reads the first line and the last valid line (growing the tail chunk for long lines). `Brief{ID, Device, Task, By, Job, Row, Words, Created, Last, Ended, End, Met}`. `List(dir, since)` returns `[]Brief` via Peek.
- New `outline.go`: `ReadOutline(path) (Outline, error)`, a scan without composing: `Stretches []Stretch{Started, By, Opening, Said, Ended, End, Summary, Met, Results, Tokens}` (Opening = text of the stretch's first send; header words for stretch 0), `Pending []Queued`, `Seq`, messages for `Status.Log`.
- `Load` fills `Loaded.Pending` by the same rules; `Unsent`, `Lost` removed.

Harness types (`config.go`): `Status.Stretches []Stretch`; `Stretch{Started, Ended time.Time; By, Opening string; End End; Summary string; Met *bool; Steps int; Cost float64; Tokens int}`; `Status.ID` is the conversation id; `Continuable = TaskID != "" && job == nil && !Running` (no live session needed); new `ErrNotLoaded`; `ErrCannotContinue` loses its "another task since" reason.

### 2.2 Harness

State:

- `runs map[string]*run` by conversation id (the held ones); `active map[string]string` phone → running/starting id (one per phone).
- `index.go`: `id → Brief + path`, `taskID → id`, `device → ids` newest first; built in `New` from `transcript.List(dir, time.Time{})`, updated by `createRecord`, `finishRecord`, `Delete`, sweep.
- `held.go`: held = running; agent-handed (`StartFor` marks `handed`; `keepFor`/`keepEnded` as today); LRU of 8 ended runs the person ran or opened. Eviction is safe: an ended run's transcript is complete. A held run keeps its transcript open (removes reopenRecord's task path).

API (`conversation.go`, moved out of `runner.go`):

```go
func (r *Runner) Start(cfg Config, req Request) (string, error)          // returns the id
func (r *Runner) StartScheduled(cfg Config, req Request, s Scheduled) (string, error)
func (r *Runner) Conversation(id string) (Status, bool)                  // held only
func (r *Runner) Open(id string)                                         // loads off the caller's goroutine, then Notify
func (r *Runner) Active(device string) (Status, bool)
func (r *Runner) Latest(device string) (string, bool)                    // newest non-batch conversation of the phone
func (r *Runner) ConversationOf(taskID string) (string, bool)
func (r *Runner) Steer(id, text string, quotes []string) (Message, error)
func (r *Runner) Edit(id, msgID, text string) (Message, error)
func (r *Runner) Withdraw(id, msgID string) error
func (r *Runner) Continue(id, text string, quotes []string) error        // merges ContinueQuoting
func (r *Runner) Keep(id string, i int) error
func (r *Runner) Drop(id string, i int) error
func (r *Runner) Delete(id string) error                                 // ErrBusy while it runs
func (r *Runner) Stop(device string)                                     // unchanged
func (r *Runner) StopAll()                                               // unchanged
```

- Removed: `Status(device)`, `Dismiss`, `ContinueQuoting`, `abandon`/`endInterrupted` (`resume.go:142–180`), per-phone `restored` handling.
- Restore: every v2 transcript with a Device and no end gets `end: interrupted` (whatever By/Job), then `MarkInterrupted` for its task. Synchronous in `New`, so the index never shows a conversation running that nothing runs.
- Commit before display: `Steer/Edit/Withdraw` append `queued`/`unqueued` before `changedLocked` bumps Version and Notifies. Messages before the transcript exists are written by `createRecord` right after the header. `Continue` writes `stretch{by}` and its message's `queued` before launch. A stretch failing before connect still writes its end.
- Two continue paths, both kept: a run held since its last stretch → `agent.Snapshot()` + Pending (today's; request goldens unchanged). A run loaded by `Open` → the restored path (`transcript.Load` in `agentFor`). `operator.work` always passes the TaskID; delete `operator.go:57`'s reset.
- Ids: transcript `Header.ID = Status.ID` except batch rows, which keep `transcript.NewID()` (orchestrator sub attempts share `sub.ID`, `orchsub.go:210`, and `Create` is `O_EXCL`); `Status.ID` stays `j.task`; the index maps the row's task to its transcript id.
- Agents: `SteerFor` drops the `r.runs[st.Device] != ru` check (`agents.go:198`), keeps ErrBusy; message at `agents.go:400` becomes "This task cannot be carried on: it ended before it reached the phone or the model, or it is a row of a batch job…". A stretch the agent continues has `by = agent name`, the person's `by = ""`.
- Batch readiness: nothing active on the phone (`jobs.go:669–670`).
- Sweep: `HasTask(brief.Task)`, one task per file; deletes file + index entry and drops a held ended run whose task is gone. `heldTranscripts` = held runs' paths.
- Phone cores (standalone, iOS) keep no transcripts: empty index, same held rules; `Latest` = newest held run (as `c.last` today).

### 2.3 Gateway

New `internal/gateway/reopen.go`:

```go
// storedTask reads an ended task back from the history store.
func (g *Gateway) storedTask(ctx context.Context, id string) (*task, error)
// reopenLocked takes back the ended task s continues on d; error when it cannot.
func (g *Gateway) reopenLocked(s *Session, d *device, stored *task) (*task, error)
```

- `Session.Connect` with `s.agent.Continue != ""`: before `g.mu`, `storedTask` via `store.Task` (`internal/history/prune.go:303`), `store.Steps` (`history.go:588`), `Approvals`; rebuild: last `maxTaskSteps` steps for the view, `next = max(idx)+1` (load-bearing: else `SaveStep` overwrites), `stepCount`, `approvals`, `started`, `sessionID` kept, state Working, ended/outcome/summary cleared. Under the lock: prefer the `g.ended` copy, check no live lease holds the task, same device and agent. Cannot reopen → error result (`not_found`), **no** new row.
- Remove `task.continued`: a reopened stretch records a connect step, so Activity shows each continuation.
- `AgentInfo.ForPerson bool` (additive): `approveAgent` = approved → nil; `ForPerson` → nil without `allowAgent`. Scope still from `scopeOfLocked`; conversation apps/read-only from connect args. Not `Trusted` (`agent.go:1235`).
- `HistoryQuery.Device`, `history.Query.Device` (additive).
- `func (g *Gateway) Task(ctx, id) (TaskView, bool, error)`: live, ended or stored with all steps (History mapping). UI reaches it through an optional interface; `API` unchanged.
- Recordings: see 6.1.
- Retention/`DeleteTasks` unchanged. Continuing a conversation whose row was deleted fails with `not_found`; the harness ends that stretch Failed.

### 2.4 mcp

- `ConnectFor(ctx, t, agent, task, forPerson bool)` sets `agent.ForPerson`. Operator passes `forPerson = stretch.By == ""` (false for stretch 0 of a handed task).
- `continues`, `server.go:295` stay.
- D2 is safe this way: the person's stretch skips only the new-agent question and never approves the name; the agent's scope, per-agent rules and the conversation's read-only/apps still apply; the agent still steers/continues over `phone_task_*` while held.
- Batch rows read-only: `ConnectJob` on `jobSrv`, grant and secrets end with the job, `Continuable` false when `job != nil`.

### 2.5 UI (`ui/`, `internal/gwtext`, `cmd/automan/locales`)

Thread model `ui/thread.go`, pure, table-tested; golder's Item idea without an event hub (MyGo immediate mode; Notify + `Status.Version` suffice):

```go
type itemKind uint8 // itemDay, itemPerson, itemAgent, itemRun, itemReply, itemMemory, itemReceipt, itemPending
type item struct {
    ID      string // stable: "m:"+msgID, "run:"+n, "reply:"+n, "day:"+date, "rcpt:"+needID
    Kind    itemKind
    At      time.Time
    Msg     *harness.Message      // person, agent, pending
    Stretch *harness.Stretch      // run, reply
    Steps   []gateway.StepView    // run: this stretch's steps
    Text    string                // receipt, memory
}
type threadInput struct {
    Conv     *harness.Status   // nil for a task with no conversation (outside agent)
    Task     *gateway.TaskView
    Receipts []receipt
}
func buildThread(in threadInput) []item
```

Steps grouped by `StepView.At` against `Stretch.Started`; cache by `(id, Status.Version, task.StepCount, len(receipts))`.

One file per concept:

- `ui/threadview.go`: items (bubbles, run line with expanded steps and read-only notes, dev toggle, reply with outcome/Met/cost/quote, memory card, receipts, day separators).
- `ui/threadsteps.go`: one renderer per step kind (pi's `renderCall`/`renderResult`), reusing `stepDisplay` (`ui/extras.go:326`) and `gwtext`.
- `ui/drafts.go`: per-conversation drafts keyed by id or `"new:"+device` (text, quotes, screen, editID, edit, gen, err); replaces `askState`.
- `ui/composer.go`: `composerMode(...)` (new/steer/continue/new-only/blocked/setup) as a pure function; quote chips, model pill + popover, screen toggle, clock (schedule from the draft), ⌘↩, footer limit + today's usage. `askSetup`, `usageText`, `limitText`, `DescribePilot` move here.
- `ui/dock.go`: needs stack (front card, collapsed rows, collapse arrow), lock card, status bar (working/waiting/locked/needs setup/paused; Take over, Hand back, Stop).
- `ui/conversations.go`: History sheet: `History(HistoryQuery{Device})` rows joined with `ConversationOf`; dot, title, meta, footer link to Activity.
- `ui/panelhead.go`: header (phone · title, schedules with count, history, new conversation), "N other phones have tasks" strip.
- `ui/panelstate.go`: per-phone state: open id (Active, else Latest, else empty), open sheet, `othersOpen`, `needsMin`/`frontNeed`, expanded runs and "earlier", receipts.
- `ui/rightpanel.go` becomes layout only; `ui/ask.go` deleted once emptied.

Behaviour: a task with no transcript (outside agent) opens as a read-only, task-only thread whose composer offers only a new conversation. Not held → `Open(id)` once, empty well until Notify; `Continue` → `ErrNotLoaded` triggers `Open`. Activity: every row "Open conversation" (selects phone, opens thread); `interruptedRun`/`continueInterrupted` go; deleting a row also calls `Pilot.Delete`. Schedules: `StartScheduled` returns the id, `Run` polls `Conversation(id)`. Memory Keep/Drop by id. Jobs: running subs via `Conversation(sub.ID)`. Locales: en with `@key`, zh-Hans, ja in the same commit, then `go tool mygo generate cmd/automan`; remove unused Dismiss strings.

## 3. Commits

Stream A core: transcript, harness, gateway, history, mcp, standalone, ios, docs. Stream B UI: `ui/`, `internal/gwtext`, `cmd/automan/locales`. **B starts from A4** (the interface commit, which brings `ui/` to the new API mechanically, no behaviour change). After A4, A does not touch `ui/`. Every commit passes `make check`.

- **A1** `test: pin continue, steer and request goldens before the conversation work`: held run's continue keeps TaskID and gateway step idx increases; request goldens `internal/harness/testdata/requests/runner-*.txt`, `testdata/operator/*.txt` byte-identical; Pending order/ids across steer/edit/withdraw; `TestNewSessionContinuesTask` (`internal/mcp/mcp_test.go:359`). Helper `h.conv(t, device)` in `loop_helpers_test.go` (Active, then Latest) so most tests survive A4 with a one-line change.
- **A2** `feat(gateway): list one phone's history and read one task`: `api.go` (HistoryQuery.Device), `client.go` (filter, `Task`), `internal/history/history.go` (Query.Device). Tests: device filter; `Task` live/ended/stored.
- **A3** `feat(transcript)!: version 2 with stretches and durable queued messages`: `transcript.go`, `entry.go`, `read.go`, new `peek.go`, `outline.go`, `load.go`. Tests: v1 refused; Peek on a long and on a cut last line; Pending set rules; Outline stretches; `Load` accepts a message whose id was queued.
- **A4** `refactor(harness)!: key the Runner by conversation` (interface commit): `runner.go`, new `conversation.go`, `index.go`, `held.go`, `resume.go`, `record.go`, `operator.go`, `config.go`, `agents.go`, `jobs.go`, `scheduled.go`; callers mechanically: `ui/run.go`, `ui/ask.go`, `ui/activity.go`, `ui/schedules.go`, `ui/memory.go`, `ui/jobs.go`, `ui/ask_test.go` (fakePilot by id), `internal/standalone/*`, `ios/onphone/core.go`. Tests: 4.1.
- **A5** `feat(harness): write queued messages before showing them`: `run.go`, `record.go`, `conversation.go`, `operator.go` (Stretches). Tests: 4.2.
- **A6** `feat(gateway): reopen an ended task from history`: new `reopen.go`, `agent.go` (remove `continued`), `state.go`, recordings per 6.1. Tests: 4.2.
- **A7** `feat: a conversation the person continues is the person's request`: `gateway/agent.go` (ForPerson), `mcp/server.go`, `harness/operator.go`. Tests: 4.2.
- **A8** `fix(harness): agents can carry on their task after another one ran`: `agents.go:198,400`; extend `TestAgentTaskSteerAndContinue`.
- **A9** `refactor(standalone): phone cores show their latest conversation`: standalone `core.go`, `state.go`, `schedules.go`, `memory.go`, `control.go`; `ios/onphone/core.go`. Dismiss becomes the core's own view flag; the "dismiss" control command stays (the Android and iOS apps send it).
- **A10** `docs: conversations, transcript v2 and the reopened task`: `agent-harness.md` (Transcripts, Runner, The window), `client.md`, `CHANGELOG.md`, `CHANGELOG.zh-CN.md`.

Stream B (from A4; rebases onto A5–A9 at the end; touches no core file):

- **B1** `feat(ui): thread items from a conversation and its task`: `thread.go`, `thread_test.go`.
- **B2** `feat(ui): one renderer per step kind`: `threadsteps.go`, `gwtext` additions.
- **B3** `feat(ui): drafts per conversation`: `drafts.go`; `askState` removed.
- **B4** `feat(ui): the right panel as a chat thread`: `threadview.go`, `panelstate.go`, `panelhead.go`, `rightpanel.go`, locales.
- **B5** `feat(ui): the composer and its modes`: `composer.go`, locales.
- **B6** `feat(ui): the dock with needs, lock and status`: `dock.go`, multi-need stack, receipts, locales.
- **B7** `feat(ui): this phone's conversations`: `conversations.go`, locales.
- **B8** `feat(ui): open a conversation from Activity`: `activity.go`; Interrupted Continue/Dismiss removed.
- **B9** `feat(ui): schedules start from the composer and open their run`: `schedules.go`.
- **B10** `test(ui): screenshots for every mockup state`: `ask_shots_test.go`, `zh_shots_test.go`, one per state in `chat-panel.html:292–410`.

Then an independent review by a subagent that wrote none of the code, against this file and the mockup.

## 4. Tests

### 4.1 Pins that change

- `TestInterruptedTaskContinuesAfterARestart` (`resume_test.go:90`): same TaskID; one task in the header; a `stretch` entry; new gateway steps idx > old.
- `TestRestoreChoosesTheLastTaskOfEachPhone` (`resume_test.go:311`): every open transcript ends interrupted (also By and Job), each openable and continuable.
- `TestLoopContinueAndDismiss` (`loop_test.go:622`), `TestLoopNotify`: lose Dismiss; continue part stays.
- Deleted with Dismiss: `TestDismissInterruptedTask`, `TestDismissDoesNotWaitForTheFile`, `TestDismissAfterAFailedContinueAddsNoEnd`, `TestNewTaskEndsTheInterruptedOne`, `TestStartReplacesTheEndedTask`. Kept as a new test: a new conversation on a phone leaves the earlier one openable.
- `TestSweepKeepsARowsTranscriptByItsTasks`, `TestSweepDeletesTranscriptsOfGoneTasks`, `TestRestartTwiceKeepsMessageIDsApart`: one task per file.
- `agents_test.go` `TestAgentCannotContinueAStoppedTask`: now continues after another task ran.
- `ui`: `TestActivityInterrupted` (`activity_test.go:130`), `TestAskAutomanInterrupted` (`ask_test.go:1298`), `TestAskAutomanSteerAndContinue` (`:828`); `fakePilot` (`ask_test.go:27`) by id, recording Open/Continue/Delete.

### 4.2 New tests (each catches a real regression)

- Steps survive a reopen from the store: after restart (`g.ended` empty) Continue reopens the row; first new step idx = old max + 1; old steps unchanged in `store.Steps`.
- No silent new row: row deleted between stretches → Continue ends Failed, no new row in `store.Tasks`.
- D2 approval: the person continues an unapproved agent's conversation → no new-agent need, `agentApproved` stays false, scope is the agent's plus the conversation's read-only.
- Queued messages survive a restart: steer while the model is busy, kill the Runner, New + Open → Pending has it with the same id; Continue sends it once.
- A stretch failing before connect still ends its transcript; the index shows it ended.
- Phone busy: Continue X while Y runs on the phone → ErrBusy.
- LRU eviction: an evicted conversation continues through Load with the same request shape (restored golden).
- Batch rows: transcript id ≠ `j.task`; a retried attempt does not collide.
- Recordings: a continued task's earlier recording is not truncated (6.1).
- `buildThread`: steps exactly at a stretch start; task with no conversation; pending last; item ids stable across Versions.
- `composerMode`: table over the mockup's composer modes.
- Drafts: a draft on phone A is not on phone B nor in another conversation on A.

## 5. Risks and planner's decisions

- Outside agents' tasks without a transcript are read-only threads (no model context; continuing would act inside another agent's row).
- `Latest` skips batch rows.
- Ending every open transcript at startup replaces Dismiss: nothing "held but not ended" across a restart.
- Index built at startup with Peek on every file, all months (the sweep, not `restoreMonths`, bounds a conversation's life). Risk: startup time; benchmark 1000 files in `index_test.go` (A4).
- Context grows with each continue; `clear` entries cut old results; no compaction here.
- An agent can read the person's messages in a conversation it handed over via `phone_task_status`, as with steering today.
- If an agent's approval was removed, scope falls back to `DefaultScope`; the conversation's apps/read-only still narrow it.
- A4 must be mechanical in `ui/`; a behaviour change there moves to B.

## 6. Lead's decisions on the open questions

1. **Recordings of a reopened task** — owner, 2026-12-04: one recording per stretch. The recordings table is keyed `(task_id, started)` with the path `RecordingPath(taskID, leaseStarted)`; Activity lists a row's recordings in order. Part of A6 (history schema, gateway video, the export and Activity readers of `store.Recording`).
2. **Panel width**: follow the approved mockup (400); check the window's minimum width and the device column with screenshots.
3. **Agents seeing the person's stretch**: unchanged from today: `phone_task_status` shows the whole conversation.

## Deviations

What the build did differently from this plan, and why.

### A3

- `Info.Tasks` is gone without an `Info.Task`: `Info.Header.Task` already holds the one task. `Brief` embeds `Header`, so `Brief.ID`, `Device`, `Task`, `By`, `Job`, `Row`, `Words`, `Created` are the plan's fields; it also has `Path`, `Summary` and the header's `Agent` (the sweep needs it).
- `Outline.Said` holds the messages the model read (with their quotes and `from`) for the whole conversation, not a `Said` per stretch: the window places them by time, as it does steps. `Outline` embeds `Info` (`Seq`, `Turns`, `Results`, `Tokens`).
- `Load` and `ReadOutline` take a message out of `Pending` when the conversation keeps it; a message a crash-cut turn took with it is pending again.
- Between A3 and A6 a conversation continued after a restart still runs as a new gateway task, which the transcript no longer records (no `task` entry): the gateway reopens the stored task only from A6.

### A4

- `Status.Stretches` (with `Stretch.Tokens` an `int64`, as `Status.Tokens`) is filled from A4, not A5: `Open` builds it from the outline, and the Runner keeps it as stretches start and end. The `stretch` entry is still written by `reopenRecord`, after connect; A5 moves it before launch.
- `Steer` takes quotes and `Edit` returns the changed message, as the API above says; `Edit` with empty text withdraws.
- `SteerFor` keeps an equivalent of the `r.runs[st.Device] != ru` check until A8: an agent cannot carry on its task once another conversation of the phone changed since (`Latest`).
- `Continuable` is as today for a held run (it has an agent or was opened, has a task, is no row). An opened conversation is continuable when it has a task and a phone, is no row, and its agent's definition still loads as Automan's operator.
- Rows: the last ended row of a phone stays held while nothing runs on the phone (the jobs read their end from it); `ConversationOf` of a row's task is its `Status.ID` while held, its transcript id after.
- A held run keeps no file open: each stretch opens its transcript again (`reopenRecord`), so that `keepOpen` holds no file handles.
- An opened conversation's `Log` holds the person's and agents' messages only (`Outline.Said`); its steps are in the gateway's task.
- The sweep still lists the folder (once a day) rather than reading the index: the disk also has files this Runner did not write.
- Restore writes the `interrupted` end at the time of the transcript's last entry, so that `Latest` keeps the order the conversations had.
- `Continue` of an id the Runner never had is `ErrNotFound`; of one on disk it does not hold, `ErrNotLoaded`.
- Dismiss is the caller's own view flag from A4, in `ui/` (`askState.dismissed`) and in `internal/standalone` (`Core.dismissed`), with `Latest` behind it; A9 keeps the standalone one.

### A5

- A message is on disk (appended and synced) before the status shows it; a write that fails is logged and the message still goes to the model, as the recorder does with a transcript it cannot write.
- `Continue` opens the transcript and writes `stretch` and the message's `queued` under the Runner's lock, before it launches the stretch; the transcript stays closed between stretches (A4).
- The LRU test drops the run from `Runner.runs` rather than opening nine conversations: what it checks is that the request from `transcript.Load` matches the held run's.

### A6

- `storedTask(ctx, s)` takes the session and reads its `Continue` itself; it reads the task's `ApprovalCount` rather than its approvals, which the reopened task only counts.
- A continue the gateway refuses (`not_found`) ends the stretch as `Error` with the gateway's words, as any failed connect does, not as `Failed`.
- Recordings: the history keeps `history.Recording.Started` as the stretch's start (the key, with the task) and `Origin` as the file's start; the file is `<month>/<task>-<stretch start in ms>.mp4`. `Store.Recording` became `Store.Recordings` (none is no error; `ErrNoRecording` is gone), `Gateway.Recording` became `Gateway.Recordings`, and the export's JSON has `recordings`, a list, with the second stretch's file named `…-<task>-2.mp4`.
- `ReplaceRecording` finds the row by task and path, so making one stretch's file smaller leaves the others.
- The recordings table changed in place (`PRIMARY KEY (task_id, started)`), with no migration, as decided: a history made by an earlier build keeps its old `recordings` table, which `CREATE TABLE IF NOT EXISTS` leaves as it is, and recording reads and writes fail there until the table goes.
- `Gateway.Recording` (the last stretch's) stays for one commit, so that every commit builds while `ui/` moves to `Recordings` in a commit of its own; the commit after removes it.

### A7

- `ForPerson` counts only on a session of Automan's own agent (`Pilot`), which only Automan's MCP server opens.
- The test is the gateway's: a handed conversation whose agent the person never approved does not come about through the harness, which needs the approval for the agent's own first stretch.
- This commit also removes `Gateway.Recording`, which A6 kept while `ui/` moved to `Recordings`.

### A9

- The phone cores' view (Active, else `Latest` behind the core's own `dismissed`) came in A4; this commit keys the core's cached gateway task (`Core.last`) to the shown conversation's task, so that Start and Dismiss no longer clear it by hand. No test: no path reaches another conversation's cached task today.
- `ios/onphone` needed no change: it sends `dismiss` to the standalone core as before.

### Stream B

- `buildThread` runs each frame, without the cache by version: a step's status changes in place (an approval answered) without a new step, so a cache keyed on the version and the step count would show it stale, and building is cheap next to drawing.
- The window does not wire `Pilot.Notify`; the thread polls each second while a run is live or a conversation is being opened, as the Ask box did.
- `Status` has no flag for a question about the screen: the panel keeps the conversations it started with Extra.Screen (`panelState.screen`), so the chip shows in this session only.
- A phone's thread (`chooseThread`, tested): a run that started after the person's last choice, else what they opened (History, Activity, New conversation), else what runs there, else the newer of its latest conversation and its latest outside task the gateway still lists.
- The panel is 400 wide and the window's whole height, beside the phone's own header; the window's least width goes from 960 to 1040 so the phone keeps the room it had. The phone's header stays on one line, cut short.
- `dock.go` comes with B4, with the bar of the task on the phone (Take over, Hand back, Stop): the task card that held them goes in B4. B6 brings the needs stack.
- The schedules sheet comes with B4: the Scheduled section under Tasks goes with the task list.
- Receipts are the person's answers this session (the floating panel's `remember`), the newest 200; Activity keeps the rest.
- About the screen is the box's toggle, as in the mockup: it changes the placeholder and the button to Ask, and Ask starts the question. It does not show on Continue, which asks nothing of the screen.
- The box keeps the fields' names ("Task for Automan", "Message for Automan", "Next message for Automan") for assistive technology, with the mockup's placeholders.
- No box while the keychain has not answered whether the model's key is saved (a frame or two), rather than one that flips to setup.
- A conversation that started and ended after the person's last choice shows (`chooseThread`): it was not there to choose, and the thread would else fall back to an empty one when it ends.
- Dismiss is gone: New conversation takes its place. Until B8 Activity keeps Continue on an interrupted task, which opens its conversation.
- The bar's Stop is named "Stop {agent}'s task" for assistive technology, and shows Stop.
- The fold and the request in front are the panel's, not each phone's: the dock lists the requests of every phone. The dock scrolls past 62% of the panel's height, as in the mockup; the first-connection card's tests use a taller window to have it whole.
- The phone's conversations are its tasks from History (`HistoryQuery.Device`), each opening its conversation when Automan ran it, else the task; what runs there comes first. A conversation that never reached the phone (it ended before connecting, as without a key) is not listed once another started. The sheet covers the panel below its head, as in the mockup: the requests stay in the floating panel and the sidebar meanwhile.
- Activity's Open conversation shows on every task whose phone is still added; Continue on an interrupted task is gone with it (the conversation's box continues it). Deleting a task deletes its conversation's transcript too (`Pilot.Delete`), and a phone that showed it shows its default thread again.
- A schedule's run keeps its conversation's id (`schedule.Run.Conv`, in `internal/schedule`, which neither stream owned): the dialog's recent runs open it in the phone's thread, the one that runs opens what runs there, and the notification opens it too. Skipped runs have none and stay text. The sheet's rows open the dialog, as in the mockup.
- An outside agent's task shows the box for a new conversation without the new-only note, as in the mockup: the note is for Automan's conversations that cannot go on.
- The thread keeps its end in view while the person has not scrolled away, also when the dock under it grows (a request arrives), not only when items arrive.
- All phones has no strip of the other phones' tasks: its rows list every phone.
- With no box (no model chosen for Automan, Automan off), the dock keeps a gap above the window's edge.
- The schedules sheet's rows look like the history sheet's, and a schedule that runs says "Automan is working".
- `TestThreadScreenshots` (`ask_shots_test.go`) draws the panel's states in each language and theme as `thread-<state>-<theme>-<lang>.png`, the dialogs as the whole window; the approval, handoff, unlock and setup cards the mockup marks unchanged are drawn once each in the dock (approval, deny-note, question, unblock, newagent, handoff, unlock), not in each of their variants. `TestChineseScreenshots` draws the whole window with the panel as before. `TestPanelScreenshots` keeps the floating panel's.

### Composer

The box after [mockups/composer.html](mockups/composer.html), the part that needs no new data: no reasoning or permission menus, no context meter, and nothing of a model's pictures, reasoning or context length in its menu.

- Attach has Pictures and Current screen, not Text or link: on the computer the field takes pasted text and links as words; `Extra.Shared` stays for what phones share into Automan.
- Continue has Skills on as the conversation's menu (`Pilot.SetSkills`), not as `/skill:` words. Attach is on for every message since 2026-12-05 (below).
- The clock opens the schedule dialog, without its task and phone fields and with Done for Save, rather than the mockup's small popover: repeats, a condition and a time zone need its fields. Done gives the draft the schedule; its chip says how it repeats and when it runs next, and the send button, Schedule, saves the task with its skills. A schedule keeps words only, so a schedule turns Attach off and pictures or the screen turn the clock off, and Schedule needs words. The Schedules sheet's New schedule still saves from the dialog itself, which no longer empties the box.
- Pictures with an empty field go with "Explain what the pictures show.", as the screen does with its question.
- Skills: at most `harness.MaxAsked` (3), the others then off; a skill is `/skill:a /skill:b ` before the words (`harness.AskSkills`), which the person's message in the thread shows as typed. The built-in guides, which `/skill:` also takes, are not listed.
- The menus keep the app's popover (`menuPanel`, rows with an inset rounded fill) and search field (`TextInput.Search`), not the mockup's filled field with a magnifier. They hang over the box, as wide as it, from their button's right end: MyGo flips a panel that would overflow before it moves it, and hung from the left one would.
- Disabled buttons are MyGo's half opacity, but the send button, which is gray as in the mockup. The count on Skills, and on the head's Schedules, is in the button indigo with a ring of what it sits on, which the lighter accent of dark mode was too faint for.
- Quotes are one-line chips with the quote's bar, their whole text in their accessible name.
- A picture pasted is read with `mygo.Clipboard.ReadImage`, which needs the app: no test pastes one. Files dropped are tested (`Tester.DropFiles`).

### Review fixes

After the independent review of the branch. Findings 1 (an earlier build's `recordings` table) and 5 (v1 transcripts left on disk) stay as decided: no migration, no cleanup.

- Recordings: `RecordingView.Stretch` is when the stretch began (the file may start later); a recording marks only the steps from its stretch's start to the next one's, read from the history, with the live steps not stored yet. The test sleeps 2 ms between stretches: the history keeps times in milliseconds.
- A message is refused (`ErrNotRunning`) once the stretch's transcript closes, rather than written atomically with the end; Edit and Withdraw are refused then too. The end does not wait for a message sent in between.
- `Continue` claims the conversation under the Runner's lock (`run.claimed`, `busy()`) and opens the transcript and writes the `stretch` entry outside it; a Stop while it claims cancels the new stretch, and `Close` waits for it. No test: the change is in where the lock is held.
- `SteerFor` into the person's stretch asks the gateway whether the agent is approved now (`AgentApproved`) and refuses with `ErrAgentNotApproved`, which `phone_task_steer` answers as `scope_denied`. No test: the gateway has no way yet to take an approval back.
- Message ids: `agent.Snapshot.Seq` carries the counter, so a withdrawn id is never given again; requests stay as they were.
- The phone cores (no transcripts folder) hold only each phone's latest ended conversation, which is all `Latest` shows.
- A conversation that ended before it reached the phone (no key) gets a transcript at its end, with no task and `Created` its start; `Created` is the conversation's start in every transcript. The sweep keeps a transcript with no task until `noTaskAfter`, ended or not. `Runner.Unreached` lists them, and the phone's conversations sheet merges them with History's tasks, newest first. This replaces Stream B's "not listed once another started".
- `Status.Screen` says the conversation asks about the screen; `panelState.screen` is gone, and the chip shows after a restart too.
- `Runner.Open` records why it failed (`OpenFailed`); an id the index lacks is `ErrNotFound` at once, and a delete during the open is one too. `Runner.Peek` is the held status, else the index's (`briefStatus`), without reading the transcript.
- The window wires `Pilot.Notify` (`Options.BindRedraw`) and no longer polls while a conversation opens; the thread's one-second tick runs only while a run is live, for its time. This replaces Stream B's polling.
- The thread: a conversation is as new as its last run (`lastRun`: `Resumed`, else `Started`) for `chooseThread`, not its end, so a thread the person left while it ran does not come back when it ends. The dock counts the last run's steps and time. All phones reads each phone's thread with `glanceThread` (Peek and the gateway's live tasks), opening nothing. A failed open or task read shows Try again, and is not tried again by itself. A Continue refused with `ErrNotLoaded` opens the conversation and goes on once it is held (`draft.again`).
- A busy phone keeps an ended conversation's draft and its Continue words, with why it cannot go on.
- Activity's Delete is off while the task's conversation runs, as between Continue and the gateway's connect.
- Activity: one Watch recording for a task with one recording; a continued task's Watch recording opens a menu with one "Recording n · when" for each stretch, in order.
- `BenchmarkIndex` (1000 transcripts of 40 messages, `transcript.List` into the index, Apple M4): about 25 ms and 78 MB allocated per pass, most of it the 64 KB header reader of `transcript.Peek` for each file.

### Model switching

Built after the thread, at the owner's request (2026-12-04): the person may change a conversation's model, as in pi, overruling agent-harness.md's "Leave for now". The chip of the box is a menu in Continue and Steer too, and its choice is the conversation's (`Runner.SetModel`); in a new conversation it still sets Ask Automan's model. The design is in agent-harness.md (Layer 1's replay rule, the `model` entry, `SetModel`). Where it differs from pi, or from the request:

- A turn of another Claude model on Anthropic's own service goes back with its blocks, thinking included, where pi sends only same-model turns raw: Anthropic's API takes another Claude model's thinking blocks and drops what the model cannot read, and leaving them out would lose that reasoning for good. On every other service and API, only the same model's turns go back raw.
- A foreign turn with no text and no calls is left out, as pi does.
- Call ids are rewritten only in foreign turns, and only when they fail `^[a-zA-Z0-9_-]{1,40}$`: Anthropic's pattern, held to Chat Completions' 40 characters. The new id is a hash of the old, so the same id becomes the same in every request and the cache holds.
- No synthetic results for calls without one: the agent already answers calls that did not run, and a transcript cuts a turn whose results are missing, so a conversation never holds a call without its result.
- Each assistant entry carries the model that wrote it (`model: {service, name}`). A `model` entry written while a request is in flight comes before the old model's turn in the file, so the order of entries cannot say which model wrote a turn.
- `transcript.Peek` reads the header and the last line only, so its `Header.Model` is the model the conversation began with; `Stat`, `Load` and `ReadOutline` apply the `model` entries. Nothing reads the model from the index (`briefStatus` has no `Config`), so this shows nowhere.
- `SetModel` waits (for the status to change) while a Continue opens the transcript or a stretch closes it, so that one writer at a time appends to the file. A model chosen while the first stretch creates its transcript is written after the header (`createRecord`). No test for either: the windows are where locks are let go.
- A model chosen while the first stretch starts is kept over the agent definition's model.
- The step, time and cost limits stay the conversation's. Tokens and cost are priced turn by turn with the model each went to, in the status, the transcript's outline and the usage log; the cost limit counts both models, and "priced" follows the model in use.
- Stretches do not record their model; the thread shows a line where the model changed (`Status.Switches`).
- The box's menu in a conversation drops the task-limit row: its Change opens Settings, which sets new conversations' limits, not this one's.
- The box's other gates are as before: Continue still needs Ask Automan's model and key to be set up, not the conversation's.

### Pictures and the screen on every message

The owner's decision of 2026-12-05: every message of a conversation may carry pictures and ask about the current screen, not the first alone. `Runner.Steer` and `Runner.Continue` take the start request's `operator.Extra`, with its checks (`MaxImages`, the types and size); the phone cores' `steer` and `continue` take its `screen` and `images` ([standalone-phone.md](standalone-phone.md)). Where it differs from the request, or decides what it left open:

- "The current screen" is the screen as the model reads the message, not as the person sent it. A message that waits while the task runs gets the screen read just before the request that carries it (`phone_observe` in `BeforeSend`), on the task's display, which does not move the task off a background display; a message that arrives while that request is being put together is owed the screen and gets it with the next one. The message Continue sends, or one that waited until a stretch starts, gets the screen the stretch connects with (`own_screen`), as the first message does.
- A message to a conversation needs words or quotes, as a new task needs words: pictures or the screen alone are `ErrEmpty`. The box fills in the words it fills for a new conversation ("Explain what the phone shows." / "Explain what the pictures show.").
- `Extra.Shared` goes with a new task only: `Steer` and `Continue` refuse it (`ErrExtra`), and the phones' `steer` and `continue` leave `shared` out.
- An edit changes the words and quotes; the pictures and the screen stay. A withdraw deletes the pictures' files with the message. Pictures that wait are saved in the transcript's files once, as they arrive (`queued`), and the message the model reads reuses them.
- The thread shows a message's pictures as a chip with their count (`askPictures`), not as thumbnails, for the opening too, which showed none before: the gateway's step and the status keep the count, not the pictures. The screen chip moved from the opening's chips to every message's (`messageChips`).
- `gateway.PersonSaidQuoting` became `PersonSaidWith(device, gateway.Said)`: the person's step carries `pictures` and `screen` in its args, which the thread, the steps over MCP (`stepLine`) and the phones read.

### Toolbar order and the context meter

The owner's request of 2026-12-05: Attach, Skills and Reasoning on the left, then the divider, the model's chip and the context meter, Send at the far right; the meter a toolbar button, a gauge (MingCute `dashboard_2_line`, the clearest of the four at 16 points) and the share, with a three-line tooltip. As built:

- The meter shows in a new conversation too, at 0% with Ask Automan's model's window, and in a conversation before its first answer. The window is `Status.Context.Window`, else the providers' list's (`Describe`); with neither the meter is the tokens alone, and with no tokens either it is not there.
- The tooltip's last line is "Based on the last request", or "Estimated after summarizing" while `Context.Estimated` holds a count; before an answer it has no such line. The box's draft is not counted, so the line does not say "and the current input".
- The tooltip has the look of the app's other tooltips (the theme's inverse colors), with the title bold, not a card.
- The panel's 400 points do not hold every item whole: with Opus 5.5 and Medium in English the name was cut by about 7 points. Rather than cut the name, the toolbar gives way in steps (`toolbarFit`, from the last frame's widths): first the model chip's chevron, then the meter's share, which leaves the gauge, amber from 80%, and the numbers in its tooltip. The toolbar's spacing is a little tighter for it: no gap between the buttons, 6 points around the divider, 6 inside the chips and 5 inside the reasoning button and the meter. In English the chip of a conversation shows without its chevron; in Chinese and Japanese, whose reasoning level is one character, it keeps it. A new conversation with the clock shows the gauge alone. On All phones the phone's chip comes first and the model's name ends in an ellipsis.
