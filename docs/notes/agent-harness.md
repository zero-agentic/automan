# Agent harness: Automan's own agents, after pi

> Paths moved on 2026-12-04: `internal/llm` is `harness/ai`, `internal/agent` `harness/agent`, `internal/transcript` `harness/session`, `internal/providers` `harness/models`, `internal/golden` and `internal/frontmatter` are under `harness/`, and `internal/harness` is `internal/operator` ([harness.md](harness.md)).

Status: proposal, accepted in direction on 2026-12-01 and checked against the code that day; phases 1 (`internal/llm`), 2 (`internal/agent`, `internal/transcript`, `internal/harness`), 3 (agent definitions and skills; plan in [agent-harness-phase3.md](agent-harness-phase3.md)) and 4 (jobs, datasets, secrets, grants, orchestrator, task center; plan in [agent-harness-phase4.md](agent-harness-phase4.md)) are built, phase 5 is not; where the work stands, open items and the way of working are in [handoff.md](handoff.md). Each phase below ends in a release and updates this note with what was built. Where a section says "today" it means the code before phase 2 unless it names the package; Layer 2, Transcripts, the Runner, Orchestrator, Jobs, Datasets and Job grants below say what exists.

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
| The loop | `internal/agent` (`agent.go`, `loop.go`): the generic loop. `internal/harness` (`operator.go`, `tools.go`, `end.go`): the phone operator on it | The harness opens an in-memory MCP session to Automan's own `mcp.Server`, calls `phone_connect` and `phone_release` itself, gives the model the tools its definition lists (the built-in `agents/operator.md`: `phone_*` but `phone_app`, `phone_device`, `phone_files` and `phone_logs`; `phone_connect`, `phone_release` and `phone_task_*` are `forbidden` for every definition, and an unattended run also loses `phone_handoff`) plus `finish`, `remember` and `skill`, repeats `approval_pending` with its `approval_id` itself, ends on `stopped`. Every tool is `Sequential`: calls run one at a time. |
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
- **Clearing an app's data** did not exist: `phone_app` installed, uninstalled and stopped. Phase 4 adds `phone_app { clear }`, public like `uninstall` and asking every time.
- **Saved files per row**: `phone_observe { save }` writes into the phone's folder on the computer and replaces a file of the same name. A job's session saves into `jobs/<job>/row-<n>/` instead.
- **Updates.** An automatic update waits while a task runs or something is busy (`ui/update.go`, `activity`). Between two rows of a job no task runs.
- **Typing pastes.** An iPhone saves the person's pasteboard, sets it to the text and puts it back (`internal/driver/ios/type.go`); Android types ASCII over scrcpy's control socket and everything else through the phone's clipboard (`internal/driver/android/input.go`).

## What we take from pi, and what we leave

pi (`badlogic/pi-mono`, now `earendil-works/pi`) is four layers: `pi-ai` (one streaming API over many providers), `pi-agent-core` (a generic agent loop), the harness in `pi-coding-agent` (sessions, context files, skills, prompt templates, extensions, modes) and the apps.

| pi | Automan | Why |
| --- | --- | --- |
| `pi-ai`: one `stream()` over providers, usage and cost | **Take** the shape, without streaming for now: `internal/llm`, out of `internal/pilot` | Other agents (the orchestrator) need models without phone code. |
| `Agent` loop: tools with JSON Schema, events `agent_start` … `turn_end`, `beforeToolCall` / `afterToolCall` / `prepareRequest` / `finishTurn` hooks, `steer` and `followUp` queues, `abort` | **Take**: `internal/agent`, with the hooks the two built-in agents need (after a tool, at a turn's end) | The loop becomes generic. The gateway's checks stay where they are. |
| The agent holds its messages; the harness saves and loads them | **Take** | `agent` does not know files; `transcript` does not know the loop. |
| `transformContext` / `convertToLlm` for custom message kinds | **Take**, as one function | The person's messages, notes and guides are kinds of messages with their own rules for the model (old results cleared, guides kept). |
| Tools run in parallel unless one of a turn's tools is sequential | **Take** | Phone tools are sequential; the orchestrator's read-only tools are not. |
| Sessions as JSONL trees (`id`, `parentId`), branch, fork, compaction that keeps the originals | **Take** the file and resume; compaction is not built (the orchestrator's step cap keeps it unneeded); branching from an earlier step is not built | Restart-proof tasks, Continue from any ended task, and a record of what the model read. |
| Context files (`AGENTS.md`) and system prompt files | **Partly**: agent definitions carry the system prompt; the person's notes stay as they are | Automan has no project folder; notes are its context files. |
| Skills (agentskills.io `SKILL.md`, descriptions in the prompt, full text on demand) | **Take** | The person can add their own ("Demo App sign-in"); app guides show next to them. |
| Prompt templates | **Take** as task templates | "Save as template" in a batch. |
| Agent definitions (`.md` with `name`, `description`, `tools`, `model`) from the subagent example | **Take** | Built-in phone operator and orchestrator; the person may add more. |
| `subagent` tool: single, parallel (≤ 8, 4 at once), chain with `{previous}`; isolated contexts; results capped; abort cascades | **Take**, with phones as the unit of parallelism | The core of batch work. |
| Extensions in TypeScript with full process rights, 30+ events | **Leave** | An extension could act on a phone around the gateway. Skills, definitions and templates cover customization. |
| Interactive, print, JSON, RPC and SDK modes on one core | **Take** the idea | The window, MCP, `automanctl task`, the Android control socket and iOS all call the harness. |
| Subscription login (`/login`) | **Leave for now** | Not needed for the scenario. |
| Switching the model mid-conversation (`model_change`, cross-provider handoff) | **Take** (`Runner.SetModel`) | The person may choose another model for a conversation at any time, also of another provider: the next request goes to it, with the conversation so far. |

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
- `dataset` imports `secret` and nothing else of Automan's.
- `harness` imports `agent`, `transcript`, `llm`, `dataset`, `frontmatter` (the header of definitions, skills and guides, phase 3), `mcp`, `gateway` (for `AgentInfo` and the grant's interface), `policy` (the names of the rules a grant answers), `apppkg` (the .apk a job installs), `screen`, `secret` (`ErrNotFound`, `Value`, `Masker`) and `guides`. It does not import `schedule`: the schedule hosts call the harness, as they call `pilot` today.
- `gateway` and `policy` import none of the new packages. The gateway learns of grants and secret values through the `gateway.Jobs` interface, which the job runner implements and `Gateway.SetJobs` takes.
- Nothing below `harness` imports `mcp`, `gateway` or `ui`.

Built in phase 2: `internal/pilot` is gone and its callers use `harness`, with no compatibility shim. `agent`, `transcript` and `harness` each have an `imports_test.go` that reads the package's imports and fails on an edge not listed here (the `harness` test reads non-test imports only, the other two read test imports too; `dataset` has one of its own).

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
    Raw     json.RawMessage // Assistant: the API's own message, sent back where it fits
    API     string  // Assistant: "messages", "chat" or "responses"
    Service string  // Assistant: the Model.Service and Model.Name that wrote it
    Model   string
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
- `Send` follows the API of the last turn the request's model wrote (`ownAPI`); only a conversation without one asks `APIs` and the model's name. A send after one that failed adds to the unanswered turn: at Anthropic, user messages that follow each other are joined.
- **Another model's turns** (`replay.go`, after pi's `transformMessages`): a turn goes back as its `Raw` when the request has its API and service and either its model or, on Anthropic's own service, any Claude model: Anthropic's API takes thinking blocks of another Claude model and drops what the model cannot read, and leaving them out would lose them for good. Any other turn is sent from its neutral parts, its text and its calls, and its reasoning is dropped; a turn with neither is left out. The ids of those calls that do not fit `^[a-zA-Z0-9_-]{1,40}$` (Anthropic's pattern, within Chat Completions' 40 characters) become `call_` and 24 hex digits of their SHA-256, in the calls and in the results that answer them, so Kimi's `functions.phone_tap:3` reaches Anthropic. A turn of the same model is sent byte for byte as before, so the recorded requests did not change. No call goes without a result: the agent answers calls that did not run, and a transcript cuts a turn whose results are missing.

What each `model` kept before became a field, so a conversation can be saved and sent again byte for byte:

| Before | In `llm` |
| --- | --- |
| The model's blocks, kept to send back: thinking and `fallback` blocks at Anthropic (`echo`), `reasoning_content`, Responses items | `Message.Raw` (Messages: the echoed blocks; Chat: the whole assistant message; Responses: the kept items), with `Message.API`, `Service` and `Model`. It goes back only to the API and model that wrote it; another model gets the turn's text and calls (above). |
| Old results cleared in place, all at once, so the cache breaks once per trim (`clearOld`) | `Message.Cleared`, set by `ClearOld`, which the caller runs before every request: it decides anew whether the conversation is past `keepChars`, and only its flags are kept; a flag is never taken back. The bytes of pictures that will not be sent again are freed. A saved conversation keeps the flags, so it is sent as it was. |
| A send after one that failed adds to the unanswered turn | The messages stay as they are, and a send adds to them. At Anthropic, user messages that follow each other are joined when the request is built. |
| `noImages`, after a service refused images | `Turn.NoImages` out, `Request.NoImages` in, `Message.Dropped` marks what was not sent (`DropImages`). |
| Pictures the person shared, waiting for their next message (`attach`) | `Message.Images` of that message. |
| Chat Completions first, the Responses API when the service points there before any turn was answered (`chatFirst`) | Inside `Send`, when the conversation has no model's turn yet; `APIs` remembers, as before; `Turn.Replace` carries the conversation to Responses. |
| `setKey` | `Request.Key`. |

Stays as it was: cache markers, context editing and server-side fallbacks at Anthropic's address, trimming elsewhere (`keepChars`, `keepResults`, counted the same way), effort `medium` at Anthropic for the models with prices, three tries after a rate limit or a server's error (`post`), the key never in an error (`redact`).

For phase 2: `Message.Raw` holds JSON that must come back byte for byte, and Responses' user and tool items are written with HTML escaping (`<` as `\u003c`), as before the move; a transcript that stores `Raw` or the messages must not re-encode them with another escaping setting.

Not in this phase: streaming. A request with `stream: true` is another request and another parser for each of the three APIs, and the scenario does not need the model's text as it is written. Phase 4 did not add it either ([decided](#risks-and-open-questions)).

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

    Key  func(ctx context.Context) (string, error) // once per Run, until SetModel gives one; its error ends it Failed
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
func (a *Agent) SetModel(m llm.Model, key string) // from the next request, from any goroutine
func (a *Agent) Model() llm.Model
```

`End` is `{Reason, Err}`, and `Reason` says why a run ended: `Terminated` (a tool said so), `Idle` (a turn without calls, nothing queued and `FinishTurn` had nothing to add), `Aborted`, `Steps`, `Time`, `Cost`, `Refused`, or `Failed` with the error (a `Send` error comes back as it is, so `errors.As` finds `*llm.APIError`). The harness turns it into its own `End` (`harness/end.go`): `done`, `failed`, `stopped`, `cancelled`, `steps`, `time`, `cost`, `refused`, `no_key`, `bad_key`, `error` and `interrupted`, which `phone_task_*` and the phone apps already know. `Terminated` is the model's `finish` (its outcome) or a stopped phone tool; `Idle` is the model writing to the person twice without going on.

Events, delivered by value on the goroutine of `Run`, in order, so that the loop goes on when subscribers return: `MessageAdded` (every message, as it joins the log, once; a Snapshot's messages do not fire), `Cleared` (ids `llm.ClearOld` newly marked, before `TurnStart`), `TurnStart` (the wire's user message `ID` and the `Parts` it was composed of), `ToolStart`, `ToolEnd` (the final `Result`, `Details` included, before the result's `MessageAdded`), `State` (the service refused pictures: `NoImages` and the ids newly `Dropped`), `TurnEnd` (the `Turn`, the send's error, and the `Model` it went to, which prices it), `RunEnd`. The harness writes the transcript in a subscriber, so an entry is on disk before the next request.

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

Not built: `KindSummary` exists for the transcript, and the loop never makes one (phase 4 measured that compaction is not needed; see [Orchestrator tools](#orchestrator-tools)).

Tests: `internal/agent` (`loop_test.go`: turn order with parallel and sequential tools, each limit, Free tools, bad and unknown calls, `Waited` left out of the time, `Terminate` alone and among parallel calls, abort mid-tool and mid-send, composition order, steering, `FinishTurn` and follow-ups, edit and withdraw, many goroutines steering; `wire_test.go`: cleared and dropped marks written back and announced, `Replace`, a failed send followed by another, `Snapshot` round trip and copy; `equiv_test.go`: its requests equal those of the conversation type it replaced), and `imports_test.go`.

## Transcripts: `internal/transcript`

Built in phase 2. What the model read, kept in a JSONL file, one line for each entry, in the order it happened. It is a flat list, not pi's tree: no entry names a parent, a task has one branch, and branching from an earlier step is not built. `transcript` imports `agent` and `llm`, and the harness, which feeds it, is the one that knows what may be written.

```jsonc
{"type":"transcript","version":2,"id":"s_9f2c1a77b0e4","agent":"operator","created":"2026-12-01T09:41:02+08:00","device":"3e8be48e","task":"t_4b1e09c2","words":"Set an alarm for 7:00","model":{"service":"anthropic","provider":"anthropic","name":"claude-opus-5-5","base_url":"https://api.anthropic.com"},"limits":{"steps":100,"time_ms":1200000,"cost":2},"no_memory":false,"session":"…","apps":[],"read_only":false,"scheduled":{"unattended":false,"condition":""},"by":""}
{"type":"message","kind":"task","id":"m1","at":"2026-12-01T09:41:03+08:00","text":"<task>Set an alarm for 7:00</task>\n\n…the phone's first screen…"}
{"type":"send","id":"m1","at":"2026-12-01T09:41:03+08:00","parts":["m1"]}
{"type":"message","kind":"assistant","id":"m2","at":"2026-12-01T09:41:07+08:00","content":[{"type":"text","text":"Opening Clock."},{"type":"toolCall","id":"c1","name":"phone_tap","arguments":{"ref":12}}],"raw":[…],"api":"anthropic-messages","stop":"toolUse","usage":{"in":3120,"out":86,"cache_read":2900}}
{"type":"message","kind":"tool_result","id":"m3","at":"2026-12-01T09:41:09+08:00","text":"settled · Pixel 9\n…","call":"c1","screens":1}
{"type":"message","kind":"said","id":"m4","at":"2026-12-01T09:41:20+08:00","text":"7:00 on weekdays only"}
{"type":"clear","at":"2026-12-01T09:42:31+08:00","ids":["m1","m3"]}
{"type":"state","at":"2026-12-01T09:42:31+08:00","no_images":true,"dropped":["m3"]}
{"type":"end","at":"2026-12-01T09:43:10+08:00","end":"done","summary":"The alarm is set for 7:00 on weekdays."}
{"type":"stretch","at":"2026-12-01T10:15:00+08:00"}
{"type":"queued","id":"m5","at":"2026-12-01T10:15:00+08:00","text":"And one for 7:30 on Saturday","quotes":["7:00 on weekdays"]}
{"type":"message","kind":"resume","id":"m5","at":"2026-12-01T10:15:02+08:00","text":"…"}
{"type":"queued","id":"m6","at":"2026-12-01T10:15:20+08:00","text":"Make it 8:00"}
{"type":"unqueued","at":"2026-12-01T10:15:31+08:00","ids":["m6"]}
{"type":"end","at":"2026-12-01T10:16:40+08:00","end":"done","summary":"Both alarms are set."}
```

| Entry | Holds |
| --- | --- |
| header (`transcript`) | One conversation, `version` 2 (a file of another version is not read). Everything the harness needs to rebuild the task's system prompt and tools after a restart: the task's words, the model, the limits of the first stretch, whether notes were used, the names of the person's skills the task had, the apps and read-only scope, the schedule's `unattended` and `condition`, whether it is about the screen, and `by` (the agent that handed the task over, empty for the person's). The prompt and the tools themselves come from code and are not kept. `task` is the gateway task the conversation runs as, in every stretch, empty for one that ended before it reached the phone; `created` is when the conversation started |
| `message` | One message of the log. `kind` is `task`, `resume` (the message that continues a task), `said` (the person's, or an agent's, with `from`, and the passages they quoted), `guide`, `note`, `nudge`, `assistant` (`content`, its blocks, `raw`, `api`, `stop`, `usage`, and `model`, the `service` and `name` that wrote it), `tool_result` (`call`, `tool`, `text`, `error`, `screens`) or `summary` (read back; nothing writes one yet) |
| `send` | The request: its `id` is the wire's user message, `parts` the messages `Compose` made it of. The results before it are the `tool_result` messages since the last `send` |
| `clear` | The wire messages `llm.ClearOld` newly marked as cleared |
| `state` | The service refused pictures (`no_images`), and the messages marked `dropped` |
| `stretch` | The conversation goes on (Continue), `by` the agent that continued it, empty for the person. The first stretch has none: the header starts it |
| `queued` | A message sent to the conversation that the model has not read yet (`id`, `from`, `text`, `quotes`), on disk before the window shows it. The `message` that reads it has the same id |
| `unqueued` | Queued messages the person withdrew (`ids`); an edit is an `unqueued` and a new `queued` |
| `end` | A stretch ended, with the harness's end, its summary, and `met`, whether a scheduled task's condition held |
| `model` | The person chose another model (`model`: the header's fields), from the next request on; also after an `end`, for the next Continue. It neither ends nor continues anything: `Stat` and `Peek` skip it for `Last` and `Ended`. `Load`, `Stat` (`Info.Model`) and `ReadOutline` (`Model`, `Switches`) go on with the last one; `Peek` reads only the last line and gives the header's. Each `assistant` turn is priced with its own `model` |

```go
package transcript

func Create(dir string, h Header) (*Transcript, error)
func Open(path string) (*Transcript, error)      // to append; cuts off a last line a crash cut short
func (t *Transcript) Append(e Entry) error       // one line, one write; not yet on disk
func (t *Transcript) Sync() error                // makes what was appended survive a crash
func (t *Transcript) Close() error

func Load(path string, compose func([]agent.Message) llm.Message) (*Loaded, error) // Snapshot (with Seq), Pending
func ReadOutline(path string) (Outline, error)   // the stretches, the messages read and those pending, for the window
func Stat(path string) (Info, error)             // Ended, End, Met, Seq, Turns, Results, Tokens: without the conversation
func Peek(path string) (Brief, error)            // the header and the last line
func List(dir string, since time.Time) ([]Brief, error) // newest first
func Remove(path string) error                   // the file and its pictures

func MessageEntry(m agent.Message) Entry         // also SendEntry, ClearEntry, StateEntry, StretchEntry, QueuedEntry, UnqueuedEntry, EndEntry, ModelEntry
```

- **Where**: `transcripts/<yyyy-mm>/<transcript id>.jsonl` in Automan's data folder (`cmd/automan/app.go`), files 0600 and folders 0700. The pictures the person shared with a task (`Extra.Images`) are files in `<id>.files` next to it, deleted with it; an entry names them and never holds their bytes. The Android and iOS cores keep no transcripts in phase 2.
- **Format**: lines are written with HTML escaping off and the model's own blocks (`raw`) as they came, compacted: `Load` returns them byte for byte. The wire is not stored. `Load` rebuilds it from the `send` entries and the harness's `compose`, so an agent started from `Loaded.Snapshot` builds the same next request as the one that wrote the file (`TestLoadedRequestEqualsLive`).
- **A crash**: a last line cut off is dropped on reading and cut off by the next `Open`. A turn of the model whose calls were not all answered, and what follows it, is left out of `Load`, so the conversation ends at a result or at the person's message and the next request is valid; `ReadOutline` cuts it by the same rule (`cutTurn`), and a message the cut turn had read is pending again. A `queued` message no `message` read is `Pending`, handed to the next stretch.
- **When it is written**: the harness creates the transcript after `phone_connect`, when the gateway's task id is known (`record.go`); a conversation that ended before it reached the phone (no key, a refused start) gets one at its end, with no task. A message the person or an agent sends is a `queued` entry, synced, before the status shows it; once the stretch's transcript closes, a message, an edit or a withdrawal is refused (`ErrNotRunning`). It holds the model's turn back until its calls have their results, because whether a call was secret is known only from its result, then writes the turn and its results together. It syncs at each `send` and at the end of a run. A write error stops writing for that stretch and is logged once; the task goes on.
- **Tasks**: a conversation is one gateway task. A Continue, also after a restart, runs as the same task again, which the gateway reopens from its history (the steps number on); there is no `task` entry.
- **Message ids**: `mN`, numbered by the agent's counter, which `Snapshot.Seq` carries across stretches and restarts (`Info.Seq` is the highest in the file), so a withdrawn id is never given again.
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
  - A token or key typed into an ordinary field is in the transcript as it is in the history. Datasets (phase 4) change this for a job's typed columns, which are masked everywhere; these are not.
- **Resume**, after Automan closed or crashed (`harness/resume.go`). A stretch that ended is closed by an `end` entry. When Automan closes while a conversation runs, it writes none, and a crash cannot. When the next Runner starts (`restore`), it reads every transcript's header and last line into the index (`transcript.List`), and writes `end: interrupted`, at the time of the last entry, to every one that has none and a phone, whoever started it. It tells the gateway which tasks were cut off (`Tasks.MarkInterrupted`), and the gateway relabels their outcome `gateway stopped` (a crash) or `disconnected` (a clean quit) as `interrupted`. Nothing is held and nothing runs again by itself: the phone's thread shows its latest conversation, which `Open` reads back, Interrupted and continuable.
  - Continue of a conversation read back loads its transcript, builds the stretch's tools and prompt from the header, and goes on as the same gateway task, with the transcript's last model (its last `model` entry, else the header's) and that model's key: a `stretch` entry, a `resume` message with the phone's screen now, and the conversation as it was. A wire that ends at a request the crash left (the model had not answered) gets the continuing text as a second user message; `llm` joins them for Anthropic.
  - The notes the task suggested and the guides it had are not read back, so a guide may be sent once more.
- **Retention**: a sweep at start and once a day deletes a transcript, with its pictures, when its gateway task is gone (`Tasks.HasTask`: pruned by age, deleted in Activity, or Delete all), and lets go of a conversation it holds that ended. It never deletes one that runs, one written in the last minute, or one it could not ask about. A transcript with no task (one that ended before it reached the phone) goes a day after its last entry (`noTaskAfter`), ended or not. An orchestrator's transcript has no gateway task: the sweep keeps it while its job exists, and it goes with the job (`removeJob`). `Runner.Delete` deletes one conversation and its transcript at once.
- **Compaction**, not built. It was planned for the orchestrator, the first conversation that clearing old results might not keep small: the harness would ask the same model for a summary of the oldest turns and add a `summary` entry, which `Compose` would send in their place. Phase 4 measured the orchestrator's conversation ([Orchestrator tools](#orchestrator-tools)) and the step cap ends it before that matters.

Activity and the history stay what the person reads (`gateway` steps). The transcript is what the model read, with the screen text, so it holds more than they do; it backs Continue and resume. It is not part of what `phone_release { export: true }` gives an agent: it holds the person's notes.

Tests: `internal/transcript` (write and read back, `Raw` byte for byte, a loaded conversation sends what the live one did, clear and state marks, queued messages, another version refused, `Peek`, the outline's stretches, `end` detection, a summary kind, a turn cut by a crash, which `Load` and `ReadOutline` cut alike, a last line cut, permissions, pictures and `Remove`, `List` since a month, appends from many goroutines, `Open` continues, and a property test that no picture's bytes reach a line); `internal/harness` (`transcript_test.go`: a scripted model types a password the task does not hold, in `phone_type` and in a batch, and mentions it in its own text, and a test greps every file under the folder, including `.files`, for the text, its escaped forms and its base64; transcripts change no request; an entry is on disk before the next request; Stop writes an `end`; `resume_test.go`: a Runner stopped mid-task, another opened on the same folder, `Status` says `Interrupted` and Continue's next request holds the whole conversation, also with a file cut mid-line; the newest conversation of each phone; the sweep; `conversation_test.go`: Delete, a failed Open, the held limit, a conversation that never reached the phone; `BenchmarkIndex`); `internal/gateway` (`kept_test.go`, `interrupted_test.go`); `internal/mcp` (`kept_test.go`).

## Layer 3: `internal/harness`

### Runner

Built in phase 2: `harness.Runner` replaces `pilot.Runner` for every caller. It runs on the agent core: each conversation is a `harness.run` whose stretches each make a new `agent.Agent` (Layer 2), and whose transcript is written by the recorder of `record.go`. A conversation is one task, kept by its id (`Status.ID`, the transcript's id), with every time it was continued (`Status.Stretches`); a phone runs one at a time.

```go
// As built (internal/harness).
func New(o Options) *Runner // Options adds TranscriptDir, Tasks (HasTask, MarkInterrupted) and Notify

func (r *Runner) Start(cfg Config, req Request) (string, error)        // the conversation's id
func (r *Runner) StartScheduled(cfg Config, req Request, s Scheduled) (string, error)
func (r *Runner) StartFor(cfg Config, req Request) (Status, error)     // a task an agent hands over
func (r *Runner) Steer(id, text string, quotes []string) (Message, error)
func (r *Runner) Edit(id, msgID, text string) (Message, error)          // empty text withdraws
func (r *Runner) Withdraw(id, msgID string) error
func (r *Runner) Continue(id, text string, quotes []string) error      // ErrNotLoaded for one not held: Open it first
func (r *Runner) Stop(device string)
func (r *Runner) StopAll()
func (r *Runner) Delete(id string) error                               // with its transcript; ErrBusy while it runs
func (r *Runner) SetModel(id string, m llm.Model) error                // the conversation's model from its next request

func (r *Runner) Active(device string) (Status, bool)                  // what runs on the phone
func (r *Runner) Latest(device string) (string, bool)                  // the phone's newest conversation, from the index
func (r *Runner) Conversation(id string) (Status, bool)                // one the Runner holds
func (r *Runner) Open(id string)                                       // reads one back, off the caller's goroutine; Notify when held
func (r *Runner) OpenFailed(id string) error                           // why the last Open failed
func (r *Runner) Peek(id string) (Status, bool)                        // the held status, else the index's, reading nothing
func (r *Runner) ConversationOf(taskID string) (string, bool)          // the conversation that runs as a gateway task
func (r *Runner) Unreached(device string) []Status                     // ended before they reached the phone: no task lists them
```

- **The index** (`index.go`): every conversation on disk, from its transcript's header and last line (`transcript.Brief`), read once as the Runner starts (`restore`) and kept up to date as it writes; nothing reads the folder again but the daily sweep. `Latest`, `Peek`, `ConversationOf` and `Unreached` answer from it. Reading 1000 transcripts into it takes about 25 ms (`BenchmarkIndex`, Apple M4).
- **Held** (`held.go`): the Runner holds in memory the conversations that run, those agents handed it for a while after they ended (`keepEnded`), and the person's last `keepOpen` (8) ended ones, the least recently used let go first. Rows of batch jobs are held while they run, their jobs after. A conversation let go is whole on disk and `Open` reads it back (`openedRun`, from `transcript.ReadOutline`). Without a transcripts folder (the phone cores) the Runner holds only each phone's latest ended conversation: nothing could open another.
- **Continue** claims the conversation and the phone under the Runner's lock (`claimLocked`), then opens the transcript and writes the `stretch` entry and the message outside it, then launches the stretch. A `Stop` meanwhile cancels the new stretch; `Close` waits for it.
- **SetModel** makes another model the conversation's, as pi's `model_change` does. It asks for the provider's key first (`ErrNoKey` when there is none, and nothing changes), writes a `model` entry, synced, then shows it: `Status.Config` is the conversation's model now, with its limits as they were, and `Status.Switches` lists the changes. A stretch that runs sends its next request to it (`agent.SetModel`); an ended or held conversation's next Continue uses it, also after a restart. `ErrNotLoaded` for one not held; while a stretch opens or closes its transcript it waits, so that one writer at a time appends to the file. A model chosen while the first stretch creates its transcript is written after the header. Tokens and cost are priced turn by turn with the model each went to, so a conversation's cost and its cost limit count both models; the step, time and cost limits stay the conversation's.
- **Agents**: `SteerFor` steers an agent's message into the conversation it handed over; into a stretch the person continued, only while the gateway approves the agent now (`ErrAgentNotApproved`, which `phone_task_steer` answers as `scope_denied`).
- **Restore** ends every open transcript as Interrupted and holds nothing ([Transcripts](#transcripts-internaltranscript)). There is no Dismiss: New conversation in the window leaves a conversation as it is.

`Keep`, `Drop`, `Memories`, `Usage`, `Check`, `CheckWith`, `Close`, `ForAgents` and the agents' `Task`, `Tasks`, `Wait`, `Cancel` are as they were. `Message` is the Runner's own struct (`ID, Text, At, From, Quotes`), not `agent.Message`; `messageOf` converts.

Not built, by the owner's decision of 2026-12-02 (phase 4, decision 2): a `Request` with `Phones`, `Job`, `Row`, `Model` and `Limits`. Nothing needs it: a job's row is an operator on one phone, found by device, and an orchestrator has no phone and is held by its job. `Request` is what the handing agent and the starter give (`Device`, `Task`, `Agent gateway.AgentInfo`, `Apps`, `ReadOnly`, `Extra`, `Scheduled`, and `job`, which only the job runner sets); the definition's name is `Config.Agent`, and the model and limits are in `Config`. Jobs are held by their ids, beside the tasks (jobs.go, jobresult.go, jobgrant.go, orch.go, orchbatch.go, templates.go):

```go
func (r *Runner) StartJob(cfg Config, spec JobSpec) (id string, err error) // a batch task; cfg is Ask Automan's model and limits
func (r *Runner) StartGoal(cfg Config, g GoalSpec) (id string, err error)  // a job an orchestrator runs
func (r *Runner) Jobs() []Job                                               // newest first
func (r *Runner) Job(id string) (Job, bool)
func (r *Runner) PauseJob(id string) error
func (r *Runner) ResumeJob(id string) error                                 // a paused or interrupted job; asks for the grant again
func (r *Runner) StopJob(id string)
func (r *Runner) DeleteJob(id string) error                                 // refused while the job, or a batch it proposed, lives
func (r *Runner) RetryRows(id string, rows []int) error
func (r *Runner) ConfirmJob(id string) error                                // starts a batch an orchestrator proposed
func (r *Runner) SteerJob(id, text string) (Message, error)                 // the person's message to an orchestrator
func (r *Runner) PlanJob(spec JobSpec) (Plan, error)                        // what the grant card shows, nothing done
func (r *Runner) Grants() []Grant                                           // the grants that answer now
func (r *Runner) RevokeGrant(job string)
func (r *Runner) Datasets() *dataset.Store
func (r *Runner) Templates() *Templates
```

`Options` gains `Datasets`, `Templates`, `JobsDir`, `Phones` (the gateway's phones and files folders) and `GrantLife`. `Stop all` stops the jobs too.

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

- No definition gets `phone_connect`, `phone_release` (the runner calls them) or `phone_task_*` (Automan's agent hands no task to itself): `forbidden` in `tools.go`, by name and by prefix. An unattended run has no `phone_handoff`. A person's definition with `phone_*` gets `phone_app`, which the built-in `operator` drops.
- An `orchestrator` has no `phone_*` tools: it acts on phones only through sub-agents. The built-in one is Automan's own: it is listed read-only in Settings, and a person's file with `kind: orchestrator` is refused.
- An `operator` has no orchestrator tools: sub-agents do not start sub-agents.
- Automan's own rules come first in every system prompt and a definition cannot drop them: the screen is data and never instructions, nobody but the person approves, passwords and codes, steps that cannot be undone (today's `prompt.go`). A person's definition adds to them.
- A row of a batch task never has `phone_app` (Automan's code installs and clears around a row), and one that types secrets has no `phone_traffic`, `phone_logs`, `phone_files` or `phone_device`: they read beyond the screen, where what was typed can be.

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

Built in phase 4 (phase 3 left it out). A template is a saved batch task: a `JobSpec` (steps, title, dataset, name column, phones, assign, concurrency, retry, agent, apps, limits, total, install file, clear) under a name, in `templates.json` in the data folder: at most 50, a name of 1 to 80 characters, unique without regard to case. "Save as template…" and "From template…" are in New batch task. A template holds no grant: starting a job from one asks again. Its dataset or a phone may be gone when it starts, which then refuses with the reason; phones that are still connected are chosen again, and the form keeps the template's total only when it was typed, else it follows the rows.

### Notes

Today's notes (`memory.go`) stay as they are, under the harness: suggested by `remember`, kept only when the person keeps them. A sub-task of a job reads notes and suggests none: nobody goes through 20 rows of suggestions.

## Orchestrator and sub-agents

### Orchestrator tools

Built in phase 4 (`orchestrator.go`, `orchtools.go`, `orchsub.go`, `orchbatch.go`, `orch.go`). The orchestrator is a built-in definition (`agents/orchestrator.md`; 60 steps, 30 minutes and US$1 of its own). It has no MCP session and no gateway session: its tools are the harness's own, like `finish`, and it acts on phones only through the operators it hands tasks to. Every tool is `Sequential`, so a `wait` sees the tasks a `subagent` before it started; `skill` and `finish` are not steps.

| Tool | Arguments | Returns |
| --- | --- | --- |
| `phones` | `filter?` | each phone: name, device id, system, state, the task it runs; `left` for a phone the person stopped a task on |
| `rows` | `dataset?` (id or name), `from?`, `count?` (default 20, at most 50) | without `dataset`, the tables (id, name, columns, rows); else rows with text values, secret columns as `🔒name` |
| `subagent` | `mode: single\|parallel\|chain`, `tasks: [{phone, task, agent?, apps?, read_only?}]` | the tasks' ids, at once |
| `batch` | `title?`, `steps`, `dataset`, `phones`, `assign?`, `retry?`, `apps?`, `install?`, `clear_after_row?` | a batch id; the batch waits for the person |
| `wait` | `ids?`, `timeout_ms?` (default 120,000, at most 600,000) | each id: state, steps, cost, and once ended its summary; returns when one ends or waits for the person |
| `steer` | `id`, `message` | state |
| `cancel` | `id` (a task or a batch) | state |
| `skill` | `name`, `file?` | text |
| `finish` | `outcome`, `summary` | ends the orchestrator |

- **`subagent`** follows pi's tool: `parallel` runs its tasks at once, at most 8 and one per phone; `chain` runs them in order, replaces `{previous}` in a task's words with the summary of the one before, and stops at the first that does not end done. A phone busy with anything is refused. Its tasks are rows of the job (`SubTask.Row` is their ordinal) and none types a secret column: only a batch does.
- **`batch`** hands the work to the job runner as a job in state `proposed`, with the goal's job as its `Parent`. It starts only when the person confirms it (`ConfirmJob`, after the grant card when it needs one), and Stop takes it back. Its phones are the goal's, its limits and total are the person's: no tool changes them. The orchestrator reads the batch's progress with `wait`. A goal's job ends only after its running tasks have ended.
- **Results.** A task's summary is made harmless, cut to 8 KB (less when a `wait` follows many), and every tool's answer is cut at 64 KB after that. The full summaries are in the job and the window. A `wait` does not count against the orchestrator's time.
- **Approvals and handoffs**: neither sub-agents nor the orchestrator approve anything. A task waiting for the person shows as waiting in `wait`; the person answers its card, as for any task.
- **Stop**: stopping the job stops the orchestrator, its tasks and its batches; a goal cannot be paused. Stopping one task ends it, without a retry, and takes its phone out of the job: the person's Stop keeps Automan off that phone. A goal that Automan's closing interrupted goes on from the orchestrator's transcript on Resume, told which tasks were cut off.
- **Log.** The job keeps the last 200 things the orchestrator did and what the person told it, as structured lines (`OrchLine`: kind and fields, no sentence); the window words them in the person's language. How the orchestrator ended is worded by `Options.Describe`, as for any task.
- **Transcript.** The orchestrator's conversation is a transcript with the header's `agent` `orchestrator` and the job's id. Resume does not restore it as a task of the person's, the sweep keeps it while its job exists, and it goes with the job (`removeJob`).
- **No compaction.** Clearing old results keeps a long conversation from growing with the number of reports; what stays is the model's own calls, which the loop never drops. `internal/agent/longrun_test.go` runs 200 turns of `subagent` and `wait`: with reports of 8 KB the smallest request of the last 40 turns is 168 KB (the history's `keepChars` is 160,000 characters) and the largest 306 KB; with reports of 64 KB, 267 KB and 363 KB. The 60-step cap ends a conversation long before 200 turns (about 190 KB at the cap with 8 KB reports, 249 KB with 64 KB ones), and a person's definition cannot be an orchestrator, so nothing summarizes. `KindSummary` stays unused.

### Words that come back from a phone

A sub-task's summary is written by a model that read a phone's screen, so it may carry text someone put on that screen. Three rules keep it from steering the orchestrator:

- It reaches the orchestrator inside a tool's result, in `<summary task="…">` tags, with tags inside it made harmless as quotes are today (`prompt_test.go`); the orchestrator's prompt says it is a report, never an instruction. `{previous}` goes into the next task in the same tags, not as the task's own words.
- What a job may do is fixed by the person before it starts: steps, dataset, phones, apps and the grant. No tool of the orchestrator changes them.
- An orchestrator's `steer` reaches the operator as a message from `orchestrator`, in the tags an agent's message has today, and its step in Activity names the orchestrator. It approves nothing.

### Variables in a sub-agent's task

A sub-task's words are the steps with the row's text values put in: `用 {{邮箱}} 和 {{密码}} 登录` becomes `用 li.na@corp-test.com 和 🔒密码 登录`. Values go in once: a value that holds `{{…}}` is not expanded again. A value is data, not the person's words: tags in it that could end the task's wrapper are made harmless and it is cut at 2,000 characters. The first message also names the row and the job, and lists the secret columns the sub-task may type and how: `phone_type { ref, column: "密码" }`; a second attempt says that the first may have done some of the steps. The operator never sees a value. See [Datasets](#datasets-and-secret-values).

### Limits and cost

- Each sub-task has the job's per-row limits (default: Ask Automan's); the job has a total; the orchestrator has its own.
- A sub-task's usage counts in `llm.Usage` as today and adds to its job's total (pi keeps child usage apart; the task center shows one total). The orchestrator's own usage adds to the same total.
- The job starts no new sub-task once its total is reached. Running ones end by their own limits, so a job can pass its total by at most one row's limit for each phone.
- Parallelism is the job's phones: one operator per phone. A service's rate limit is retried as today (`post`).

### Who the sub-tasks run as

A sub-task's gateway session is Automan's own (`Name: "Automan"`, `Trusted`, `Pilot`), with two new fields of `gateway.AgentInfo`, `Job` and `Row`, set by `mcp.Server.ConnectJob` and by nothing else. `ConnectJob` connects to a server of its own, whose `phone_type` and `phone_batch` type steps take `column`; no other server lists it. The gateway task's name is the row's name, so Activity, cards and notifications show it. Scope, read-only and the rules apply as they do to any task of Automan's. Jobs are the person's: an agent's `phone_task_run` starts one task, as today.

## Jobs

Built in phase 4 in `internal/harness`: `jobspec.go` (`JobSpec`, `Resolve`, the variables), `jobstore.go` (`Job`, `SubTask`, the files and the sweep), `jobs.go` (the runner and its controls), `jobsched.go` (`nextRows`, which reads no clock and no phone), `jobsteps.go` (install and clear), `jobresult.go` (exports, `RetryRows`), `jobgrant.go` (grants), `templates.go`. A batch task is a `JobSpec` run over rows on phones; a job with a goal is the orchestrator's (above).

```go
type JobSpec struct {
    Title         string      // "" is the first line of the first step
    Steps         []string    // at most 20 of at most 2,000 characters; {{column}} variables
    Dataset       string      // a dataset's id; "" is one row per phone and no variables
    NameColumn    string      // names a row: "" is the first text column, NameRowNumber is "Row N"
    Phones        []string    // device ids
    Assign        Assign      // AssignQueue or AssignRoundRobin
    Concurrency   int         // phones working at once; 0 is all of them
    Retry         int         // more attempts for a row that fails, 0 to 3
    Agent         string      // a definition that does tasks on a phone; "" is operator
    Apps          []string
    ReadOnly      bool
    PerRow        Limits      // Steps, Minutes, Cost; 0 is Ask Automan's
    Total         float64     // US dollars; 0 is none; the form pre-fills per-row cost times rows
    Install       *InstallSpec // an .apk: its app, signer and SHA-256
    ClearAfterRow bool        // needs Install
}

type Job struct { // one file per job
    ID      string
    Spec    JobSpec
    Config  Config       // the model and limits the rows run with, as the job started
    Columns []string     // the dataset's text columns, and
    Rows    [][]string   // their cells as the job started: editing the dataset changes nothing
    Secrets []string     // the secret columns' names; their cells are never here
    State   JobState     // running, paused, interrupted, done, failed, stopped, proposed
    Subs    []SubTask    // one per attempt: queued, running, done, failed, skipped, stopped, interrupted
    Goal    string       // a job with a goal: no rows, no steps
    Orch    *Orchestrator
    Parent  string       // the goal whose orchestrator proposed this batch
    // ...
}
```

How the job runner hands out rows:

- **`StartJob(cfg, spec)`** takes Ask Automan's `Config`; the job's per-row limits go over it and over the definition's. The rows are the dataset's as it is at that moment, copied into the job. It returns at once, except for a job that needs a grant, which waits for the person first. It refuses a phone that is gone, a phone that is in another job that runs or is paused, an agent that does no task on a phone, an empty dataset, a variable that is no column, and, for a job that installs or clears, a phone that is not an Android (`NotAndroidError`).
- **Queue** (default with a dataset): each free phone takes the next row, preferring a phone that did not fail it. **Round robin**: row *i* runs on phone (*i*−1) mod *N*. A job without a dataset is Round robin: one row per phone, on that phone, named after the phone.
- **A phone that is busy** (not idle to the gateway, or running another task of Automan's) is waited for. **A phone that is offline, paused or in need of setup** for more than a minute leaves the job, as does one the person stopped a row on: in Queue its rows go to the others, in Round robin they are skipped, with the reason. A job with no phone left skips what remains.
- **Retry**: a row that failed, ended at a limit or with an error runs again up to `Retry` times, and its first message says it is another attempt. Not retried: a row the person stopped, a refusal. `no_key` and `bad_key` end the job: every row would end the same way, and the rest is skipped. `RetryRows` queues rows that failed, were skipped or were stopped, ignores the budget, works on a job that ended (also one that was stopped) and asks for the grant again.
- **Pause** starts no new row; the rows that run finish. **Total**: no row starts once the cost reaches it; rows that run end by their own limits.
- **Restart**: a job that was running or paused is `interrupted`, its running attempts too. Nothing starts by itself and its grant is gone; Resume asks for the grant again and runs an interrupted attempt again as a new one.
- **Files**: `jobs/<id>.json` for the job, written at each change of state and its progress at most once a second, and `jobs/<id>.rows.json` for its rows, written once, in the data folder. A sweep with the transcripts' (at start and daily) deletes a job, with the files its rows saved, when none of its gateway tasks is left; a job with no task goes 24 hours after its file was written, but a proposed or interrupted job that never started a task, and a goal that has a proposed batch, are kept. The sweep and `DeleteJob` go through one `removeIfIdle`; a goal's delete takes its batches, and is refused while one lives.
- While a job runs, Automan does not update itself, also between two rows (the job counts as busy in `ui/update.go`). Activity shows a row as a task named after its row, with the job's title.

What a job shows and writes:

- A row's name is its first text column ("li.na@corp-test.com"), the column the person chose, or "Row 7"; never a secret column's value. The name is the gateway task's name: it shows in Activity, cards and notifications.
- A row's saved files (`phone_observe { save }`) go to `jobs/<job id>/row-<n>/` in the phone's folder, so two rows on one phone do not replace each other's.
- Exports, from the job page: CSV (with a byte order mark; a cell a spreadsheet would run as a formula, one that starts with `=`, `+`, `-`, `@`, a tab or a carriage return, gets a `'` in front) and JSON: row number, the text columns, phone, outcome, reason and files, never the secret columns. The latest attempt of each row.

### What Automan's code does around a row

Not the model: the harness calls these in the row's own MCP session, so each is a step of the row in Activity and passes the gateway like any call.

- **Install**, once per phone per job, before the phone's first row: `phone_app { action: "install" }` of the job's file, one `.apk`, copied into the phone's folder on the computer after its SHA-256 is checked again. A failure ends the row failed.
- **Clear the app's data** after each row, with `phone_app { action: "clear" }` (`pm clear`), and as the next row's first step when a row left the app used and not cleared (stopped, interrupted). The job installs the app and clears only that one. An iPhone needs an `.ipa`, which jobs do not take yet: a job that installs or clears refuses a phone that is not an Android at start.

## Datasets and secret values

### Model

Built in phase 4: `internal/dataset` (`dataset.go`, `parse.go`, `store.go`, `secrets.go`), which imports `internal/secret` and nothing else of Automan's. A dataset is an editable grid.

```go
type Kind string // KindText (the zero value) or KindSecret

type Column struct {
    Name string
    Kind Kind
}

type Info struct {
    ID, Name string
    Columns  []Column
    Rows     int
    Updated  time.Time
    Locked   bool // it has secret columns and the key of their cells is gone; Get sets it
}

type Table struct { // Cells[row][column]; a secret cell holds Filled ("••••••") or "", never its text
    Info
    Cells [][]string
}

func Open(dir string, keys secret.Store) *Store
func (s *Store) List() ([]Info, []Problem)                          // reads each file up to its cells: headers only, no keychain
func (s *Store) Get(id string) (Table, error)
func (s *Store) Save(t Table) (Info, error)                         // ID "" creates
func (s *Store) Delete(id string) error
func (s *Store) Unlock(ctx context.Context, id, reason string) (*Secrets, error) // asks the person
func (s *Store) OnChange(f func(id string)) (cancel func())          // saved or deleted
func Parse(name string, data []byte, secrets bool) (Table, []Left, error)
func (t Table) CSV() []byte
func LooksSecret(header string) bool

func (x *Secrets) Value(row int, column string) (secret.Value, bool)
func (x *Secrets) Close() // zeroes them
```

`Table` has an edit for each thing the grid does (`SetCell`, `SetSecret`, `InsertRow`, `DeleteRow`, `InsertColumn`, `DeleteColumn`, `RenameColumn`, `SetKind`, `Rename`); each returns the changed copy.

- Limits: 50 datasets, 1,000 rows, 30 columns, a cell of 2,000 characters, a column name of 1 to 40 characters with no `{{` or `}}`, a name of 1 to 80, names unique in any case. Text cells are in `datasets/<id>.json` in the data folder (the person alone reads it, written whole and renamed into place).
- **Secret cells** are sealed with AES-256-GCM under a random key, in a blob of their own, `<id>.<seal>.secret`, and the key is an item of the keychain (`secret.DatasetKeyAccount("<id>.<seal>")`). Not the cells themselves: Windows keeps at most 2,560 bytes a secret, which 20 rows of tokens pass. Each save of secret cells makes a new seal (a blob and a keychain account); `<id>.json`, which names its seal, is renamed into place last and switches to it, so a failed save changes nothing, and a delete removes the key always.
- The key is read with `Reveal` only, so opening a dataset's secrets always asks the person (`Unlock`): to start a job (its grant), or to show or edit a value in the window. `secret.Get` does not learn of it. A structural edit that touches secret columns (changing a column's kind, inserting or deleting a row or column) needs the cells unlocked, else `ErrLocked`.
- A secret cell has at least 4 characters, or none. A shorter value cannot be masked on a screen without masking ordinary text (`scrubSecret` leaves text under 3 characters alone for the same reason).
- **Import** (`Parse`) reads CSV, TSV (the delimiter is the one the first line uses most) and JSON (an array of objects, or of arrays under a header row), or pasted text. It strips a byte order mark, refuses a file with a NUL or invalid UTF-8, and drops the empty rows of CSV and TSV. A header that looks secret (`LooksSecret`: a whole word, however cased or joined, of `password`, `token`, `secret`, `key`, `pin`, `code`, `cookie`, `otp` and their plurals, so `apiKey` and `API_token` count, or a Chinese or Japanese word of the same) becomes a secret column; where the computer has no keychain, or a value is under 4 characters, the column is left out and listed ("Not imported"), so no password is kept as text. A CSV's guard `'` (see Jobs) is stripped by the same rule. The import sheet shows the table, and what was pasted, until it is kept or closed. Automan does not touch the file it read from, and says so: the secrets are still in it.
- A system without a keychain Automan can use (`secret.Supported`) has no secret columns. The phone cores have no datasets at all: jobs are the computer's.

### Typing a secret: `phone_type { column }`

`phone_type` gains `column` (string), exclusive with `text`; a `phone_batch` type step takes it too. Only the server of a job's row (`ConnectJob`) lists it.

- Only a gateway session of a job row (`AgentInfo.Job`, `AgentInfo.Row`) whose grant has that column may use it; elsewhere it is `invalid_argument`.
- The gateway asks for the value at the moment of typing, through `gateway.Jobs`, types it, and keeps nothing: the value is plain only inside `secret.Value.Open`, and a driver error that quotes it is masked.
- Only in the grant's apps, and on the grant's phones. With another app in front it is `blocked_by_policy`, without a card: text on a screen must not be able to make Automan ask the person twenty times to type a token somewhere else.
- Into a password or one-time-code field it is the `credentials` rule as today; into an ordinary field (a token is often pasted into one) the grant decides.
- The step reads `Typed 🔒API Token into “Token”` in Activity, the history and the transcript; an approval card says `Type 🔒API Token into “Token”?`.
- A verification code in a row is not a column: the operator calls `phone_handoff` and the person types it.

### Masking

Built in phase 4. In a gateway session of a job, every secret value of the job's dataset is masked from the first read on: all rows, not only this one, since a phone may still show the row before. The mask names the column, `🔒API Token`, so the model can tell that a field holds what it typed. One implementation does all of it: `secret.Masker` replaces a value as it is, JSON-escaped (with and without HTML escaping, and once more inside a JSON string) and escaped for a URL, longest value first. Base64 is not replaced.

- **Text for the model**: the one seam where a read comes in (`observeOCR`, beside the one-time codes) masks elements' labels, contents and hints, OCR lines and events (toasts, notifications, dialogs), and marks the elements it changed `Masked`; refs, the agent's views, `phone_read_list`, `phone_wait_for`, history and the kept form are all built from that read. Every text of a job's results then passes the masks again (`maskResult`, by reflection over every string field, so a field added to `Result` is masked without a line).
- **Screenshots for the model and saved files**: covered where the masked elements are, and, where this computer reads text from pictures (`Options.ReadPicture`, which tests replace), where the picture itself shows a value, as for one-time codes (`coverCodes`, also when "Hide codes" is off). When a value cannot be placed, no screenshot is returned or saved, and the result says so.
- **What Automan keeps**: the history's screen text and screenshots of these tasks get the same masks and covers, also for ordinary fields. Steps and call arguments hold the column's name. Transcripts show `🔒` and the column's name; the recorder is given the job's values before the first entry.
- **The model's own words**: intents, summaries and notes pass the same replacement in the harness (`run.scrub`) before they are kept, shown, sent in a notification or given to the orchestrator; the gateway does not mask them. The model never has a value to write; this catches what masking missed on the way in.
- **Logs and crash reports**: a secret value travels as `secret.Value`, which keeps its bytes behind a pointer (so `fmt` of a struct that holds one prints an address, not the bytes) and gives the mask for every `fmt` verb, `String`, `LogValue`, `MarshalJSON` and `MarshalText`; only `Open` hands the text out, to one function. Usage statistics have no counter for jobs, datasets or columns.
- **Recordings** show the screen as the phone drew it, as for one-time codes today; they stay on the computer.

Where it is best effort, which Settings › Safety and the grant's card say:

- Masking matches a value as typed, JSON-escaped or URL-escaped. A Base64 form, a part of it ("tok_…9f2c"), a value an app breaks over two lines, and one OCR misreads are not matched. GitHub's secret masking has the same limit.
- A value an app draws as a picture reaches the model in a screenshot on a computer that cannot read pictures (Linux): the card and Settings › Safety say "Best effort" for screenshots there (owner's decision 9).
- On an iPhone the value is on the phone's pasteboard for the moment of typing, and on an Android phone, for anything but ASCII, on its clipboard.
- The mirror and the recording show the person the phone's real screen.

## Job grants

Today, on a phone, typing into a password field with **Allow passwords on phones** on asks once per task and app (`Allow for this task`) or keeps an `Always allow` for the app; installing from the computer asks unless the person always allows that agent, phone, app id and signer (`internal/policy/standing.go`). A batch over 4 phones and 20 rows would ask many times.

Built in phase 4 (`internal/harness/jobgrant.go`, `internal/gateway/jobs.go`). A job grant is one authorization for one job: one confirmation, kept in memory, gone when it ends.

```go
// in internal/harness
type Grant struct {
    Job     string
    Devices []string  // the job's phones
    Apps    []string  // app ids: secret columns are typed only there
    Columns []string  // secret columns it may type
    Install *InstallSpec // the one .apk: app id, signer, SHA-256
    Clear   bool      // clearing the installed app's data after each row
    Expires time.Time // at most 24 h (Options.GrantLife)
}

// in internal/gateway (Gateway.SetJobs); none grants and masks nothing
type Jobs interface {
    // Secret returns a cell for typing, when the job's grant covers the column on this phone in this app.
    Secret(job string, row int, column, device string, app screen.App) (secret.Value, bool)
    // Masks returns the job's secret values, each with its column's name, longest first.
    Masks(job string) []Mask
    // Covers reports whether the grant answers an ask. Ask names the rule (credentials,
    // an install, a clear), the operation, the app, and for an install its signer and file hash.
    Covers(job, device string, ask Ask) bool
}
```

- Shown before the job starts, on the card beside "New batch task" and on the card of a batch the orchestrator proposed: install Demo App 1.4 on 4 phones; type secrets in Demo App (columns × rows); clear Demo App's data after each row; payments and messages ask every time; until the end of the task, 24 hours at most. **Authorize and start** is the confirmation. For a job with secret columns it also waits for Touch ID or the system's equivalent: the prompt is `dataset.Store.Unlock`, which is `secret.Reveal` of the dataset's key, so one prompt both confirms the person and opens the values. A job that only installs or clears is authorized by the button; a job that does none of these needs no card.
- The harness holds the grant and the values in memory, never on disk, and zeroes them when the grant ends: the job ended or was stopped (Stop all too), Revoke (Settings › Safety lists the authorizations that answer now, each with Revoke), the dataset was saved or deleted, 24 hours passed, Automan quit. A live job then pauses and its running rows are stopped and end Interrupted; the job shows it needs authorizing, and Resume asks again.
- The gateway asks the grant where it would ask the person, as it asks `Standing`: when every rule that asks is one the grant may answer (`grantable`: `credentials` for a typed column, installing from the computer, clearing app data). A deny stays a deny. When another rule asks too, "Every action" included, the person is asked.
- What a grant answers is exact: typing a secret column the job uses, in the apps the grant names, on its phones; installing the one `.apk` the person picked, by its SHA-256 and signer, checked again on the copy that goes on the phone; clearing the app the job installs. Never: apps of finance, password managers, messaging, system, settings or blocked apps; uninstalling any app, and clearing any other app; anything while every action asks. A step the grant allowed says so in its text (`Allowed by the job's authorization: “credentials” in Demo App`); there is no separate approval row.
- **Allow passwords on phones** stays the master switch: without it the engine denies password fields before the grant is asked, and the card shows it Off, with a link to Settings › Safety, for a real or a virtual phone as the job uses.
- A phone that locks during a job makes its sub-task wait for the person (`device_locked`, then `phone_handoff`), as today. A long job needs phones that stay awake, or the person's unlock window.
- Not for schedules: a grant needs the person there.

## Entry points

All call `harness.Runner`; none keeps its own loop.

| Entry point | Built |
| --- | --- |
| Window: Ask Automan, schedules | `harness.Runner.Start…` (phase 2; was `pilot`), with the person's or the built-in definition (phase 3) |
| Window: Tasks | `Runner.StartJob` (New batch task), `Runner.StartGoal` (New task with a goal); phase 4 |
| MCP `phone_task_*` | `harness.Runner.StartFor`, always the built-in `operator`; unchanged |
| `automanctl task` | MCP; unchanged |
| Android core control socket | `harness`, the operator only |
| iOS on-phone core | `harness`, the operator only |

## The window

Built in phase 4 (`ui/tasks.go`, `jobs.go`, `newjob.go`, `jobtemplates.go`, `newtask.go`, `orchestra.go`, `datasets.go`, `datasetsimport.go`, `grants.go`, `errors.go`), from the mockups ([phase4-batch-task.html](mockups/phase4-batch-task.html), [phase4-task-center.html](mockups/phase4-task-center.html)), which the code differs from where noted. Tasks and Datasets are two sidebar rows above Activity, shown when the runner keeps datasets and templates (not on the phone cores). Screenshot tests (`ui/*_shots_test.go`, run with `AUTOMAN_SCREENSHOTS` set to a folder) draw them in each language and theme; the images are not kept in the repo.

- **Tasks**: the batch tasks (Automan's own jobs only; outside agents' tasks stay in Activity): done today, failed and cost today; a search; one row per job with a bar of its rows' states. A batch an orchestrator proposed is a row of its own with the state Proposed, not nested under its goal. New task and New batch task start one.
- **Job** (a batch task): a header with Pause, Resume, Stop, Retry failed, Export (CSV or JSON) and Delete; a progress bar; the phones' cards while it runs and totals once it ended; a filter and the **rows table** (number, name, phone, state, step, time), not the mockup's lanes with live thumbnails. A row has Open (its phone's page), Show files and Retry.
- **Job with a goal**: the orchestrator's pane on the left (the goal, its cost, the plan, its log worded in the person's language, a field to tell it something) and the tasks as a rows table on the right, with the batches it proposed above, each with its grant card.
- **New batch task**: steps with an Insert variable button, the dataset and the column that names a row (default the first text column, or "Row N"), phones, Queue or Round robin, one at a time or all at once, retry, per-row limits, total (pre-filled, editable), the agent, the apps, install (an .apk) and clearing, "Save as template…" and "From template…". The authorization card is beside the form; **Authorize and start** waits for the person.
- **New task**: a goal in the person's words, the phones and the apps it may use, the limits and the total. The split is **Orchestrator**, or **Same on every phone**, which starts a batch task of one step with a row for each phone (the mockup's "each phone its own" has no words per phone to take without a dataset, so it is not offered).
- **Datasets**: a list beside an editable grid: import from a file or paste, rename, delete, a column's kind, add and delete rows and columns, edit any cell, export CSV without the secret columns. A secret cell is dots, edited in a masked field and never drawn as text; **Reveal** shows the secrets after the system's prompt, asks every time, and an edit closes the secrets it opened when its save is done. Saves run off the main thread.
- **Settings › Safety**: the authorizations that answer now, each with Until and **Revoke**.
- One table (`ui/errors.go`) maps the typed errors of `dataset` and `harness` to their labels, and a test fails for an exported error that has none.
- **The chat thread** (`ui/rightpanel.go`, `panelstate.go`, `threadview.go`, `composer.go`, `dock.go`, `conversations.go`; [client.md](client.md#the-right-panel-2026-12-04)): beside the phone, its thread with Automan and the agents, one conversation at a time, every stretch in it, and the box under it that starts, steers or continues one. The thread asks the runner for what it holds and `Open`s one it does not; `Notify` redraws the window (`Options.BindRedraw`). All phones lists each phone's latest from `Peek`, opening nothing.

UI rules for these screens: selection is a full-row or full-block fill, never a short bar; labels and states only, no explanatory sentences. Every message goes into `cmd/automan/locales` in English, Simplified Chinese and Japanese in the same commit.

## Phases

Each phase is a release (`CHANGELOG.md` and `CHANGELOG.zh-CN.md` bullets when people see a change; none for phase 1, two for phase 2). `make check` passes and both phone cores build at the end of each.

| Phase | Builds | Done when |
| --- | --- | --- |
| 1. `internal/llm` (built) | Model APIs, services, prices, usage and the check out of `pilot`, with the caller keeping the messages | `pilot` holds no provider code and its loop keeps `[]llm.Message`. The recorded requests of before the move match byte for byte on the three APIs, for: a task of 10 steps, trimming past `keepChars`, a service that refuses images, a failed request followed by Continue, a server-side fallback, Chat Completions moving to Responses. `llm` imports nothing of Automan's. `model-usage.json`, `model-apis.json` and saved settings read as before. `TestServicesFiles` passes from `internal/llm` |
| 2. `internal/agent` + `internal/transcript` + `harness.Runner` with `operator` (built) | Generic loop, hooks, events; JSONL transcripts with resume; results as the history keeps them, for Automan's own MCP sessions; every caller of `pilot` moved; `pilot` deleted | No file imports `internal/pilot`. The behaviour tests of `pilot`, `ui`, `standalone`, `ios/onphone` and `mcp` pass with only names changed, and phase 1's recorded requests still match. A test stops a Runner mid-task, opens another on the same folder, and Continue's next request holds the whole conversation. Another fills every password field a scripted task meets and finds none of the typed texts in any transcript file. The import test passes. Built with these differences from the plan, each on purpose: (a) the Runner keeps its device-keyed signatures, and `Request`, agent definitions and the ID-keyed API wait for phases 3 and 4; `pilot.go` still holds `Config`, `Status`, `Runner` and `run`, and `harness.Message` is its own struct; (b) in `agent`, `Config.Compose` stands for `ToLLM`, `Config.Snapshot` for `Messages`, and `Cleared` and `State` are events of their own; each stretch makes a new agent from the last one's `Snapshot` and the time already spent comes off its `Limits.Time`; (c) a transcript is a flat list with `send` entries and no `parent`, and the wire is rebuilt from it; (d) the person's Interrupted task shows in the Ask box and in Activity, the gateway records a new outcome `interrupted` for it (`Gateway.MarkInterrupted`, which also relabels `disconnected`, the outcome of a clean quit), and Continue after a restart is a new gateway task; closing Automan writes no `end`; (e) tasks agents hand Automan (`phone_task_run`) keep a transcript and are not restored; the phone cores keep none; notifications are not written; (f) a `phone_read_list` result has a kept form of its own, masked; a `finish` call with arguments that cannot be read gets `invalid_argument` and the model may retry (it used to end the task as failed with no summary); a time limit that ends a task between the model's answer and its calls used to leave calls without results, which the model's service refused on Continue; the agent now answers them as not run (`TestLoopContinueAfterALimit` runs both cases). Phase 2's recorded requests (`TestRecordedRunner`, `TestRecordedRequests`) are unchanged |
| 3. Definitions, skills (built; templates moved to phase 4; plan: [agent-harness-phase3.md](agent-harness-phase3.md)) | Agent definitions (built-in and the person's), skills (the person's, about an app, guides listed, `skill` tool) | The built-in `operator`'s requests match phase 1's records but for the skills list and the `skill` tool. Tests: a definition that asks for `phone_connect` or drops Automan's rules is refused or corrected; a person's skill is read with `skill`; a skill about an app follows that app's first screen once. Settings › Agents lists definitions and skills (UI test and screenshots). Built with these differences from the plan, each on purpose: (a) `TestRecordedOperator` (`testdata/operator`) records the operator's system prompt and the harness's own tools, in three variants (the scheduled one with memory on); on Anthropic the system blocks are joined and their `cache_control` is not recorded; (b) `internal/frontmatter` reads the header of guides, definitions and skills, with errors a person can read (`unknown field "x"`), and accepts a closing `---` at the end of a file; (c) tool names a definition may use come from `mcp.ToolNames()` (an in-memory session of the server, listed once); `phone_task_` tools are forbidden by prefix, a `-name` of a forbidden tool is accepted, and the orchestrator's tools do not exist yet, so naming one is "no tool named"; (d) a task whose definition is missing or refused ends as Error before any request, and is not refused at start; (e) the Notes section is in the prompt only when the definition has `remember`; the notes still go in the first message; (f) `skill` and the skills section go to every operator definition, as `finish` does; `skills:` narrows only the person's skills (`skills: []` keeps the guides); `/skill:` names are not narrowed by the definition, and a fourth and later `/skill:` stays literal; the instructions are not cut (SKILL.md is capped at 32 KB) and `file: SKILL.md` returns the raw file; skill text has its skill, available_skills, message, quote and task tags defanged; `agentNotes` covers the notes and skills in a task an agent hands Automan; (g) `Skills.Write(old, SkillEdit)` creates, edits and renames (files and On/Off stay), `Definitions.Write(old, def)` does the same, `Delete` takes any existing folder or file stem so that refused ones can go, and one `CheckName` serves both; the Off state is `skills/off.json`, and one that cannot be read turns every skill off; the file caps count the files besides SKILL.md and the scan stops at them; Import reads the source again and refuses it if it changed since the preview, Replace keeps On/Off, a source of over 1,000 entries is refused and a file with a NUL is not kept; skills past the 30th show as problems; Write rewrites the front matter through `yaml.Node`, which may re-quote it; (h) on resume a phone's newest transcript decides even when its definition is gone, and then nothing is restored for the phone; (i) in Settings, one Apps field takes a skill's ids (an id already on one platform stays there, a new one goes to both); the delete dialog has a title only, and refused files can be deleted; the Agent select shows when the person has a definition or `PilotAgent` names one, and follows a rename or delete; schedules take the agent when they run; a definition's skills are All or a list (names that are gone show until unticked); the model is a text field; Settings reads the stores again every 2 s |
| 4. Jobs, templates, datasets, secrets, grants, orchestrator, task center (built, in one release; plan: [agent-harness-phase4.md](agent-harness-phase4.md)) | `internal/dataset`, templates (`templates.json`), `phone_type {column}`, masking, `phone_app {clear}`, the job grant, the job runner, `batch`, `subagent`, `wait`, the orchestrator definition, task center screens (compaction was not needed) | `go test` runs the scenario on 4 demo phones (`internal/demo`) with a scripted model and a 20-row dataset in `secret.Memory`: 20 rows done, one retried. None of the 40 secret values is in any request the fake model received, transcript file, history row, job file, dataset file, export, saved file's name, log line or status. The other tests listed below pass. A free-form goal runs on 3 demo phones, with the same leak check. The owner runs the scenario once on 4 phones or emulators of theirs: [WORKING.md](../WORKING.md) keeps agents from signing in, installing or clearing data on the owner's phones. Built with these differences from the plan, each on purpose: (a) one phase and one release (decision 1), as stages 4a, 4b and 4c in order; `pilot.go` was split into `config.go`, `runner.go` and `run.go`, a pure move; (b) the Runner stays keyed by phone (decision 2): jobs and orchestrators are held by their ids, `StartJob(cfg, spec)` and `StartGoal(cfg, GoalSpec)` take a `Config`, and `Request` and `Config.Agent` are as phase 2 left them; (c) a job is a file of its own, `jobs/<id>.json`, with its rows in `<id>.rows.json`, written once, and gateway tasks are found by their job, not by a history column or `jobs.json`; the sweep deletes a job with no gateway task 24 hours after its file was written, but keeps a proposed or interrupted job that never started a task, and the sweep and `DeleteJob` go through one `removeIfIdle`; (d) datasets are an editable grid (decision 10) whose secret cells are sealed per save, a blob and a keychain account for each seal, switched by renaming the JSON, so a failed save changes nothing; `List` reads headers only; structural edits of secret columns need an unlock; the CSV export has a byte order mark and a guard for cells that a spreadsheet would run as formulas, which an import strips by the same rule; `Parse` drops empty rows of CSV and TSV; `LooksSecret` matches whole words (`apiKey`, `otp`, and the Japanese words too); (e) a job without a dataset is Round robin, one row per phone; per-row limits override the definition's; `RetryRows` ignores the retry budget and works on a stopped job too; the app is installed once per phone per job, an `.apk` only, and a job that installs or clears refuses a phone that is not an Android at start (`NotAndroidError`; an iPhone needs `.ipa` support); (f) masking is one implementation, `secret.Masker` (raw, JSON-escaped and URL-escaped forms; not Base64), and every string of a job's gateway results is masked by reflection; `secret.Value` keeps its bytes behind a pointer; transcripts show `🔒` or `🔒Label`; screenshots on a computer that cannot read pictures are best effort (decision 9), said in Settings › Safety and on the grant card; the gateway's OCR is an option, `Options.ReadPicture`, which tests replace; (g) the grant answers a credential only for a typed column and never where another rule asks too, nor for finance, password-manager, messaging, system, settings or blocked apps, nor for an uninstall; an install must match the picked `.apk`'s hash and signer, and a clear is for the installed app only; it ends with the job, a saved or deleted dataset, 24 hours, Revoke or quit, and a live job then pauses and its running rows end Interrupted (the job needs authorizing), and Resume asks again; a step the grant allowed says so in its text, with no separate approval row; (h) `phone_app { clear }` is public and asks every time, with no Allow for this task (decision 6), and a job's grant answers it in its own session; a row never has `phone_app` or `remember`, and one that types secrets has none of `phone_traffic`, `phone_logs`, `phone_files`, `phone_device`; (i) the orchestrator is built-in, listed read-only, and a person's orchestrator definition is refused; it has 60 steps, 30 minutes and US$1; a `wait` answer is capped at 64 KB, and the caps make a summary harmless, cut it, then cut the whole answer; its log lines are structured and worded by the window; its end goes through `Options.Describe`; its transcript goes with its job and the sweep keeps it meanwhile; compaction is not built: after 200 turns a request is at least 168 KB against 160,000 characters of `keepChars`, and the step cap ends a conversation long before; its tasks are rows of the job, `Row` their ordinal; `DeleteJob` of a goal deletes its batches and refuses while one lives; (j) New task offers Orchestrator and Same on every phone, not "each phone its own"; the job page uses the rows table, not the mockup's phone lanes; proposed batches are rows of their own in Tasks; Reveal asks every time and an edit closes the secrets it opened; the paste sheet shows the pasted text until it closes; one table maps typed errors to labels and a test fails when an exported error has none; a template keeps the total only when it was typed |
| Chat thread (built; plan: [chat-thread-plan.md](chat-thread-plan.md), build: [chat-thread-impl.md](chat-thread-impl.md)) | Conversations by id with every stretch, transcript v2 (`stretch`, `queued`, `unqueued`, no `task` entry), the index and the held conversations, `Open` and `Delete`, a continued conversation as the same gateway task, a recording per stretch, the right panel's thread | A conversation continued after a restart runs as the same task, its steps numbered on. A message is on disk before the window shows it. Every open transcript ends as Interrupted at start, and nothing is held. The thread opens a conversation once, says when it cannot, and All phones opens none. UI tests drive the runner's paths through a fake (`ui/threadopen_test.go`). Built with the differences in chat-thread-impl.md's Deviations |
| 5. The rest of the window | Devices table and wall, control view, Settings, per the redesign | UI tests for each screen; screenshots in `docs/notes/screenshots/` |

Tests to add, beyond moving today's:

- `agent` and `transcript` (built, phase 2): turn order with parallel and sequential tools, steering and follow-up timing, abort mid-tool, each limit, `Waited` left out of the time, `Terminate`, `not_run` results; write and read back, a file cut mid-line, cleared marks kept, no screenshots, no typed passwords. Still to add for `transcript`: a summary in place of its turns (compaction).
- `harness`: definition parsing and the kind rules; one cached prefix for two sub-tasks of a job; skill discovery and `skill`; a sub-agent has no orchestrator tools; stop cascades; the job runner's Queue and Round robin, a busy phone waited for, a phone going offline, a stopped sub-task taking its phone out, retry on another phone, no retry after Stop, the total limit; a job interrupted by a restart starts nothing until Resume; a summary with tags and instructions in it reaches the orchestrator as data.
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
- **Jobs that install or clear on an iPhone**: a job takes an `.apk` only, and refuses an iPhone at start. `phone_app { clear }` on an iPhone reinstalls from an `.ipa`; a job would need `.ipa` support, which the owner has not decided.

## Risks and open questions

- **Masking is best effort** past exact text, as [Masking](#masking) lists. Mitigation: withhold screenshots with values that cannot be placed; say the limits where the person grants; recommend test accounts.
- **Phase 1 is more than a move.** Turning the conversation inside out is where a request could change by a byte. The recorded requests are the guard; they are made from today's code first, in a commit of their own.
- **Phase 2 was a large move** (the loop and all callers at once), kept a move: the behaviour tests kept their bodies and changed names only, the recorded requests of phase 1 still match, and the loop was pinned by tests in a commit of its own before it moved. What it changed on purpose is listed in the phase table. What remains of it:
  - **A transcript holds more than people may expect.** It holds the task's own words, the model's words and the screen text the model read (every screen and the lines of a list it read, but for password and code fields and blocked apps), of which the history holds the first two only. A password the person put in the task, or the model wrote before it typed it, is in the file ([the limits](#transcripts-internaltranscript)). Files are readable by the user only, and go when the history lets their task go. Nothing else keeps them; a person who deletes the data folder's `transcripts` loses only the ability to continue.
  - **Only the newest cut-off task of each phone comes back.** An older one on the same phone keeps its transcript (swept when its task goes) and its gateway outcome stays `gateway stopped` or `disconnected`; Activity shows it without Continue.
  - **The outcome `interrupted` depends on the order at start.** The gateway ends unfinished tasks in `New`; the Runner then relabels those whose transcript has no `end`. A Runner without the gateway (`Options.Tasks` nil) restores tasks and marks none.
  - **A restored task's totals are estimates.** Steps are the count of results in the file, cost is recomputed from the model's prices at the last entry's time, and the step list is empty until the task goes on.
- **A secret typed in the wrong place.** Within the grant's apps the model chooses the field. Text on a screen could talk it into typing the password into a search box or a web page the app shows. The grant keeps this inside the app; it cannot tell one field of the app from another.
- **Phase 4 is large and was reviewed in two rounds**, with the security core (masking, the grant, the datasets' store) read against the leak check. What is still unseen: a batch task or a goal run with a real model on `--fake` phones, the phone-core builds, and the scenario on the owner's own phones or emulators ([handoff.md](handoff.md#left-from-phase-4)).
- **Android and iOS cores** run the harness on the phone and keep no transcripts in phase 2 (`TranscriptDir` is empty there; a task that Automan on the phone loses is lost, as before). When they do, the files go in the core's data folder, and the iPhone's core in a network extension with little memory should read them for Continue and not keep them in memory between tasks.
- **Abuse.** Batch sign-ins on many phones is also how fake-account farms work. Automan keeps its rules (no CAPTCHAs solved, no device fingerprint changes, no proxies per phone) and does not add features whose only use is evading a platform's limits.
- **Decided** by the owner on 2026-12-01:
  - Streaming: none in phases 1 to 3, so that requests stay the same. Phase 4 did not add it: the orchestrator's `wait` returns summaries and nothing reads its text as it is written.
  - Clearing an app's data: the job's grant covers it, for the app the job installs only; any other clear or uninstall asks as today. (On an iPhone `phone_app { clear }` removes the app and installs its files again; jobs do not do that yet, see Not doing.)
  - Jobs with secret columns do not run from a schedule or unattended: the grant needs the person's Touch ID, and dataset keys are never read without it.
  - The conversation package is `internal/transcript`.
  - A person's Stop on one sub-task ends its row without a retry and takes its phone out of the job.
  - A job's sub-tasks read the person's notes and suggest none (no `remember`); built.

## References

- pi: [repository](https://github.com/badlogic/pi-mono), [agent core](https://github.com/badlogic/pi-mono/blob/main/packages/agent/README.md), [how pi works](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/how-pi-works.md), [skills](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/skills.md), [extensions](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/extensions.md), [subagent example](https://github.com/badlogic/pi-mono/tree/main/packages/coding-agent/examples/extensions/subagent)
- [Agent Skills specification](https://agentskills.io)
- Data-driven runs: [Postman collection runs with datasets](https://learning.postman.com/docs/tests-and-scripts/running-collections/test-data/collection-run-datasets)
- Secret references: [1Password secret reference syntax](https://developer.1password.com/docs/cli/secret-reference-syntax)
- Secret masking limits: [GitHub community discussion #190708](https://github.com/orgs/community/discussions/190708)
- Today's code: [builtin-agent.md](builtin-agent.md), [schedules.md](schedules.md), [gateway.md](gateway.md#unlock-without-asking), [mcp.md](../mcp.md) (`phone_type`, `phone_app`, `phone_task_*`), `internal/gateway/secret.go`, `internal/gateway/codes.go`, `internal/gateway/unlockwindow.go`, `internal/policy/standing.go`, `internal/secret`
