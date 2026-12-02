# Agent harness: Automan's own agents, after pi

Status: proposal, accepted in direction on 2026-12-01 and checked against the code that day; phases 1 (`internal/llm`), 2 (`internal/agent`, `internal/transcript`, `internal/harness`) and 3 (agent definitions and skills; plan in [agent-harness-phase3.md](agent-harness-phase3.md)) are built, the rest is not; where the work stands, open items and the way of working are in [handoff.md](handoff.md). Each phase below ends in a release and updates this note with what was built. Where a section says "today" it means the code before phase 2 unless it names the package; Layer 2, Transcripts and the Runner below say what exists.

Automan's own agent, Ask Automan (`internal/harness`, once `internal/pilot`), does one task on one phone. This note plans turning it into a layered agent system modelled on [pi](https://github.com/badlogic/pi-mono): a model layer, a generic agent core, and a harness with agent definitions, persisted transcripts, skills, templates and sub-agents. On top of it Automan gets its own orchestrator, which splits a task into sub-tasks that each control one phone, so that batch work on many phones needs no outside agent.

Two words in this note: a **gateway session** is an agent's connection to the gateway (`gateway.Session`, as today); a **transcript** is a conversation with a model, kept in a file (`internal/transcript`, new). The package is not called `session`, which `gateway.Session` and the history's sessions table already use.

## Contents

1. [Goals](#goals)
2. [The scenario](#the-scenario)
3. [What exists today](#what-exists-today)
4. [What we take from pi, and what we leave](#what-we-take-from-pi-and-what-we-leave)
5. [Target architecture](#target-architecture)
6. [Layer 1: `internal/llm`](#layer-1-internalllm)
7. [Layer 2: `internal/agent`](#layer-2-internalagent)
8. [Transcripts: `internal/transcript`](#transcripts-internaltranscript)
9. [Layer 3: `internal/harness`](#layer-3-internalharness)
10. [Orchestrator and sub-agents](#orchestrator-and-sub-agents)
11. [Jobs](#jobs)
12. [Datasets and secret values](#datasets-and-secret-values)
13. [Job grants](#job-grants)
14. [Entry points](#entry-points)
15. [The window](#the-window)
16. [Phases](#phases)
17. [Not doing](#not-doing)
18. [Risks and open questions](#risks-and-open-questions)

## Goals

- **One agent core for every agent Automan runs.** Ask Automan, the tasks agents hand Automan over MCP (`phone_task_run`), scheduled tasks, and the new orchestrator and its sub-agents all run on the same loop, transcripts and tools.
- **Batch work on many phones from Automan alone.** The person gives a goal or a set of steps, a dataset (one row per sub-task) and some phones; Automan hands each row to a sub-agent that controls one phone, runs them in parallel, and reports back.
- **Secret values never reach a model.** Passwords, tokens and keys from a dataset are typed by Automan at the moment of typing; the models, Activity, history, transcripts, screenshots and exports never hold them. [Masking](#masking) says where this is certain and where it is best effort.
- **The safety model stays.** Every phone action still goes through `gateway.Session` and the rules in `internal/policy`. No hook of the agent core decides whether an action is allowed. A batch is authorized once, for a narrow scope, and payments, messages, the phone's passcode and blocked apps keep their rules.
- **Runs on the phone too.** `internal/standalone` (the Android core) and `ios/onphone` import `internal/harness` (phase 2; they imported `internal/pilot`). The new packages hold no cgo (`CGO_ENABLED=0 go build ./...` passes on the computer) and build into both cores (`scripts/androidcore.sh`, `ios/build.sh`, which link them with cgo through `internal/standalone/libcore` and `ios/core`).

## The scenario

The case this design is built for:

> Run the same operation on 4 test phones for 20 rows of data. Each row holds an email, a password, an API token and a region. On each phone: install Demo App 1.4 from `app-release.apk`, sign in with the row's email and password, paste the row's token in Settings › Developer, pick the row's region, take a screenshot of the home screen. When a phone finishes a row, clear the app's data and take the next row. Ask me for verification codes. Retry a failed row once.

What it needs:

| Need | Where |
| --- | --- |
| A table of inputs, some of them secret | [Datasets](#datasets-and-secret-values) |
| The same steps for every row, with the row's values | [Templates](#templates) and [variables](#variables-in-a-sub-agents-task) |
| Rows handed to phones, in parallel, retried, with a total | [Jobs](#jobs) |
| Installing the app and clearing its data, by Automan's code | [What Automan's code does around a row](#what-automans-code-does-around-a-row) |
| One authorization instead of one approval per phone and app | [Job grants](#job-grants) |
| A free-form goal split by a model ("check these 5 apps for updates on every phone") | The [orchestrator](#orchestrator-and-sub-agents) |
| A view of all of it | The [task center](#the-window) |

Other inputs are columns too: a username, a one-time setup code, an invitation link, a cookie, a shipping address. Nothing in the design is specific to accounts.

## What exists today

`internal/pilot` held three layers in one package (about 5,500 lines without tests). Phase 1 moved the model code to `internal/llm`; phase 2 renamed the package `internal/harness`, took the loop out of it into `internal/agent`, and added `internal/transcript`. The table says where each concern is now:

| Concern | Files | Notes |
| --- | --- | --- |
| Model APIs | `internal/llm`: `messages.go`, `chat.go`, `responses.go`, `apis.go`, `http.go`, `send.go` | Moved in phase 1. Anthropic Messages over plain HTTP (no SDK), OpenAI Chat Completions and Responses. One request, one answer: nothing streams. `llm.Send` is stateless: the caller keeps the `[]llm.Message` (see Layer 1). Cache markers, context editing at Anthropic, trimming of old screens elsewhere. |
| Services, prices, usage | `internal/llm`: `services.go`, `price.go`, `usage.go`, `check.go`, `genservices/` | Moved in phase 1. 18 entries in Settings › Agents › Ask Automan (16 services and two custom addresses). `go generate ./internal/llm` writes the list for the phone apps. Usage by day, service and model. |
| The loop | `internal/agent` (`agent.go`, `loop.go`): the generic loop. `internal/harness` (`operator.go`, `tools.go`, `end.go`): the phone operator on it | The harness opens an in-memory MCP session to Automan's own `mcp.Server`, calls `phone_connect` and `phone_release` itself, gives the model the server's tools minus `leftOut` (`phone_connect`, `phone_release`, `phone_app`, `phone_device`, `phone_files`, `phone_logs`, `phone_task_*`; an unattended run also loses `phone_handoff`) plus `finish` and `remember`, repeats `approval_pending` with its `approval_id` itself, ends on `stopped`. Every tool is `Sequential`: calls run one at a time. |
| Steering and Continue | `internal/agent` (`Steer`, `Edit`, `Withdraw`, `Pending`), `internal/harness/runner.go`, `run.go`, `agents.go` | The Runner's `Steer`, `Edit`, `Withdraw` (pending messages read before the next request), `Continue`, `ContinueQuoting`, `SteerFor`. A new `agent.Agent` serves each stretch (first run or Continue), made from the last one's `Snapshot`. |
| Transcripts | `internal/transcript`; `internal/harness` (`record.go`, `resume.go`) | One JSONL file for each task of the person's (and of an agent's, which is never restored): written as the agent's events arrive, read back at start for a task that was cut off. |
| Context | `knowledge.go`, `memory.go`, `prompt.go`, `extra.go` | Person-approved notes; app guides (package `guides`) injected once after the app's first screen; the system prompt is built in code and is the same for every task with the same step limit, memory switch and schedule rules, so its cache is shared. |
| Agents' tasks | `agents.go` | `StartFor`, `Task`, `Tasks`, `Wait`, `Cancel`, `SteerFor`; `ForAgents` adapts the Runner to `mcp.Tasks` (`internal/mcp/tasks.go`). |
| Schedules | `scheduled.go` | `StartScheduled`. `internal/schedule` imports nothing of Automan's: its `Host` (`ui/schedules.go`, `internal/standalone/schedules.go`) starts the task. |

Limits of the design before phase 2, which this plan removes (the first is removed for the person's own tasks):

- The conversation lived in memory: a restart lost it, and only a phone's latest task could continue. Now a task that Automan's closing or a crash cut off continues after the restart (an agent's task, `phone_task_run`, does not), and a task that ended before the restart still cannot.
- The loop knows only phone tools; there is no way to give an agent other tools.
- One kind of agent, one system prompt; no skills, no templates.
- No orchestration: running tasks on several phones means an outside agent calling `phone_task_run` for each.
- Secret values reach the model: an agent types a password as `phone_type { text }`. Automan masks what it keeps only for password and one-time-code fields (`internal/gateway/secret.go`); a token typed into an ordinary field stays in plain text in the step, the history's screen text and its screenshots.

Callers of `internal/harness`: `cmd/automan/app.go`, `ui/ask.go`, `ui/activity.go`, `ui/run.go`, `ui/memory.go`, `ui/schedules.go`, `internal/standalone/{control,core,history,memory,schedules,state}.go`, `ios/onphone/core.go`.

### What the plan builds on, and what is missing

Checked in the code; each line is something a later section depends on.

- **Results are text.** A tool's result reaches the loop as rendered text and an optional JPEG through the in-memory MCP session (`mcp/render.go`, `harness.parse`). The loop reads the status from the first line. It never sees a `screen.Screen`.
- **One place builds what an agent reads.** `Gateway.agentView` and `screenResult` (`gateway/pipeline.go`) make the lease's view of each screen, and the diff against the last one. Nothing there masks by value today: the comment in `secret.go` says the agent's own result keeps the screen as it reads, field included. Since phase 2 a result to Automan's own session carries a second form, `Result.Kept`, which is what the history would keep (see [Transcripts](#transcripts-internaltranscript)).
- **One-time codes are the precedent for masking.** With "Hide codes from agents" on, reads come with codes masked (`policy.MaskScreen`), the agent's screenshot is covered where reads place a code and where OCR of the picture finds one, and no screenshot is returned when a code cannot be placed (`gateway/codes.go`).
- **History masks by field.** `hideTyped` and `credentialPlaces` mask password and code fields. History keeps no screen text of a blocked app the person allowed for the task.
- **Who a gateway session is comes from the MCP server alone.** `mcp.Server.agentLocked` builds the `gateway.AgentInfo` of Automan's own sessions (`Trusted`, `Pilot`, `Continue`, `Unattended`); an outside client cannot set these. New fields are additive.
- **One lease per phone.** A second `phone_connect` gets `lease_held`; an offline phone `device_offline` (a lease survives 60 s of disconnection); a paused one `device_paused`. The gateway queues nothing.
- **Approvals.** A call that asks blocks up to 45 s, then returns `approval_pending`; `run.call` repeats it. The card shows in Needs you. The time does not count against the task's limit.
- **A Touch ID that lasts.** The unlock window (`gateway/unlockwindow.go`): the person confirms once, the gateway keeps the PIN as bytes in memory only, and zeroes it when the window ends, at most 24 hours later. Never for an unattended run.
- **A standing answer the gateway checks before it asks.** `policy.Engine.Standing` for installs, per agent, phone, app id and signer; never while every action asks. The engine lifts no deny with it.
- **`internal/secret`.** `Reveal` asks the person (Touch ID, Windows Hello, the keyring's password) and returns the secret. `Get` reads without asking only model keys and the traffic CA key. There is no call that only confirms presence. Windows' Credential Manager keeps at most 2,560 bytes a secret (`credman_windows.go`).
- **Schedules.** One task on one phone, one at a time. An unattended run has no `phone_handoff`, denies payments, and treats an approval nobody answers in 60 s as a denial ([schedules.md](schedules.md)).
- **Phone cores.** The phone app hands the core the model key with each `start` and `continue`; the core keeps none and has no keychain.
- **Missing: clearing an app's data.** `phone_app` installs, uninstalls and stops. No driver clears data. `uninstall` asks every time and has no "Always allow".
- **Missing: saved files per row.** `phone_observe { save }` writes into the phone's folder on the computer and replaces a file of the same name.
- **Updates.** An automatic update waits while a task runs or something is busy (`ui/update.go`, `activity`). Between two rows of a job no task runs.
- **Typing on an iPhone pastes.** The person's pasteboard is saved, set to the text and put back (`internal/driver/ios/type.go`).

## What we take from pi, and what we leave

pi (`badlogic/pi-mono`, now `earendil-works/pi`) is four layers: `pi-ai` (one streaming API over many providers), `pi-agent-core` (a generic agent loop), the harness in `pi-coding-agent` (sessions, context files, skills, prompt templates, extensions, modes) and the apps.

| pi | Automan | Why |
| --- | --- | --- |
| `pi-ai`: one `stream()` over providers, usage and cost | **Take** the shape, without streaming for now: `internal/llm`, out of `internal/pilot` | Other agents (the orchestrator) need models without phone code. |
| `Agent` loop: tools with JSON Schema, events `agent_start` … `turn_end`, `beforeToolCall` / `afterToolCall` / `prepareRequest` / `finishTurn` hooks, `steer` and `followUp` queues, `abort` | **Take**: `internal/agent`, with the hooks the two built-in agents need (after a tool, at a turn's end) | The loop becomes generic. The gateway's checks stay where they are. |
| The agent holds its messages; the harness saves and loads them | **Take** | `agent` does not know files; `transcript` does not know the loop. |
| `transformContext` / `convertToLlm` for custom message kinds | **Take**, as one function | The person's messages, notes and guides are kinds of messages with their own rules for the model (old results cleared, guides kept). |
| Tools run in parallel unless one of a turn's tools is sequential | **Take** | Phone tools are sequential; the orchestrator's read-only tools are not. |
| Sessions as JSONL trees (`id`, `parentId`), branch, fork, compaction that keeps the originals | **Take** the file and resume; compaction with the orchestrator; branching from an earlier step is not built | Restart-proof tasks, Continue from any ended task, and a record of what the model read. |
| Context files (`AGENTS.md`) and system prompt files | **Partly**: agent definitions carry the system prompt; the person's notes stay as they are | Automan has no project folder; notes are its context files. |
| Skills (agentskills.io `SKILL.md`, descriptions in the prompt, full text on demand) | **Take** | The person can add their own ("Demo App sign-in"); app guides show next to them. |
| Prompt templates | **Take** as task templates | "Save as template" in a batch. |
| Agent definitions (`.md` with `name`, `description`, `tools`, `model`) from the subagent example | **Take** | Built-in phone operator and orchestrator; the person may add more. |
| `subagent` tool: single, parallel (≤ 8, 4 at once), chain with `{previous}`; isolated contexts; results capped; abort cascades | **Take**, with phones as the unit of parallelism | The core of batch work. |
| Extensions in TypeScript with full process rights, 30+ events | **Leave** | An extension could act on a phone around the gateway. Skills, definitions and templates cover customization. |
| Interactive, print, JSON, RPC and SDK modes on one core | **Take** the idea | The window, MCP, `automanctl task`, the Android control socket and iOS all call the harness. |
| Subscription login (`/login`), cross-provider handoff mid-task | **Leave for now** | Not needed for the scenario. |

## Target architecture

```
 ┌──────────────────────────────────────────────────────────────────┐
 │ Entry points: ui (task center, Ask Automan, schedules) · mcp      │
 │ phone_task_* · automanctl task · internal/standalone · ios/onphone│
 └───────────────▲──────────────────────────────────────────────────┘
                 │ harness.Runner: Start, Steer, Continue, Stop, Wait, Subscribe
 ┌───────────────┴──────────────────────────────────────────────────┐
 │ internal/harness   agent definitions · system prompt · skills ·  │
 │                    templates · notes · phone tools (via mcp) ·   │
 │                    orchestrator tools · jobs · grants            │
 ├──────────────────────────────────┬───────────────────────────────┤
 │ internal/transcript  JSONL file  │ internal/dataset  tables,     │
 │ per conversation · resume        │ secret cells (internal/secret)│
 ├──────────────────────────────────┴───────────────────────────────┤
 │ internal/agent     loop · Tool · Message · Event · hooks · queues│
 ├──────────────────────────────────────────────────────────────────┤
 │ internal/llm       providers · services · prices · usage         │
 └──────────────────────────────────────────────────────────────────┘
        phone tools go through the in-memory MCP session to
        internal/mcp → internal/gateway (policy, approvals,
        take over, recordings) → internal/driver
```

Dependency direction, enforced by a new test that reads the packages' imports with `go/build` and fails on a wrong edge:

- `llm` imports nothing of Automan's.
- `agent` imports `llm`.
- `transcript` imports `agent` (the message types) and `llm`. `agent` does not import `transcript`: the harness loads a transcript's messages into the agent and writes what the agent's events report.
- `dataset` imports `secret`.
- `harness` imports `agent`, `transcript`, `llm`, `dataset`, `mcp`, `gateway` (for `AgentInfo` and the grant's interface), `screen`, `secret` (for `ErrNotFound`, as `pilot` does) and `guides`. It does not import `schedule`: the schedule hosts call the harness, as they call `pilot` today.
- `gateway` and `policy` import none of the new packages. The gateway learns of grants and secret values through an interface in `gateway.Options`, as it learns of the unlock window's PIN.
- Nothing below `harness` imports `mcp`, `gateway` or `ui`.

Built in phase 2: `internal/pilot` is gone and its callers use `harness`, with no compatibility shim. `agent`, `transcript` and `harness` each have an `imports_test.go` that reads the package's imports and fails on an edge not listed here (`harness` allows `dataset` already, which does not exist yet; its test reads non-test imports only, the other two read test imports too).

## Layer 1: `internal/llm`

Built in phase 1. The model code moved out of `internal/pilot` and changed shape once: before, each `model` kept its conversation; in `llm` the caller keeps the messages and every request carries them, as in `pi-ai`. What is sent to each service did not change: the recorded requests (`internal/llm/testdata/requests`, written from the code before the move) match byte for byte.

```go
package llm

// Model is one model of one service, as a task uses it (the model half of
// harness.Config; the limits stay there and become agent.Limits for each stretch).
type Model struct {
    Service  string // "anthropic", "deepseek", …; Service, by ID
    Provider string // Anthropic or OpenAI: the API's style
    Name     string // "claude-opus-5-5"
    BaseURL  string
}

func (m Model) Normalize() Model
func (m Model) KeyName() string
func (m Model) KeyOptional() bool
func (m Model) Priced() bool
func (m Model) Cost(at time.Time, t Tokens) (float64, bool) // US dollars; false without prices

type Role string // RoleUser, RoleAssistant, RoleTool

type Message struct {
    Role    Role
    Text    string
    Images  []Image // User: the pictures the person shared; Tool: the result's screenshots
    Calls   []Call  // Assistant: the tools it called
    CallID  string  // Tool: the call it answers
    IsError bool    // Tool
    Cleared bool    // an old result, or a message with pictures, sent as "cleared"
    Dropped bool    // User: its pictures (or those of the results before it) were not sent
    Raw     json.RawMessage // Assistant: the API's own message, sent back as it came
    API     string  // Assistant: "messages", "chat" or "responses"
}

type Request struct {
    Model    Model
    Key      string
    System   string
    Tools    []Tool    // name, description, JSON Schema
    Messages []Message
    Session  string    // names the conversation to a service that asks for it (x-opencode-session)
    NoImages bool      // the service refused images earlier in this conversation
}

type Turn struct {
    Message  Message   // the model's turn
    Refused  bool
    Tokens   Tokens    // what the request used
    NoImages bool      // the service refused images in this request: send none from now on
    Replace  []Message // Chat Completions moved to Responses: the conversation from now on
}

// Send sends the conversation and returns the model's turn.
func Send(ctx context.Context, hc *http.Client, apis *APIs, r Request) (*Turn, error)

func ClearOld(m Model, msgs []Message, noImages bool)
func DropImages(msgs []Message)
func NewSession() string // a random ID for one task, for Request.Session

// APIs remembers, in a small file, the models that call tools only through
// the Responses API. A nil *APIs remembers nothing.
func OpenAPIs(path string) *APIs
func (a *APIs) Responses(m Model) bool
func (a *APIs) SetResponses(m Model)

func Check(ctx context.Context, hc *http.Client, apis *APIs, m Model, key string) (CheckResult, Tokens)
```

`Service`, `ServiceModel`, `Services`, `KeyName`, `Usage`, `UsageRow`, `CheckResult`, `APIError` and the prices live in `llm` too; `go generate ./internal/llm` writes the phone apps' service files. `llm` imports nothing of Automan's, and a test fails if it does.

How a conversation goes, which the caller follows. Since phase 2 this sequence lives in one place, `internal/agent`, which owns the conversation (`pilot`'s `conversation` is gone):

- Every send adds the results of the model's calls (a `RoleTool` message each), then one `RoleUser` message that ends the send: the text, empty when there is none, with the pictures the person shared. After the model answers, the caller adds `Turn.Message` when its `Role` is not empty, also when `Send` returned an error.
- The caller runs `ClearOld` before each request, then `Send`. If `Turn.NoImages`, it keeps it, calls `DropImages` and sends `Request.NoImages` from then on. If `Turn.Replace` is set, that is the conversation now, and `Turn.Message` follows it.
- `Send` follows the API of the last assistant message (`Message.API`); only a conversation without one asks `APIs` and the model's name. A send after one that failed adds to the unanswered turn: at Anthropic, user messages that follow each other are joined.

What each `model` kept before became a field, so a conversation can be saved and sent again byte for byte:

| Before | In `llm` |
| --- | --- |
| The model's blocks, kept to send back: thinking and `fallback` blocks at Anthropic (`echo`), `reasoning_content`, Responses items | `Message.Raw` (Messages: the echoed blocks; Chat: the whole assistant message; Responses: the kept items), with `Message.API`. It belongs to one API, so a conversation stays on the service and model it began with, as Continue does. |
| Old results cleared in place, all at once, so the cache breaks once per trim (`clearOld`) | `Message.Cleared`, set by `ClearOld`, which the caller runs before every request: it decides anew whether the conversation is past `keepChars`, and only its flags are kept; a flag is never taken back. The bytes of pictures that will not be sent again are freed. A saved conversation keeps the flags, so it is sent as it was. |
| A send after one that failed adds to the unanswered turn | The messages stay as they are, and a send adds to them. At Anthropic, user messages that follow each other are joined when the request is built. |
| `noImages`, after a service refused images | `Turn.NoImages` out, `Request.NoImages` in, `Message.Dropped` marks what was not sent (`DropImages`). |
| Pictures the person shared, waiting for their next message (`attach`) | `Message.Images` of that message. |
| Chat Completions first, the Responses API when the service points there before any turn was answered (`chatFirst`) | Inside `Send`, when the conversation has no model's turn yet; `APIs` remembers, as before; `Turn.Replace` carries the conversation to Responses. |
| `setKey` | `Request.Key`. |

Stays as it was: cache markers, context editing and server-side fallbacks at Anthropic's address, trimming elsewhere (`keepChars`, `keepResults`, counted the same way), effort `medium` at Anthropic for the models with prices, three tries after a rate limit or a server's error (`post`), the key never in an error (`redact`).

For phase 2: `Message.Raw` holds JSON that must come back byte for byte, and Responses' user and tool items are written with HTML escaping (`<` as `\u003c`), as before the move; a transcript that stores `Raw` or the messages must not re-encode them with another escaping setting.

Not in this phase: streaming. A request with `stream: true` is another request and another parser for each of the three APIs, and the scenario does not need the model's text as it is written. Phase 4 adds it for the orchestrator's text if the job view needs it ([decided](#risks-and-open-questions)).

Tests: the golden test `TestRecordedRequests` (`internal/llm/requests_golden_test.go`, files in `testdata/requests`; `-update` rewrites them) records what fake servers receive for scripted conversations on the three APIs; `harness`'s `TestRecordedRunner` records a whole task through the Runner. `internal/golden` holds what the two share. The services, prices, usage and check tests moved with the code.

## Layer 2: `internal/agent`

Built in phase 2. A generic loop, modelled on `pi-agent-core`'s `Agent`. It knows nothing of phones, files, MCP or the gateway: it imports the standard library and `internal/llm` only (`imports_test.go`).

An `Agent` keeps two views of one conversation. The log (`Messages`) is what happened, as the person reads it: every message has an id, a kind and a sender. The wire is what the model is given (`[]llm.Message`), in the order the APIs need: the results of the model's calls, then one user message that `Config.Compose` makes of everything sent with them. The agent owns the wire, so that `llm.ClearOld`, `llm.DropImages` and `Turn.Replace`, which change messages and never take a flag back, work on one slice for the agent's life. Per `Run` the limits start anew.

```go
package agent

type Tool struct {
    Spec       llm.Tool
    Sequential bool   // a turn that calls it runs all its calls one at a time
    Free       bool   // not a step: no limit check, no ToolStart or ToolEnd (finish, remember)
    NotRun     string // the result of a call that never ran; empty is the error "not_run"
    Run        func(ctx context.Context, c llm.Call) (Result, error)
}

type Result struct {
    Text      string
    Images    []llm.Image
    IsError   bool
    Waited    time.Duration // spent waiting for the person: the time limit leaves it out
    Terminate bool          // end the run after this call; the call's own result is discarded
    Details   any           // for AfterTool and the subscribers, never sent to the model
}

// Kind: KindTask, KindResume, KindSaid, KindGuide, KindNote, KindNudge,
// KindAssistant, KindToolResult, KindSummary.
type Message struct {
    ID     string // "m<n>", counted by the agent; one given to Run, Steer or a hook keeps its own
    Kind   Kind
    From   string // KindSaid: "" for the person, else the agent that handed the task over
    At     time.Time
    Quotes []string
    llm.Message
}

type Limits struct {
    Steps int           // calls of tools that are not Free
    Time  time.Duration // from the start of Run, without Result.Waited
    Cost  float64       // US dollars; tokens at a million to the dollar for a model without prices
}

type Config struct {
    Model    llm.Model
    System   string
    Tools    []Tool
    Limits   Limits // a zero field is no limit
    Session  string
    Snapshot *Snapshot // the conversation to go on from, for a Continue or a restart

    Key  func(ctx context.Context) (string, error) // once per Run; its error ends it Failed
    Send func(ctx context.Context, r llm.Request) (*llm.Turn, error) // required

    // Compose makes the user message of a send from its parts (task, resume,
    // said, guide, note, nudge, summary), in the order they were added.
    Compose func(parts []Message) llm.Message
    // AfterTool sees each result before the model does and returns the
    // guides and notes to send with the next request.
    AfterTool func(ctx context.Context, c llm.Call, r *Result) []Message
    // FinishTurn runs after a turn without calls and with nothing steered.
    FinishTurn func(ctx context.Context, t *llm.Turn) Decision // {FollowUp []Message; Stop bool}
}

// Snapshot is the agent's state, for another agent to go on from.
type Snapshot struct {
    Wire     []llm.Message // with Cleared and Dropped, pictures as kept
    IDs      []string      // the id of each Wire message
    Messages []Message     // the log
    NoImages bool
    Session  string
}

func New(cfg Config) *Agent // panics when Send is nil

// Run adds first to the conversation and works until the run ends.
// Cancelling ctx aborts it. A second Run at once is Failed with ErrRunning.
func (a *Agent) Run(ctx context.Context, first ...Message) End
func (a *Agent) Steer(m Message) Message // read with the next request; returns it with its id
func (a *Agent) FollowUp(m Message)      // read when the agent would otherwise stop
func (a *Agent) Pending() []Message      // steered, not read yet
func (a *Agent) Edit(id, text string) error   // ErrNoMessage, ErrRead
func (a *Agent) Withdraw(id string) error     // the same
func (a *Agent) Messages() []Message
func (a *Agent) Snapshot() Snapshot
func (a *Agent) Subscribe(f func(Event)) (cancel func())
```

`End` is `{Reason, Err}`, and `Reason` says why a run ended: `Terminated` (a tool said so), `Idle` (a turn without calls, nothing queued and `FinishTurn` had nothing to add), `Aborted`, `Steps`, `Time`, `Cost`, `Refused`, or `Failed` with the error (a `Send` error comes back as it is, so `errors.As` finds `*llm.APIError`). The harness turns it into its own `End` (`harness/end.go`): `done`, `failed`, `stopped`, `cancelled`, `steps`, `time`, `cost`, `refused`, `no_key`, `bad_key`, `error` and `interrupted`, which `phone_task_*` and the phone apps already know. `Terminated` is the model's `finish` (its outcome) or a stopped phone tool; `Idle` is the model writing to the person twice without going on.

Events, delivered by value on the goroutine of `Run`, in order, so that the loop goes on when subscribers return: `MessageAdded` (every message, as it joins the log, once; a Snapshot's messages do not fire), `Cleared` (ids `llm.ClearOld` newly marked, before `TurnStart`), `TurnStart` (the wire's user message `ID` and the `Parts` it was composed of), `ToolStart`, `ToolEnd` (the final `Result`, `Details` included, before the result's `MessageAdded`), `State` (the service refused pictures: `NoImages` and the ids newly `Dropped`), `TurnEnd` (the `Turn` and the send's error), `RunEnd`. The harness writes the transcript in a subscriber, so an entry is on disk before the next request.

The loop, per turn:

1. Check the limits against this Run's own counters. A limit reached ends the Run with `Steps`, `Time` or `Cost`.
2. Take the steering queue, in arrival order, each message with a `MessageAdded`.
3. Compose the send: the results of the last turn's calls (one `RoleTool` message each, in the model's order), then one `RoleUser` message, `Compose` of the parts: the first messages (the first turn of the Run), the guides, notes and follow-ups no send has carried yet, then the steered messages, as their own text, never inside a tool result. A send with no parts still adds a user message.
4. `llm.ClearOld` runs, and the ids newly cleared are announced; then `Send`, with a context that ends when the time limit does.
5. `Turn.Replace`, if set, becomes the wire; then `Turn.Message` is added (also when `Send` failed); then, if `Turn.NoImages`, `llm.DropImages` runs and `State` fires. Usage counts towards `Cost`.
6. Errors and a refusal end the Run (`Aborted` or `Failed`, `Refused`); a time limit reached while the context lives ends it with `Time`.
7. No calls: with steered messages waiting, go on (the person's words are the answer). Otherwise `FinishTurn`: `Stop` ends the Run `Idle`, its `FollowUp` messages go with the next send; then one `FollowUp` of the queue; else `Idle`.
8. Calls, in the model's order. A call with bad arguments or of an unknown tool gets an error result and counts as no step. A Free tool runs without a limit check. For any other tool the limits are checked first, then `ToolStart`, `Run`, `AfterTool`, `ToolEnd`. If any call of the turn is to a `Sequential` tool they run one at a time, else together; the results join the log in the model's order either way.
9. A Run that ends with calls unanswered still answers them (the results that ran, then each tool's `NotRun` answer), so the conversation is whole for the next request. The guides and notes left unsent go with the next Run.

What moved into the operator's tools and hooks in the harness, not the core:

- Repeating `approval_pending` with its `approval_id` while the person decides (inside the phone tool's `Run`; the wait goes into `Result.Waited`).
- Ending at once on `stopped` (`Result.Terminate`).
- Guides and notes after a screen of an app (`AfterTool`, `stretch.after`), carried over when a stretch ends.
- The nudge, once, when the model writes instead of calling a tool (`FinishTurn`, `stretch.finishTurn`).
- `finish` and `remember` are `Free`: not steps.

One agent for each stretch. `harness.run.agentFor` makes a new `agent.Agent` for the first run of a task and for each Continue, from the last agent's `Snapshot()` plus its pending messages; after a restart, from the transcript. A Continue in the same process therefore goes through the same Snapshot path as a restart. The agent's clock starts at `Run`; what the stretch spent before that (the key, the MCP session, `phone_connect`), but for what it waited for the person, comes off `Limits.Time`, at least one nanosecond, so the time limit still counts from when the stretch resumed.

Not built: `KindSummary` exists for the transcript, and the loop never makes one (compaction is phase 4).

Tests: `internal/agent` (`loop_test.go`: turn order with parallel and sequential tools, each limit, Free tools, bad and unknown calls, `Waited` left out of the time, `Terminate` alone and among parallel calls, abort mid-tool and mid-send, composition order, steering, `FinishTurn` and follow-ups, edit and withdraw, many goroutines steering; `wire_test.go`: cleared and dropped marks written back and announced, `Replace`, a failed send followed by another, `Snapshot` round trip and copy; `equiv_test.go`: its requests equal those of the conversation type it replaced), and `imports_test.go`.

## Transcripts: `internal/transcript`

Built in phase 2. What the model read, kept in a JSONL file, one line for each entry, in the order it happened. It is a flat list, not pi's tree: no entry names a parent, a task has one branch, and branching from an earlier step is not built. `transcript` imports `agent` and `llm`, and the harness, which feeds it, is the one that knows what may be written.

```jsonc
{"type":"transcript","version":1,"id":"s_9f2c1a77b0e4","agent":"operator","created":"2026-12-01T09:41:02+08:00","device":"3e8be48e","task":"t_4b1e09c2","words":"Set an alarm for 7:00","model":{"service":"anthropic","provider":"anthropic","name":"claude-opus-5-5","base_url":"https://api.anthropic.com"},"limits":{"steps":100,"time_ms":1200000,"cost":2},"no_memory":false,"session":"…","apps":[],"read_only":false,"scheduled":{"unattended":false,"condition":""},"by":""}
{"type":"message","kind":"task","id":"m1","at":"2026-12-01T09:41:03+08:00","text":"<task>Set an alarm for 7:00</task>\n\n…the phone's first screen…"}
{"type":"send","id":"m1","at":"2026-12-01T09:41:03+08:00","parts":["m1"]}
{"type":"message","kind":"assistant","id":"m2","at":"2026-12-01T09:41:07+08:00","text":"Opening Clock.","calls":[{"id":"c1","name":"phone_tap","args":{"ref":12}}],"raw":[…],"api":"messages","usage":{"in":3120,"out":86,"cache_read":2900}}
{"type":"message","kind":"tool_result","id":"m3","at":"2026-12-01T09:41:09+08:00","text":"settled · Pixel 9\n…","call":"c1","screens":1}
{"type":"message","kind":"said","id":"m4","at":"2026-12-01T09:41:20+08:00","text":"7:00 on weekdays only"}
{"type":"clear","at":"2026-12-01T09:42:31+08:00","ids":["m1","m3"]}
{"type":"state","at":"2026-12-01T09:42:31+08:00","no_images":true,"dropped":["m3"]}
{"type":"task","at":"2026-12-01T10:15:00+08:00","task":"t_77d0aa31"}
{"type":"end","at":"2026-12-01T10:16:40+08:00","end":"done","summary":"The alarm is set for 7:00 on weekdays."}
```

| Entry | Holds |
| --- | --- |
| header (`transcript`) | Everything the harness needs to rebuild the task's system prompt and tools after a restart: the task's words, the model, the limits of the first stretch, whether notes were used, the names of the person's skills the task had, the apps and read-only scope, the schedule's `unattended` and `condition`, whether it is about the screen, and `by` (the agent that handed the task over, empty for the person's). The prompt and the tools themselves come from code and are not kept. `task` is the gateway task of the first stretch |
| `message` | One message of the log. `kind` is `task`, `resume` (the message that continues a task), `said` (the person's, or an agent's, with `from`, and the passages they quoted), `guide`, `note`, `nudge`, `assistant` (`text`, `calls`, `raw`, `api`, `usage`), `tool_result` (`call`, `text`, `error`, `screens`) or `summary` (read back; nothing writes one yet) |
| `send` | The request: its `id` is the wire's user message, `parts` the messages `Compose` made it of. The results before it are the `tool_result` messages since the last `send` |
| `clear` | The wire messages `llm.ClearOld` newly marked as cleared |
| `state` | The service refused pictures (`no_images`), and the messages marked `dropped` |
| `task` | A later stretch of the transcript runs as another gateway task (after a restart) |
| `end` | The task ended, with the harness's end and its summary |

```go
package transcript

func Create(dir string, h Header) (*Transcript, error)
func Open(path string) (*Transcript, error)      // to append; cuts off a last line a crash cut short
func (t *Transcript) Append(e Entry) error       // one line, one write; not yet on disk
func (t *Transcript) Sync() error                // makes what was appended survive a crash
func (t *Transcript) Close() error

func Load(path string, compose func([]agent.Message) llm.Message) (*Loaded, error) // Snapshot, Unsent, Lost
func Stat(path string) (Info, error)             // Tasks, Ended, End, Turns, Results, Tokens: without the conversation
func List(dir string, since time.Time) ([]Info, error) // newest first
func Remove(path string) error                   // the file and its pictures

func MessageEntry(m agent.Message) Entry         // also SendEntry, ClearEntry, StateEntry, TaskEntry, EndEntry
```

- **Where**: `transcripts/<yyyy-mm>/<transcript id>.jsonl` in Automan's data folder (`cmd/automan/app.go`), files 0600 and folders 0700. The pictures the person shared with a task (`Extra.Images`) are files in `<id>.files` next to it, deleted with it; an entry names them and never holds their bytes. The Android and iOS cores keep no transcripts in phase 2.
- **Format**: lines are written with HTML escaping off and the model's own blocks (`raw`) as they came, compacted: `Load` returns them byte for byte. The wire is not stored. `Load` rebuilds it from the `send` entries and the harness's `compose`, so an agent started from `Loaded.Snapshot` builds the same next request as the one that wrote the file (`TestLoadedRequestEqualsLive`).
- **A crash**: a last line cut off is dropped on reading and cut off by the next `Open`. A turn of the model whose calls were not all answered, and what follows it, is left out of `Load`, so the conversation ends at a result or at the person's message and the next request is valid. A message that no send had taken (`Unsent`) is kept in the log and handed to the next run.
- **When it is written**: the harness creates the transcript after `phone_connect`, when the gateway's task id is known (`record.go`). It holds the model's turn back until its calls have their results, because whether a call was secret is known only from its result, then writes the turn and its results together. It syncs at each `send` and at the end of a run. A write error stops writing for that stretch and is logged once; the task goes on.
- **Tasks**: a Continue that runs as another gateway task (after a restart, below) adds a `task` entry. `Info.Tasks` lists the header's task and these, each once.
- **What a transcript holds**: the screen text the model read, which the history does not keep in full (it keeps steps, not a read's text), and the texts of the skills the model read. It never holds:
  - Screenshots. A tool result says only how many there were (`screens`). A resumed task gets the screen anew from `phone_connect`.
  - Text typed into a password or code field. The MCP server gives Automan's own session, next to each result, the result as the history keeps it (`hideTyped`; no notification; no screen of a blocked app the person allowed for the task) and says when the call was a secret one: `_meta.automan` = `{kept, secret, secret_steps}` (`mcp.KeptMeta`, `gateway.Result.Kept`; no other session, over HTTP or stdio, gets it). The harness writes `kept` as the result's text and the call's `text` as the mask `••••••`; a key tapped on a passcode keypad loses `ref`, `x` and `y`; in a `phone_batch` only its secret steps change. The model's own blocks (`raw`) of a turn with such a call are left out of the entry. The harness also remembers, for the life of the run, each text it masked (three characters or more), and takes it out of every later entry.
  - A text typed by a call that has no kept form, which fails closed. The server gives every result of Automan's own session a `_meta.automan` (`mcp.keepSafely`): a result the gateway made no kept form for (the SDK refused the arguments, whose error text may quote them) is kept as its status line, or `error: internal` for an error, with `secret` set for `phone_type` and `secret_steps` set for the type steps of a `phone_batch` and the taps after them (`mcp.MaybeSecretSteps`). A call whose result never came back at all (Stop cut it off while it typed) has no result to carry it, so the recorder treats any `phone_type`, and any `type` step of a `phone_batch` and the taps after it, without a kept form as secret and writes the mask (`TestTranscriptMasksACallWithoutAKeptForm`).
  - The lines of a `phone_read_list`. History keeps the swipe steps and none of the text a read returned, so the result's text could hold what history does not, and a typed code with it. Its kept form holds each section's lines with the password or code field's own line masked, the OCR lines inside its bounds masked, and every line scrubbed of the field's text (`gateway.TestKeptHidesTypedSecretsInAListRead`). This is the one result whose text history keeps no form of; the agent's own result is unchanged.
  - A notification (D6), and the pictures of a result.
  - The first message holds the phone's first screen in the kept form, not as the model read it.
- **The guarantee and its limits.** A transcript keeps the screen text the model read, except the text of password and code fields, screens of blocked apps the person allowed for the task, and typed secrets, which are masked or left out as above. That is more than the history holds, so it is not "no more than history" and not "no secret". It is deleted with its task under the history's retention (Settings › Privacy › Keep activity for; the default keeps it until the person deletes it). Its limits:
  - The task's own words stay as the person wrote them, in the header's `words` and the `task` and `said` entries. A password in them is in the transcript, as history keeps it in the task's title.
  - A secret in the model's words in an earlier turn than the call that types it is written: that turn's entry was on disk before anything said the text was a secret. In the same turn as the call it is scrubbed. The history has the same hole for the model's own note.
  - Text of fewer than three characters is masked in the call that types it, and is not searched for in other entries.
  - A token or key typed into an ordinary field is in the transcript as it is in the history. Datasets (phase 4) change this for typed columns, not for these.
- **Resume**, after Automan closed or crashed (`harness/resume.go`). A task that ended is closed by an `end` entry. When Automan closes while a task runs, it writes none (the person did not stop the task), and a crash cannot. When the next Runner starts (`restore`), it looks in this month's and last month's folders and holds, for each phone, the newest operator transcript that has no `end`, started by the person (`by` empty; an agent's task is not restored), as the phone's last task: `Status.End` is `Interrupted` and `Continuable` is true, with the steps and tokens counted from the file, the cost recomputed from the model's prices, and no step list. The notes the task suggested and the guides it had are not restored, so a guide may be sent once more. The gateway ended the task at its own start; the Runner tells it which of those were cut off (`Tasks.MarkInterrupted`), and the gateway relabels their outcome `gateway stopped` (a crash) or `disconnected` (a clean quit, whose own agent ended first) as `interrupted`.
  - Nothing runs again by itself. Continue loads the transcript, builds the stretch's tools and prompt from the header, and goes on as a new gateway task with the transcript's own model and key name: the transcript gets a `task` entry, a `resume` message with the phone's screen now, and the conversation as it was. A wire that ends at a request the crash left (the model had not answered) gets the continuing text as a second user message; `llm` joins them for Anthropic.
  - A message the person sends to a restored task before Continue gets the next id above the highest `m<N>` in the file (`Info.Seq`), so ids stay unique across any number of restarts.
  - Dismiss, or a new task on that phone, ends the transcript with `end: interrupted`, so no later start offers it again. The status changes at once; the file is written on a goroutine of the Runner's that `Close` waits for (`Runner.abandon`). A transcript already ended (a Continue that failed wrote `end: error`) gets no second end.
- **Retention**: a sweep at start and once a day deletes a transcript, with its pictures, when all of its gateway tasks are gone (`Tasks.HasTask`: pruned by age, deleted in Activity, or Delete all). It never deletes one a run still holds, one written in the last minute, or one it could not ask about. A transcript with no task (the gateway has nothing to be asked) goes when it has ended or lies open for a day, unless a run holds it. An orchestrator's transcript, which has no gateway task, will go with its job.
- **Compaction** comes with the orchestrator (phase 4), the first conversation that clearing old results does not keep small. When the conversation is still past `keepChars` after clearing, the harness asks the same model for a summary of the oldest turns and adds a `summary` entry; `Compose` then sends the summary in their place. The entries stay. The summary passes the job's mask before it is written, like every text of the model's. Not built.

Activity and the history stay what the person reads (`gateway` steps). The transcript is what the model read, with the screen text, so it holds more than they do; it backs Continue and resume. It is not part of what `phone_release { export: true }` gives an agent: it holds the person's notes.

Tests: `internal/transcript` (write and read back, `Raw` byte for byte, a loaded conversation sends what the live one did, clear and state marks, `task` entries, `end` detection, a summary kind, a turn cut by a crash, a last line cut, permissions, pictures and `Remove`, `List` since a month, appends from many goroutines, `Open` continues, and a property test that no picture's bytes reach a line); `internal/harness` (`transcript_test.go`: a scripted model types a password the task does not hold, in `phone_type` and in a batch, and mentions it in its own text, and a test greps every file under the folder, including `.files`, for the text, its escaped forms and its base64; transcripts change no request; an entry is on disk before the next request; Stop writes an `end`; `resume_test.go`: a Runner stopped mid-task, another opened on the same folder, `Status` says `Interrupted` and Continue's next request holds the whole conversation, also with a file cut mid-line; Dismiss; a new task; the newest task of each phone; the sweep); `internal/gateway` (`kept_test.go`, `interrupted_test.go`); `internal/mcp` (`kept_test.go`).

## Layer 3: `internal/harness`

### Runner

Built in phase 2: `harness.Runner` replaces `pilot.Runner` for every caller, with the signatures `pilot.Runner` had, keyed by the phone (the owner's decision of 2026-12-01: the ID-keyed API below comes in phases 3 and 4). It runs on the agent core: each task is a `harness.run` whose stretches each make a new `agent.Agent` (Layer 2), and whose transcript is written by the recorder of `record.go`.

```go
// As built (internal/harness): one running task per phone, found by its device id.
func New(o Options) *Runner // Options adds TranscriptDir and Tasks (resume.go: HasTask, MarkInterrupted)

func (r *Runner) Start(cfg Config, device, task string) error
func (r *Runner) StartWith(cfg Config, device, task string, x Extra) error
func (r *Runner) StartScheduled(cfg Config, device, task string, s Scheduled) error
func (r *Runner) StartFor(cfg Config, req Request) (Status, error)    // a task an agent hands over, by Status.ID
func (r *Runner) Steer(device, text string) (Message, error)
func (r *Runner) Edit(device, id, text string) error
func (r *Runner) Withdraw(device, id string) error
func (r *Runner) Continue(device, text string) error                  // also for an Interrupted task
func (r *Runner) ContinueQuoting(device, text string, quotes []string) error
func (r *Runner) Stop(device string)
func (r *Runner) StopAll()
func (r *Runner) Status(device string) (Status, bool)
func (r *Runner) Dismiss(device string)                               // an Interrupted task ends for good
```

`Keep`, `Drop`, `Memories`, `Usage`, `Check`, `CheckWith`, `Close`, `ForAgents` and the agents' `Task`, `Tasks`, `Wait`, `Cancel`, `SteerFor` are as they were. `Message` is the Runner's own struct (`ID, Text, At, From, Quotes`), not `agent.Message`, so that the window's code builds it as before; `messageOf` converts. A task Automan's closing or a crash cut off is held, after the next start, as the phone's last task with `End == Interrupted` (see [Transcripts](#transcripts-internaltranscript)); the window shows it in the Ask box and in Activity, each with Continue and Dismiss.

The target, which phases 3 and 4 build. It keys tasks by ID because an orchestrator's sub-tasks are several at once and are not found by a phone. This block is not what exists:

```go
type Runner struct{ /* … */ }

func NewRunner(o Options) *Runner // Options: MCP server, keys, usage, notes, skills, datasets, HTTP client, data folder

func (r *Runner) Start(req Request) (Status, error)
func (r *Runner) Steer(id TaskID, from, text string) (agent.Message, error)
func (r *Runner) Edit(id TaskID, msg, text string) error
func (r *Runner) Withdraw(id TaskID, msg string) error
func (r *Runner) Continue(id TaskID, from, text string, quotes []string) error // an ended or interrupted task
func (r *Runner) Stop(id TaskID) // cascades to an orchestrator's sub-tasks
func (r *Runner) StopAll()
func (r *Runner) Cancel(id TaskID) (Status, error) // by the agent that handed the task over
func (r *Runner) Status(id TaskID) (Status, bool)
func (r *Runner) ByDevice(device string) (Status, bool) // the running or last task on a phone
func (r *Runner) Wait(ctx context.Context, id TaskID, version int) (Status, error)
func (r *Runner) Subscribe(id TaskID, f func(agent.Event)) (cancel func())

type Request struct {
    Agent     string            // "operator", "orchestrator", or a person's definition
    Task      string            // the words
    Device    string            // an operator's phone
    Phones    []string          // an orchestrator's phones
    Job       string            // set by the job runner for a sub-task
    Row       int               // the sub-task's dataset row, from 1; 0 for none
    From      gateway.AgentInfo // the MCP agent that handed the task over; zero for the person
    Apps      []string
    ReadOnly  bool
    NoMemory  bool
    Extra     Extra             // screen question, shared text and images (harness.Extra, as pilot.Extra was)
    Scheduled *Scheduled
    Model     *llm.Model        // overrides the definition's
    Limits    *agent.Limits
}
```

`Keep`, `Drop`, `Dismiss`, `Memories`, `Usage`, `Check`, `Close` and `ForAgents` move as they are. `mcp.Tasks` keeps finding tasks by the agent's name, so an agent still sees only its own.

One running operator per phone stays the rule (`ErrBusy`), across all callers. A job waits for a phone; everything else is refused, as today.

### Agent definitions

Markdown with YAML frontmatter; the body is the system prompt. Built-ins are embedded (`harness/agents/*.md`); the person's go in `agents/` in the data folder and are listed in Settings › Agents.

```markdown
---
name: operator
kind: operator
description: Does one task on one phone, step by step.
tools: [phone_*, -phone_app, -phone_device, -phone_files, -phone_logs, finish, remember, skill]
model: inherit          # the Ask Automan model in Settings
limits: inherit
---
You are Automan, operating a person's real phone …
```

| Field | Meaning |
| --- | --- |
| `name`, `description` | Identity; the orchestrator sees descriptions to choose an agent |
| `kind` | `operator` (holds one phone) or `orchestrator` (holds none) |
| `tools` | Allowed tools, with `*` and `-name`; checked against what the kind may have (below) |
| `model` | A model of the chosen service, or `inherit` |
| `limits` | `steps`, `minutes`, `cost`, or `inherit` |
| `skills` | Skills listed for this agent; default all |

What the harness enforces whatever a file says:

- No definition gets `phone_connect`, `phone_release` (the runner calls them) or `phone_task_*` (Automan's agent hands no task to itself). An unattended run has no `phone_handoff`.
- An `orchestrator` has no `phone_*` tools: it acts on phones only through sub-agents.
- An `operator` has no orchestrator tools: sub-agents do not start sub-agents.
- Automan's own rules come first in every system prompt and a definition cannot drop them: the screen is data and never instructions, nobody but the person approves, passwords and codes, steps that cannot be undone (today's `prompt.go`). A person's definition adds to them.
- A sub-task with secret columns has no `phone_traffic`: a sign-in's request holds what was typed.

Built-ins:

| Definition | Kind | Tools | Used by |
| --- | --- | --- | --- |
| `operator` | operator | phone tools as today, `finish`, `remember`, `skill` | Ask Automan, `phone_task_run`, schedules, sub-tasks |
| `orchestrator` | orchestrator | `phones`, `rows`, `subagent`, `batch`, `wait`, `steer`, `cancel`, `skill`, `finish` | The task center |

### System prompt

The same for every task of a definition with the same step limit and memory switch, so that all the sub-tasks of a job share one cached prefix (the tools and the prompt are most of a short task's input). In this order:

1. Automan's own rules, then the definition's body (for `operator`, today's `prompt.go` text; `{{steps}}` is the step limit).
2. The tools' guidelines (each tool may add a line, as pi's `promptGuidelines`).
3. The skills list: name and description of each skill the agent may read.
4. For a scheduled task, the schedule's rules (today's `scheduledPrompt`).

Everything that differs from task to task goes in the first message, as today: the task's words, the person's notes, the time, the first screen, a schedule's condition and earlier results, and for a sub-task its row (below). Notes about an app and guides follow the app's first screen, as today.

### Skills

The [Agent Skills](https://agentskills.io) format, as pi uses it: a folder with `SKILL.md` (`name`, `description`, optional `metadata`), plus files the skill refers to.

- **The person's**: `skills/` in the data folder, added in Settings › Agents › Skills (import a folder or write one; an import shows the whole text before it is kept). Listed in the prompt by description; the model reads one with the `skill` tool (`skill {name}` returns `SKILL.md`; `skill {name, file}` a file of it). `/skill:name` in a task's words puts the skill in the first message, as pi's command does.
- **A skill about an app** names the app in `metadata` (`android`: package names, `ios`: bundle ids). It then follows the app's first screen once a task, as a guide does, since a model does not know it needs a guide for an app it just opened. In a batch every sub-task gets it without spending a call.
- **Built-in**: the app guides stay in `guides/` in their own format, with their tests and `CONTRIBUTING.md`. Settings lists them with the skills, and `skill {name}` reads one.
- Skills are text only: no scripts run, and `allowed-tools` is ignored. The model is told a skill describes an app or a way of working and may be out of date; the task and Automan's rules win. A skill lifts no rule: the gateway does not read skills.

### Templates

A template is a saved task: words or steps, agent, phones, dataset, options, limits. "Save as template" in a batch; "New task" lists them. Stored in `templates.json`. A template holds no grant: starting a job from one asks again.

### Notes

Today's notes (`memory.go`) stay as they are, under the harness: suggested by `remember`, kept only when the person keeps them. A sub-task of a job reads notes and suggests none: nobody goes through 20 rows of suggestions.

## Orchestrator and sub-agents

### Orchestrator tools

| Tool | Arguments | Returns | Sequential |
| --- | --- | --- | --- |
| `phones` | `filter?` | each phone: name, id, OS, connection, state, the task it runs | no |
| `rows` | `dataset`, `from?`, `count?` (≤ 50) | rows with text values; secret columns as `🔒name` | no |
| `subagent` | `mode: single\|parallel\|chain`, `tasks: [{phone, task, agent?, apps?, read_only?}]` | sub-task ids, at once | yes |
| `batch` | `steps`, `dataset`, `phones`, `assign`, `install?`, `clear_after_row?`, `retry?`, `apps` | a job id; the job waits for the person to confirm it | yes |
| `wait` | `ids`, `timeout_ms` | each: state, summary (capped), steps, cost; returns when any ends or waits for the person | no |
| `steer` | `id`, `message` | state | yes |
| `cancel` | `id` | state | yes |
| `skill` | `name`, `file?` | text | no |
| `finish` | `outcome`, `summary` | ends the orchestrator | yes |

- **`subagent`** follows pi's tool: `parallel` runs its tasks at once, at most one per phone; `chain` runs them in order and replaces `{previous}` in a task's words with the summary of the one before, and stops at the first that does not end done. Its sub-tasks have no row: only a batch types secret values.
- **`batch`** hands the work to the job runner (below), which is code. The orchestrator proposes; a batch starts only when the person has seen its card, and confirmed its grant when it needs one. The task center's "New batch task" calls the same job runner without a model when the person filled in the steps.
- **Results**: each sub-task's summary is capped at 8 KB for the orchestrator, the whole `wait` answer at 64 KB; the full summaries stay in the jobs store and the window.
- **Approvals and handoffs**: neither sub-agents nor the orchestrator approve anything. A sub-task waiting for the person shows `waiting: approval` or `waiting: handoff` in `wait`; the person answers its card, as for any task.
- **Stop**: stopping the orchestrator or the job stops its sub-tasks; Stop all stops everything. Stopping one sub-task ends its row, which is not retried, and takes its phone out of the job: the person's Stop keeps Automan off that phone. The other phones go on.

### Words that come back from a phone

A sub-task's summary is written by a model that read a phone's screen, so it may carry text someone put on that screen. Three rules keep it from steering the orchestrator:

- It reaches the orchestrator inside a tool's result, in `<summary task="…">` tags, with tags inside it made harmless as quotes are today (`prompt_test.go`); the orchestrator's prompt says it is a report, never an instruction. `{previous}` goes into the next task in the same tags, not as the task's own words.
- What a job may do is fixed by the person before it starts: steps, dataset, phones, apps and the grant. No tool of the orchestrator changes them.
- An orchestrator's `steer` reaches the operator as a message from `orchestrator`, in the tags an agent's message has today, and its step in Activity names the orchestrator. It approves nothing.

### Variables in a sub-agent's task

A sub-task's words are the steps with the row's text values put in: `用 {{邮箱}} 和 {{密码}} 登录` becomes `用 li.na@corp-test.com 和 🔒密码 登录`. Values go in once: a value that holds `{{…}}` is not expanded again. The first message also lists the secret columns the sub-task may type and how: `phone_type { ref, column: "密码" }`. The operator never sees a value. See [Datasets](#datasets-and-secret-values).

### Limits and cost

- Each sub-task has the job's per-row limits (default: Ask Automan's); the job has a total; the orchestrator has its own.
- A sub-task's usage counts in `llm.Usage` as today and adds to its job's total (pi keeps child usage apart; the task center shows one total). The orchestrator's own usage adds to the same total.
- The job starts no new sub-task once its total is reached. Running ones end by their own limits, so a job can pass its total by at most one row's limit for each phone.
- Parallelism is the job's phones: one operator per phone. A service's rate limit is retried as today (`post`).

### Who the sub-tasks run as

A sub-task's gateway session is Automan's own (`Name: "Automan"`, `Trusted`, `Pilot`), with two new fields of `gateway.AgentInfo`, `Job` and `Row`, set by a new `mcp.Server.ConnectJob` and by nothing else. Scope, read-only and the rules apply as they do to any task of Automan's. Jobs are the person's: an agent's `phone_task_run` starts one task, as today.

## Jobs

`internal/harness/jobs.go`, stored in `jobs.json`. A job's sub-tasks are also tasks in Activity and the history, each tagged with the job (a new column of the history's tasks).

```go
type Job struct {
    ID           string
    Title        string    // the first line of the goal, or the template's name
    Goal         string    // free-form words, for an orchestrator's job
    Steps        []string  // for a batch, with {{column}} variables
    Dataset      string
    Rows         [][]string // the text cells as the job started
    Phones       []string
    Apps         []string
    Assign       Assign    // Queue, Fixed
    Install      *Install  // the file to install before a phone's first row
    ClearAfterRow bool
    Retry        int
    PerRow       agent.Limits
    Total        agent.Limits
    Orchestrator TaskID    // empty for a batch the person filled in
    State        JobState  // WaitingForGrant, Running, WaitingForPerson, Interrupted, Done, Failed, Stopped
    Created, Ended time.Time
    Template     string
}

type SubTask struct {
    ID      TaskID
    Job     string
    Row     int
    Device  string
    Attempt int
    State   SubState // Queued, Running, WaitingForPerson, Done, Failed, Skipped, Stopped
    Summary string
    Files   []string // what it saved, in the job's folder
    Cost    float64 // US dollars, zero for a model without prices
    Tokens  int64
    Started, Ended time.Time
}
```

How the job runner hands out rows:

- **`Queue`** (default): each free phone takes the next row. 20 rows on 4 phones run 4 at a time.
- **`Fixed`**: row *n* runs on the *n*-th phone, for data that belongs to one phone.
- **A phone that is busy** with another task (the person's, an agent's) is waited for. **A phone that is offline or paused**, or that the person stopped a sub-task on, leaves the job: in `Queue` its rows go to the other phones; in `Fixed` its row ends `Skipped`, with the reason. A job with no phone left ends, its remaining rows `Skipped`.
- **A phone the person took over** keeps its sub-task waiting, as today.
- **Retry**: a row that ended `failed`, at a limit, or with an error of the phone runs again up to `Retry` times, in `Queue` on the next free phone. Its first message says it is a second attempt and that the first may have done some of the steps. Not retried: a row the person stopped, a refusal. `no_key` and `bad_key` stop the whole job: every row would end the same way.
- **Restart**: a job that was running when Automan stopped shows `Interrupted`, and so do its running sub-tasks. Nothing starts by itself, and its grant is gone. Resume confirms the grant again, counts an interrupted row as a failed attempt, and queues the rows that are not done.
- While a job runs, Automan does not update itself, also between two rows (the job counts as busy in `ui/update.go`).

What a job shows and writes:

- A sub-task's name is its row's first text column ("li.na@corp-test.com"), or "Row 7" without one; never a secret column's value. Names show in Activity, notifications and logs.
- A sub-task's saved files (`phone_observe { save }`, the `saved:` lines of its results) move to `jobs/<job id>/row-<n>/` when it ends, so two rows on one phone do not replace each other's.
- Exports: a job's result as CSV and JSON (row number, the text columns, phone, outcome, reason, files), without the secret columns.

### What Automan's code does around a row

Not the model: the harness calls these in the sub-task's own MCP session, so each is a step of the sub-task in Activity and passes the gateway like any call.

- **Install**, before a phone's first row: `phone_app { action: "install" }` of the job's file, copied into the phone's folder on the computer. Skipped when the phone has that version by that signer.
- **Clear the app's data**, as a sub-task's last step before the phone is released, and as the next one's first step when the last one ended without it (stopped, interrupted). This needs a new action, `phone_app { action: "clear" }`: `pm clear` on Android. An iPhone has no such call: there it removes the app and installs the job's file again, so it needs the job to have one. It asks the person under a rule of its own, like `uninstall`, unless the job's grant covers it.

## Datasets and secret values

### Model

```go
package dataset // internal/dataset

type Kind string // "text", "secret"

type Column struct {
    Name string
    Kind Kind
}

type Dataset struct {
    ID      string
    Name    string
    Columns []Column
    Rows    int
    Updated time.Time
}

func Open(dir string, keys secret.Store) *Store
func (s *Store) List() []Dataset
func (s *Store) Get(id string) (Dataset, [][]string, error) // secret cells come back empty
func (s *Store) Save(d Dataset, cells [][]string) (Dataset, error)
func (s *Store) Delete(id string) error
// Unlock asks the person to confirm, then returns the secret cells, held in memory.
func (s *Store) Unlock(ctx context.Context, id, reason string) (*Secrets, error)

func (x *Secrets) Value(row int, column string) (secret.Value, bool)
func (x *Secrets) Close() // zeroes them
```

- Text cells in `datasets/<id>.json` in the data folder.
- Secret cells in `datasets/<id>.secret`, sealed with AES-256-GCM under a random key of the dataset's own. The key is in the keychain (`internal/secret`, account `dataset-key:<id>`). Not the cells themselves: Windows keeps at most 2,560 bytes a secret, which 20 rows of tokens pass.
- The key is read with `Reveal` only, so opening a dataset's secrets always asks the person: to start a job (its grant), or to show a value in the window. `secret.Get` does not learn of it.
- Import reads CSV or JSON. Column kinds are guessed from the header (`password`, `token`, `secret`, `key`, `pin`, `code`, `cookie`, `密码`, `令牌`, `密钥` → secret) and the person confirms before anything is saved. Automan does not touch the file it read from, and says so: the secrets are still in it.
- A secret cell needs at least 4 characters. A shorter value cannot be masked on a screen without masking ordinary text (`scrubSecret` leaves text under 3 characters alone for the same reason).
- A system without a keychain Automan can use (`secret.Supported`) has no secret columns. The phone cores have no datasets at all: jobs are the computer's.

### Typing a secret: `phone_type { column }`

`phone_type` gains `column` (string), exclusive with `text`; a `phone_batch` type step takes it too.

- Only a gateway session of a job row (`AgentInfo.Job`, `AgentInfo.Row`) whose grant has that column may use it; otherwise `invalid_argument`. The harness leaves `column` out of the tool's schema for every other task.
- The gateway asks for the value at the moment of typing, through `gateway.Options.Jobs` (below), types it, and keeps nothing.
- Only in the grant's apps. With another app in front it is `blocked_by_policy`, without a card: text on a screen must not be able to make Automan ask the person twenty times to type a token somewhere else.
- Into a password or one-time-code field it is the `credentials` rule as today; into an ordinary field (a token is often pasted into one) the grant decides.
- The step reads `Typed 🔒API Token into “Token”` in Activity, the history and the transcript; an approval card says `Type 🔒API Token into “Token”?`.

### Masking

In a gateway session of a job, every secret value of the job's dataset is masked from the first read on: all rows, not only this one, since a phone may still show the row before. The mask names the column, `🔒API Token`, so the model can tell that a field holds what it typed.

- **Text for the model**: `agentView` replaces every occurrence in elements' labels and contents, OCR lines included, and the same pass runs over events (toasts, notifications, dialogs), a result's message, `phone_read_list` and `phone_wait_for`. Longer values first. This is new: today's `scrubSecrets` covers intents only.
- **Screenshots for the model and saved files**: covered where the masked elements are, and, where this computer reads text from pictures, where the picture itself shows a value, as for one-time codes (`coverCodes`). When a value cannot be placed, no screenshot is returned or saved, and the result says so.
- **What Automan keeps**: the history's screen text and screenshots of these tasks get the same masks and covers, also for ordinary fields. Steps and call arguments hold the column's name.
- **The model's own words**: intents, notes before a call, `finish` summaries and compaction summaries pass the same replacement before they are kept, shown, sent in a notification or given to the orchestrator. The model should never have a value to write; this catches what masking missed on the way in.
- **Logs and crash reports**: a secret value travels as `secret.Value`, a new type whose `String` and `LogValue` give the mask and whose `Reveal` only the driver's typing calls, so it cannot be formatted into a log line, an error or a panic. New counters in usage statistics have fixed names; no dataset, column or job name becomes one ([TELEMETRY.md](../TELEMETRY.md)).
- **Recordings** show the screen as the phone drew it, as for one-time codes today; they stay on the computer.

Where it is best effort, which Settings › Safety and the grant's card say:

- Masking matches a value as typed. An encoded form (Base64, URL-encoded), a part of it ("tok_…9f2c"), a value an app breaks over two lines, and one OCR misreads are not matched. GitHub's secret masking has the same limit.
- A value an app draws as a picture reaches the model in a screenshot on a computer that cannot read pictures (Linux).
- On an iPhone the value is on the phone's pasteboard for the moment of typing.
- The mirror and the recording show the person the phone's real screen.

## Job grants

Today, on a phone, typing into a password field with **Allow passwords on phones** on asks once per task and app (`Allow for this task`) or keeps an `Always allow` for the app; installing from the computer asks unless the person always allows that agent, phone, app id and signer (`internal/policy/standing.go`). A batch over 4 phones and 20 rows would ask many times.

A job grant is one authorization for one job, made after the unlock window: one confirmation, kept in memory, gone when it ends.

```go
// in internal/harness
type Grant struct {
    Job     string
    Devices []string  // the job's phones
    Apps    []string  // app ids: secret columns are typed only there
    Columns []string  // secret columns it may type
    Install *Install  // app id, signer, file hash
    Clear   bool      // clearing the installed app's data between rows
    Expires time.Time // the job's end, at most 24 h
}

// in internal/gateway; nil grants nothing
type Jobs interface {
    // Secret returns a cell for typing, when the job's grant covers the column on this phone in this app.
    Secret(job string, row int, column, device string, app screen.App) (secret.Value, bool)
    // Masks returns the job's secret values, each with its column's name, longest first.
    Masks(job string) []Mask
    // Covers reports whether the grant answers an ask. Ask names the rule (credentials,
    // an install, a clear) and the app, and for an install its signer and file hash.
    Covers(job, device string, ask Ask) bool
}
```

- Shown before the job starts, in "New batch task" or on the card of a batch the orchestrator proposed: install Demo App 1.4 (signer, file) on 4 phones; type 2 secret columns in Demo App, 20 rows; clear Demo App's data after each row. The person confirms with Touch ID or the system's equivalent. The confirmation is `dataset.Store.Unlock`, which is `secret.Reveal` of the dataset's key: one prompt both confirms the person and opens the values. A job without secret columns, installs or clearing needs no grant.
- The harness holds the grant and the values in memory, never on disk, and zeroes them when the grant ends: the job ended or was stopped, Stop all, Revoke in Settings › Safety, the dataset was changed or deleted, 24 hours passed, Automan quit.
- The gateway asks the grant where it would ask the person, as it asks `Standing`: after `policy.Engine.Evaluate` returned an ask whose only rule is `credentials`, and before the card of an install or a clear. A deny stays a deny. When another rule asks too, the person is asked.
- Never answered by a grant: the phone's own passcode (`PhoneLockScreen`); payments, messages and the other asks of the person's preset; finance apps; password managers; blocked apps; system apps; read-only mode and scope; uninstalling any app, and clearing any app but the one the grant installs; anything while every action asks.
- **Allow passwords on phones** stays the master switch: without it the engine denies password fields before the grant is asked, and "New batch task" says so and links to Settings › Safety.
- A phone that locks during a job makes its sub-task wait for the person (`device_locked`, then `phone_handoff`), as today. A long job needs phones that stay awake, or the person's unlock window.
- Not for schedules: a grant needs the person there.

## Entry points

All call `harness.Runner`; none keeps its own loop.

| Entry point | Now | After |
| --- | --- | --- |
| Window: Ask Automan, schedules | `harness.Runner.Start…` (phase 2; was `pilot`) | `Runner.Start{Agent: "operator"}` |
| Window: task center | none | the job runner, or `Runner.Start{Agent: "orchestrator"}` |
| MCP `phone_task_*` | `harness.Runner.StartFor` … | unchanged tools; `Runner.Start{Agent: "operator", From: agent}` |
| `automanctl task` | MCP | unchanged |
| Android core control socket | `harness` (phase 2) | `harness`, the operator only |
| iOS on-phone core | `harness` (phase 2) | `harness`, the operator only |

## The window

Prototypes (the mockups made while planning, to be added to `docs/notes/screenshots/` when built):

- **Task center**: running jobs and their totals (sub-tasks running, waiting for you, done today, cost today); one row per job with a bar of its sub-tasks' states.
- **Job**: the goal, the orchestrator's plan and log on the left, with a box to write to it; one lane per sub-task with a live thumbnail, the current step, step squares, time and cost; approvals and codes inline.
- **Sub-task**: the phone large, the steps, the sub-task's limits, a box that writes to this sub-task only.
- **New batch task**: steps with variables (text white, secret dark with a lock), dataset, phones and assignment, install and clearing, and the job grant with Touch ID.
- **Datasets**: list, columns with their kind, masked secret cells, import, export without secrets.

UI rules for these screens: selection is a full-row or full-block fill, never a short bar; labels and states only, no explanatory sentences. Every message goes into `cmd/automan/locales` in English, Simplified Chinese and Japanese in the same commit.

## Phases

Each phase is a release (`CHANGELOG.md` and `CHANGELOG.zh-CN.md` bullets when people see a change; none for phase 1, two for phase 2). `make check` passes and both phone cores build at the end of each.

| Phase | Builds | Done when |
| --- | --- | --- |
| 1. `internal/llm` (built) | Model APIs, services, prices, usage and the check out of `pilot`, with the caller keeping the messages | `pilot` holds no provider code and its loop keeps `[]llm.Message`. The recorded requests of before the move match byte for byte on the three APIs, for: a task of 10 steps, trimming past `keepChars`, a service that refuses images, a failed request followed by Continue, a server-side fallback, Chat Completions moving to Responses. `llm` imports nothing of Automan's. `model-usage.json`, `model-apis.json` and saved settings read as before. `TestServicesFiles` passes from `internal/llm` |
| 2. `internal/agent` + `internal/transcript` + `harness.Runner` with `operator` (built) | Generic loop, hooks, events; JSONL transcripts with resume; results as the history keeps them, for Automan's own MCP sessions; every caller of `pilot` moved; `pilot` deleted | No file imports `internal/pilot`. The behaviour tests of `pilot`, `ui`, `standalone`, `ios/onphone` and `mcp` pass with only names changed, and phase 1's recorded requests still match. A test stops a Runner mid-task, opens another on the same folder, and Continue's next request holds the whole conversation. Another fills every password field a scripted task meets and finds none of the typed texts in any transcript file. The import test passes. Built with these differences from the plan, each on purpose: (a) the Runner keeps its device-keyed signatures, and `Request`, agent definitions and the ID-keyed API wait for phases 3 and 4; `pilot.go` still holds `Config`, `Status`, `Runner` and `run`, and `harness.Message` is its own struct; (b) in `agent`, `Config.Compose` stands for `ToLLM`, `Config.Snapshot` for `Messages`, and `Cleared` and `State` are events of their own; each stretch makes a new agent from the last one's `Snapshot` and the time already spent comes off its `Limits.Time`; (c) a transcript is a flat list with `send` entries and no `parent`, and the wire is rebuilt from it; (d) the person's Interrupted task shows in the Ask box and in Activity, the gateway records a new outcome `interrupted` for it (`Gateway.MarkInterrupted`, which also relabels `disconnected`, the outcome of a clean quit), and Continue after a restart is a new gateway task; closing Automan writes no `end`; (e) tasks agents hand Automan (`phone_task_run`) keep a transcript and are not restored; the phone cores keep none; notifications are not written; (f) a `phone_read_list` result has a kept form of its own, masked; a `finish` call with arguments that cannot be read gets `invalid_argument` and the model may retry (it used to end the task as failed with no summary); a time limit that ends a task between the model's answer and its calls used to leave calls without results, which the model's service refused on Continue; the agent now answers them as not run (`TestLoopContinueAfterALimit` runs both cases). Phase 2's recorded requests (`TestRecordedRunner`, `TestRecordedRequests`) are unchanged |
| 3. Definitions, skills (built; templates moved to phase 4; plan: [agent-harness-phase3.md](agent-harness-phase3.md)) | Agent definitions (built-in and the person's), skills (the person's, about an app, guides listed, `skill` tool) | The built-in `operator`'s requests match phase 1's records but for the skills list and the `skill` tool. Tests: a definition that asks for `phone_connect` or drops Automan's rules is refused or corrected; a person's skill is read with `skill`; a skill about an app follows that app's first screen once. Settings › Agents lists definitions and skills (UI test and screenshots). Built with these differences from the plan, each on purpose: (a) `TestRecordedOperator` (`testdata/operator`) records the operator's system prompt and the harness's own tools, in three variants (the scheduled one with memory on); on Anthropic the system blocks are joined and their `cache_control` is not recorded; (b) `internal/frontmatter` reads the header of guides, definitions and skills, with errors a person can read (`unknown field "x"`), and accepts a closing `---` at the end of a file; (c) tool names a definition may use come from `mcp.ToolNames()` (an in-memory session of the server, listed once); `phone_task_` tools are forbidden by prefix, a `-name` of a forbidden tool is accepted, and the orchestrator's tools do not exist yet, so naming one is "no tool named"; (d) a task whose definition is missing or refused ends as Error before any request, and is not refused at start; (e) the Notes section is in the prompt only when the definition has `remember`; the notes still go in the first message; (f) `skill` and the skills section go to every operator definition, as `finish` does; `skills:` narrows only the person's skills (`skills: []` keeps the guides); `/skill:` names are not narrowed by the definition, and a fourth and later `/skill:` stays literal; the instructions are not cut (SKILL.md is capped at 32 KB) and `file: SKILL.md` returns the raw file; skill text has its skill, available_skills, message, quote and task tags defanged; `agentNotes` covers the notes and skills in a task an agent hands Automan; (g) `Skills.Write(old, SkillEdit)` creates, edits and renames (files and On/Off stay), `Definitions.Write(old, def)` does the same, `Delete` takes any existing folder or file stem so that refused ones can go, and one `CheckName` serves both; the Off state is `skills/off.json`, and one that cannot be read turns every skill off; the file caps count the files besides SKILL.md and the scan stops at them; Import reads the source again and refuses it if it changed since the preview, Replace keeps On/Off, a source of over 1,000 entries is refused and a file with a NUL is not kept; skills past the 30th show as problems; Write rewrites the front matter through `yaml.Node`, which may re-quote it; (h) on resume a phone's newest transcript decides even when its definition is gone, and then nothing is restored for the phone; (i) in Settings, one Apps field takes a skill's ids (an id already on one platform stays there, a new one goes to both); the delete dialog has a title only, and refused files can be deleted; the Agent select shows when the person has a definition or `PilotAgent` names one, and follows a rename or delete; schedules take the agent when they run; a definition's skills are All or a list (names that are gone show until unticked); the model is a text field; Settings reads the stores again every 2 s |
| 4. Jobs, templates, datasets, secrets, grants, orchestrator, task center | `internal/dataset`, templates (`templates.json`), `phone_type {column}`, masking, `phone_app {clear}`, `Grant`, the job runner, `batch`, `subagent`, `wait`, the orchestrator definition, compaction, task center screens | `go test` runs the scenario on 4 demo phones (`internal/demo`) with a scripted model and a 20-row dataset in `secret.Memory`: 20 rows done, one retried. None of the 40 secret values is in any request the fake model received, transcript file, history row, `jobs.json`, export, saved file's name, log line or notification. The other tests listed below pass. A free-form goal runs on 3 demo phones. The owner runs the scenario once on 4 phones or emulators of theirs: [WORKING.md](../WORKING.md) keeps agents from signing in, installing or clearing data on the owner's phones |
| 5. The rest of the window | Devices table and wall, control view, Settings, per the redesign | UI tests for each screen; screenshots in `docs/notes/screenshots/` |

Tests to add, beyond moving today's:

- `agent` and `transcript` (built, phase 2): turn order with parallel and sequential tools, steering and follow-up timing, abort mid-tool, each limit, `Waited` left out of the time, `Terminate`, `not_run` results; write and read back, a file cut mid-line, cleared marks kept, no screenshots, no typed passwords. Still to add for `transcript`: a summary in place of its turns (compaction).
- `harness`: definition parsing and the kind rules; one cached prefix for two sub-tasks of a job; skill discovery and `skill`; a sub-agent has no orchestrator tools; stop cascades; the job runner's `Queue` and `Fixed`, a busy phone waited for, a phone going offline, a stopped sub-task taking its phone out, retry on another phone, no retry after Stop, the total limit; a job interrupted by a restart starts nothing until Resume; a summary with tags and instructions in it reaches the orchestrator as data.
- `dataset`: save and read back, a secret file that does not open without the key, a cell too large for one keychain item, kinds guessed, a secret cell under 4 characters refused.
- `gateway`: `phone_type {column}` resolved, refused without a job row, refused in an app outside the grant; masking in elements, OCR lines, events, messages, `phone_read_list` and diffs; another row's value masked; screenshots covered, and withheld when a value cannot be placed; history's text and pictures masked for an ordinary field.
- `policy` and `gateway`: what a grant answers by phone, app, column and install; what it never answers (the phone's passcode, a blocked app, a finance app, read-only, every action asks, a second rule that asks); a grant that ended answers nothing.

## Not doing

- **Extensions** (pi's TypeScript extensions): code with the app's rights next to the phones' safety model. Customization is definitions, skills and templates.
- **Nested sub-agents**: a sub-agent cannot start sub-agents.
- **Synchronized control** (one phone's taps mirrored to others, as phone-farm tools offer): batch work goes through agents per phone.
- **Subscription login and cross-provider handoff within a task.**
- **Running skills' scripts.**
- **Jobs with secret columns from a schedule or unattended**: the grant needs the person's Touch ID.
- **Jobs from outside agents** (`phone_job_run`) and **jobs on the phone cores**: each needs an answer to who confirms the grant.
- **Branching a transcript from an earlier step.**

## Risks and open questions

- **Masking is best effort** past exact text, as [Masking](#masking) lists. Mitigation: withhold screenshots with values that cannot be placed; say the limits where the person grants; recommend test accounts.
- **Phase 1 is more than a move.** Turning the conversation inside out is where a request could change by a byte. The recorded requests are the guard; they are made from today's code first, in a commit of their own.
- **Phase 2 was a large move** (the loop and all callers at once), kept a move: the behaviour tests kept their bodies and changed names only, the recorded requests of phase 1 still match, and the loop was pinned by tests in a commit of its own before it moved. What it changed on purpose is listed in the phase table. What remains of it:
  - **A transcript holds more than people may expect.** It holds the task's own words, the model's words and the screen text the model read (every screen and the lines of a list it read, but for password and code fields and blocked apps), of which the history holds the first two only. A password the person put in the task, or the model wrote before it typed it, is in the file ([the limits](#transcripts-internaltranscript)). Files are readable by the user only, and go when the history lets their task go. Nothing else keeps them; a person who deletes the data folder's `transcripts` loses only the ability to continue.
  - **Only the newest cut-off task of each phone comes back.** An older one on the same phone keeps its transcript (swept when its task goes) and its gateway outcome stays `gateway stopped` or `disconnected`; Activity shows it without Continue.
  - **The outcome `interrupted` depends on the order at start.** The gateway ends unfinished tasks in `New`; the Runner then relabels those whose transcript has no `end`. A Runner without the gateway (`Options.Tasks` nil) restores tasks and marks none.
  - **A restored task's totals are estimates.** Steps are the count of results in the file, cost is recomputed from the model's prices at the last entry's time, and the step list is empty until the task goes on.
- **A secret typed in the wrong place.** Within the grant's apps the model chooses the field. Text on a screen could talk it into typing the password into a search box or a web page the app shows. The grant keeps this inside the app; it cannot tell one field of the app from another.
- **Android and iOS cores** run the harness on the phone and keep no transcripts in phase 2 (`TranscriptDir` is empty there; a task that Automan on the phone loses is lost, as before). When they do, the files go in the core's data folder, and the iPhone's core in a network extension with little memory should read them for Continue and not keep them in memory between tasks.
- **Abuse.** Batch sign-ins on many phones is also how fake-account farms work. Automan keeps its rules (no CAPTCHAs solved, no device fingerprint changes, no proxies per phone) and does not add features whose only use is evading a platform's limits.
- **Decided** by the owner on 2026-12-01:
  - Streaming: none in phases 1 to 3, so that requests stay the same. Phase 4 adds it for the orchestrator's text only if the job view needs it.
  - Clearing an app's data: the job's grant covers it, for the app the job installs only; on an iPhone it removes the app and installs the job's file again. Any other clear or uninstall asks as today.
  - Jobs with secret columns do not run from a schedule or unattended: the grant needs the person's Touch ID, and dataset keys are never read without it.
  - The conversation package is `internal/transcript`.
  - A person's Stop on one sub-task ends its row without a retry and takes its phone out of the job.
  - A job's sub-tasks read the person's notes and suggest none (no `remember`).

## References

- pi: [repository](https://github.com/badlogic/pi-mono), [agent core](https://github.com/badlogic/pi-mono/blob/main/packages/agent/README.md), [how pi works](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/how-pi-works.md), [skills](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/skills.md), [extensions](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/extensions.md), [subagent example](https://github.com/badlogic/pi-mono/tree/main/packages/coding-agent/examples/extensions/subagent)
- [Agent Skills specification](https://agentskills.io)
- Data-driven runs: [Postman collection runs with datasets](https://learning.postman.com/docs/tests-and-scripts/running-collections/test-data/collection-run-datasets)
- Secret references: [1Password secret reference syntax](https://developer.1password.com/docs/cli/secret-reference-syntax)
- Secret masking limits: [GitHub community discussion #190708](https://github.com/orgs/community/discussions/190708)
- Today's code: [builtin-agent.md](builtin-agent.md), [schedules.md](schedules.md), [gateway.md](gateway.md#unlock-without-asking), [mcp.md](../mcp.md) (`phone_type`, `phone_app`, `phone_task_*`), `internal/gateway/secret.go`, `internal/gateway/codes.go`, `internal/gateway/unlockwindow.go`, `internal/policy/standing.go`, `internal/secret`
