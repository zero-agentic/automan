# Plan: the harness foundation

Status: approved 2026-12-04. The owner decided D1–D10 (§11); all as recommended but D10. Checked against `feat/chat-thread` at `05bf4b20` and the llm worktree at `58503b70`.

## 1. Goal

Make a generic AI foundation, `harness/`, in the same module. Other business code can build on it the way pi's packages build on each other. Automan's phone business stays outside it, in `internal/operator` (today's `internal/harness`).

Agreed with the owner:

- **Layout.** Top-level `harness/` with `ai`, `agent`, `session`, `runtime` and `skills`, laid out after pi's directories.
- **Rename.** `internal/harness` becomes `internal/operator`.
- **Import rule.** Nothing under `harness/` imports `internal/*`, `ui`, `cmd` or `guides`. One table test enforces this.
- **Port pi's code** where we have a counterpart. The code carries no attribution: no headers, no license files. pi is named in docs/notes only.
- **No compatibility code.** Automan is unreleased: no readers of old formats, no aliases, no interim shims.
- **Comments are short** and say what a thing is. No explanatory comments or copy.
- **No compatibility layers.** No fallbacks or migrations; obsolete paths are removed.
- **Order:**
  1. llm A1–A4 land.
  2. Mechanical move.
  3. Runtime extraction.
  4. llm A5+ and the UI.

References: pi `/tmp/ref/pi-mono` (TypeScript), golder `/tmp/ref/golder` (Go), both read-only.

## 2. Facts that shape the plan

Each fact below was checked in code. Where a source was wrong in the first draft, the correction is included.

| # | Fact | Evidence | Consequence |
|---|---|---|---|
| 1 | pi no longer has an API registry. A `Provider` carries its API implementation. | pi `packages/ai/src/index.ts:2`; `models.ts:158` `Provider`, `:1108` `createProvider`; `types.ts:333` `ProviderStreams` | `ai` holds the types and the `Models` collection. `ai/api` implements `ai.ProviderStreams`. `ai/providers` builds `Provider` values. No import cycle. |
| 2 | Stream A is building the registry pi dropped. | worktree `58503b70`; `internal/llm/api.go:1-57` ports pi `compat.ts` | Decision D1 |
| 3 | `Normalize`, `KeyOptional`, `Priced` and `Cost` are methods on `Model` that read the catalog. | `internal/llm/model.go:57-107`; about 60 non-test call sites, many through `Config` | Once the catalog sits in `ai/providers`, these cannot stay methods. gopls cannot make that change, so it is a redesign, not a move. |
| 4 | The phone apps' services file is Automan's, not the foundation's. | `ServicesFiles`, `genservices`, and the generated comment in `android/.../assets/model_services.json` and `ios/app/App/ModelServices.json`; also `android/.../ModelServicesTest.kt:12` | They move to the operator side, and the two JSON files are regenerated in the same commit. |
| 5 | Skills depend on `guides.All()` and front matter, and parse `yaml.Node` directly. | `internal/harness/skills.go:182`, `:693-737`; `skilltool.go:63,80,115`; front matter is also used by `guides/guides.go` and `definition.go` | `harness/frontmatter` exists. Reserved names and guide fallbacks are hooks. `skills` may import yaml. |
| 6 | The agent loop hard-codes Automan's message kinds. | `internal/agent/loop.go:125` (`KindNudge`), `:350` (`KindGuide`); `internal/transcript/entry.go:189` (fixed list) | The Automan kinds move to the operator, and `agent` gains `KindCustom` (pi `messages.ts` `CustomMessage`). |
| 7 | The orchestrator is a second user of the loop. | `internal/harness/orch.go:213-215` (`agent.New`, `newRecorder`) | It becomes an `AgentSession` with no phone (D10). |
| 8 | Jobs and the orchestrator share the Runner's lifecycle. | `jobs.go:582-595`, `:668`, `orch.go:133-139` (`closed`, `wg`, `ctx`, `mu`, `active`) | Whoever owns the registry owns these (D2). |
| 9 | Error texts reach people. | `ios/onphone/core.go:344` sends `err.Error()`; ui shows `AskErrSend(err.Error())`; `ErrBusy` and `ErrRead` are in `internal/harness/config.go:299,318`; there are 44 sentinels | Decision D6 |
| 10 | Transcript v2 exists only on this branch. | `main:internal/transcript/transcript.go:44` is `Version = 1` | The header format is free now and frozen after release (D4). |
| 11 | Six packages import `internal/golden` in tests. | `grep` | Decision D7 |
| 12 | Phone cores are `c-archive` and `c-shared`, not gomobile. | `ios/build.sh:56-57`, `scripts/androidcore.sh:33-36` | No export constraints. Binary size is unchanged by moves. |
| 13 | There is no hidden build coupling. | The only `go:generate` is `internal/llm/services.go:242`; the only `embed` is `internal/harness/definition.go:33`; no build-tagged file imports the moved packages; `../..` and `../apppkg` keep their depth | Moves are safe once the string references in fact 14 are handled. |
| 14 | Some string references to package paths are not rewritten by tools. | `internal/*/imports_test.go` allow lists; `ui/errors_test.go:27-46,113-121,134` | They are edited by hand in the commit that moves each package. |
| 15 | gopls refuses to rename a package already moved to its final directory, stops at one shadowing local per run, and ends with "no such file" after it rewrites. | reviewed on a copy with gopls v0.24.0 | See the procedure in §8. |
| 16 | `go test ./... -update` fails. The flag exists only in `internal/golden/golden.go:20`, and it rewrites goldens. | reviewed | Use plain `go test` and check that `testdata` has no diff. |
| 17 | `internal/agent` is a string prefix of `internal/agents`, which has 6 importers. | `grep` | Anchor sed on the closing quote. |
| 18 | `internal/providers` is Settings › Providers: the known services plus the ones the person adds, stored on disk. It imports only `llm`. | `internal/providers/providers.go:1-20` | It is pi's `model-registry.ts` plus `models-store.ts` (D5). |

## 3. Target layout

This layout follows the owner's answers to D1–D10.

```
harness/
  doc.go                  the layers, the import rules
  imports_test.go         the import table (§7)
  frontmatter/            pi coding-agent utils/frontmatter.ts
  golden/                 golden-file test helper (D7)
  ai/                     pi packages/ai/src: types, models (Models, Stream, Complete, calculateCost),
                          errors, overflow, event_stream, learned, clear, check
  ai/api/                 anthropic_messages, openai_completions(+_reasoning), openai_responses(+_shared),
                          transform_messages, json_request, error_body, models_list, route
  ai/providers/           all, <vendor>.go, <vendor>_models.go, keys, gencatalog/
  agent/                  pi packages/agent/src: agent, agent_loop, content/event/message/tool (topical files, D3)
  session/                pi coding-agent session-manager.ts: session file, entries, context (load), list, outline, inbox, cut
  runtime/                pi agent-session.ts: one conversation (AgentSession), persist, restore, model, inbox, usage log (D8)
  models/                 pi model-registry.ts + models-store.ts: known and added providers (D5)
  skills/                 pi coding-agent skills.ts: skills, the skill tool, /skill: expansion
internal/operator/        Automan: the registry of conversations (D2), phone tools, definitions, jobs,
                          orchestrator, redaction, guides, memories, schedules, templates
internal/operator/genservices/   the phone apps' services file (fact 4)
```

There is no `ai/utils`. pi exports `overflow` from its core index, so it is `ai/overflow.go`, and `error_body` is `ai/api/error_body.go`.

## 4. Destination tables

The rule: a file goes where its pi counterpart lives. File names follow pi's names in snake_case only where the file is a 1:1 counterpart. Topical files keep their names (D3).

### 4a. `internal/llm` to `harness/ai/...`

This table assumes the A3/A4 shape from D1.

| Today (after A3/A4) | Destination | pi source |
|---|---|---|
| content, message, event, model, usage, thinking types | `ai/types.go` (or topical files) | `src/types.ts` |
| `Models` collection, `Stream`/`Complete` dispatch, cost | `ai/models.go` | `models.ts` |
| `stream.go` event stream | `ai/event_stream.go` | `utils/event-stream.ts` |
| `services.go`, `catalog.go`, prices | `ai/providers/all.go`, `<vendor>.go`, `<vendor>_models.go`, `keys.go` | `providers/*.ts`, `models.generated.ts`, `env-api-keys.ts` |
| `anthropic.go` | `ai/api/anthropic_messages.go`; official-address rules in `ai/providers/anthropic.go` | `api/anthropic-messages.ts`, `providers/anthropic.ts` |
| `completions.go` | `ai/api/openai_completions.go`; `isOpenCode` in `ai/providers/opencode.go` | `api/openai-completions*.ts` |
| `responses.go` | `ai/api/openai_responses.go`, `openai_responses_shared.go` | `api/openai-responses*.ts` |
| `transform.go` (today `replay.go`) | `ai/api/transform_messages.go` | `api/transform-messages.ts` |
| `http.go` | `ai/api/json_request.go`, `ai/api/error_body.go` | `api/json-request.ts`, `utils/error-body.ts` |
| `route.go`, `learned.go` | `ai/api/route.go`, `ai/learned.go` (ours) | none |
| `clear.go`, `check.go`, `errors.go` | `ai/` (ours) | none |
| `overflow.go` (A9) | `ai/overflow.go` | `utils/overflow.ts` |
| `list.go` | `ai/api/models_list.go` | provider `refreshModels` |
| `usage.go` (`UsageLog`) | `runtime/usage_log.go` (D8) | coding-agent `usage-totals.ts` |
| `ServicesFiles`, `genservices/` | `internal/operator/genservices` | none |

Tests move with their code. `requests_golden_test.go` and `testdata/requests/*` go to `ai/api` with `git mv`; the testdata bytes stay untouched.

### 4b. `internal/agent` to `harness/agent`

| Today | Destination | pi source |
|---|---|---|
| `agent.go`, `state.go` | `agent/agent.go`, `agent/state.go` | `agent.ts` |
| `loop.go` | `agent/agent_loop.go` | `agent-loop.ts` |
| `config.go`, `event.go`, `message.go`, `tool.go`, `end.go` | unchanged names, as golder's `internal/agentcore/*` keeps them | `types.ts` |

In step 3:

- `KindTask`, `KindResume`, `KindGuide`, `KindNote` and `KindNudge` leave `agent` for the operator.
- `agent` keeps `KindAssistant`, `KindToolResult`, `KindSaid` (pi's user message), `KindSummary` and the new `KindCustom`.
- The session accepts any kind matching `^[a-z_]+$`.

### 4c. `internal/transcript` to `harness/session`

| Today | Destination | pi source |
|---|---|---|
| `transcript.go` | `session/session_manager.go` | `session-manager.ts` (`SessionManager`, `newSession`, `append*`) |
| `entry.go` | `session/entries.go` | `session-manager.ts:57-197` |
| `load.go` | `session/context.go` | `buildSessionContext` (`:439-598`) |
| `read.go` | `session/load_entries.go` | `loadEntriesFromFile`, `parseSessionEntries` (`:355`) |
| `peek.go` | `session/list.go` | `SessionManager.list`, `SessionInfo` |
| `outline.go`, `queue.go`, `cut.go` | `session/outline.go`, `inbox.go`, `cut.go` (ours) | analogies only |

### 4d. `internal/harness` to `harness/runtime`, `harness/skills` or `internal/operator`

This table assumes the narrow runtime of D2.

| File | Destination |
|---|---|
| `run.go` | **runtime** `agent_session.go`: the run, busy, status, stretches, stop, update, changed, steer. **runtime** `inbox.go`: `addLocked`, `writeLocked`, `pendingLocked`, `changePendingLocked`, `messageOf`. **operator**: the handler state (app, seen, guided, later, asked, said, note, attended, cancelled, specs/system/skills) |
| `record.go` | **runtime** `persist.go`: the recorder, `on`, `message`, `maybe`, `force`, `append`, `sync`, create/reopen/finish. **operator** `redact.go`: secrets, `scrub*`, `hide`, `resultEntry`, `personEntry` |
| `model.go` | **runtime** `model.go` (pi `setModel`, `_recordModelSelection`); A8 adds `SetThinking` |
| `resume.go` | **runtime** `restore.go`: restore one file (pi `live.ts` cut-off runs). **operator**: which files to restore, sweeping, `Tasks` and the gateway's retention |
| `end.go` | **runtime**: the End constants and `endOf` of `agent.Reason`. **operator**: the End hook (`phone_release`, `clearAfter`) |
| `config.go` | **runtime** `types.go`: the generic Config and Status, Stretch, Switch, Message, generic errors (D6). **operator**: the app fields and the Automan errors |
| `check.go` | **runtime** `model_runtime.go`: `Check`, `CheckWith`, `ListModels` (pi `model-runtime.ts`) |
| `operator.go` | **runtime** keeps the skeleton of `work`: key, file, agent, count. Everything Automan does moves to the operator's hooks |
| `runner.go`, `conversation.go`, `held.go`, `index.go`, `agents.go` | **operator**: the registry of conversations (D2) |
| `skills.go`, `skilltool.go` | **skills**: skill, parse, scan, read, write, import, `off.json`, the tool, `/skill:`, `AskSkills`, `NoSkillError`. Hooks: `Reserved`, `Validate`, `Fallback`. **operator**: `ForApp`, guides, `skillApps` |
| everything else (`extra`, `prompt`, `knowledge`, `memory`, `definition` + `agents/*.md`, `scheduled`, `templates`, `tablerule`, `jobs*`, `orch*`, `tools`) | **operator** |

## 5. `harness/runtime`: one conversation

pi's `AgentSession` is one conversation: its agent, its file, its queue, its model and thinking level, and its events. `AgentSessionRuntime` holds one session and swaps it (`agent-session-runtime.ts:74-105`). Automan needs many conversations, one per phone, with rules about which ones are listed, held and kept. Those rules are the business. Under D2 the runtime is the session, and the registry stays in the operator.

```go
package runtime // github.com/zero-agentic/automan/harness/runtime

// Options are what every conversation of an app shares.
type Options struct {
	Key        func(ctx context.Context, name string) (string, error) // ErrNoKey when there is none
	HTTPClient *http.Client
	Learned    *ai.Learned
	Usage      *UsageLog
	Compose    func(parts []agent.Message) ai.Message // pi messages.ts convertToLlm; also given to session.Load
	Redact     Redactor                               // what the session file keeps
	Notify     func()
}

// Request starts a conversation. Meta is the app's part of the header (D4).
type Request struct {
	ID, Dir, Task, By string
	Config            Config
	Meta              any
}

// AgentSession is one conversation (pi AgentSession). A is the app's state,
// changed under the session's lock with Update, so Version and Wait cover it.
type AgentSession[A any] struct{ /* … */ }

func Start[A any](ctx context.Context, o Options, r Request, h Hooks[A], app A) (*AgentSession[A], error)
func Restore[A any](ctx context.Context, o Options, path string, h func(session.Loaded) (Hooks[A], A, error)) (*AgentSession[A], error)

func (s *AgentSession[A]) Status() Status[A]
func (s *AgentSession[A]) Update(fn func(*Status[A]))
func (s *AgentSession[A]) Wait(ctx context.Context, version int) (Status[A], error)
func (s *AgentSession[A]) Changed() <-chan struct{}
func (s *AgentSession[A]) Steer(from, text string, quotes []string) (Message, error)
func (s *AgentSession[A]) Edit(id, text string) (Message, error)
func (s *AgentSession[A]) Withdraw(id string) error
func (s *AgentSession[A]) Continue(from, text string, quotes []string) error
func (s *AgentSession[A]) SetModel(m ai.Model) error // pi setModel
func (s *AgentSession[A]) Stop(by string)
func (s *AgentSession[A]) Done() <-chan struct{}

// Hooks are the app's part of a conversation. Every field is optional,
// as pi's extension events are (extensions/types.ts:1657-1707) and as
// agent.Config's are.
type Hooks[A any] struct {
	Loaded  func(st *Status[A], msgs []agent.Message)             // rebuild app state from the file
	Stretch func(ctx context.Context, st *Stretch[A]) (StretchHooks, error) // pi before_agent_start
}

// StretchHooks are one stretch's: asked every stretch, since each stretch
// makes a new agent (internal/harness/operator.go:346,380).
type StretchHooks struct {
	Connect    func(ctx context.Context) (ref string, end End, summary string)
	System     string
	Tools      []agent.Tool
	Open       func(ctx context.Context) (agent.Message, End, string) // after the file exists
	AfterTool  func(ctx context.Context, c ai.ToolCall, r *agent.Result) []agent.Message
	FinishTurn func(ctx context.Context, m *ai.Assistant) agent.Decision
	On         func(e agent.Event)
	End        func(ctx context.Context, e agent.End) (End, string) // the one end hook
}

// Redactor is what the session file keeps of a turn and its results, of
// another entry, and of a text (pi message_end, file only).
type Redactor interface {
	Turn(e session.Entry, m agent.Message, results map[string]agent.Result) session.Entry
	Entry(e session.Entry, m agent.Message) session.Entry
	Text(s string) string
}
```

Removed from the first draft, and why:

- **Registry types** (`Runtime`, `Extension.New`/`Describe`, `Described`, `Hold`, `Listed`, `Records`, `Sweep`). They encode Automan's person, handed and row classes (`held.go:33-46`, `index.go:84-110`).
- **`Fresh`**. Every stretch asks for System and Tools.
- **`runtime.ToolDefinition`**. It duplicated `agent.Tool` (`internal/agent/tool.go:11-35`).
- **`Finished`/`End`/`Close`**. These are now the one `End` hook.
- **`Masker`**. It is now `Redactor`; the old name collided with `secret.NewMasker`.
- **`runtime.Inspect`**. Tests that reach internals become white-box runtime tests.

The runtime keeps the hold-back of unanswered calls (`record.go`), which the Redactor does not see. pi does not do this; it is documented as deviation 6.

## 6. The session file

Generic header fields: `type`, `version`, `id`, `agent`, `created`, `task` (Go field `Ref`, the gateway task), `by`, `words`, `model`, `limits`, `session`. `by` is generic because `session/outline.go:86` reads it for the first stretch.

How the app's fields are stored is D4. The app's fields are `device`, `no_memory`, `apps`, `read_only`, `screen`, `scheduled`, `skills`, `job` and `row`.

The `end` entry's `met` stays generic: the run's stated condition held.

## 7. Callers and the import table

**Callers:**

- **`cmd/automan/app.go`:** `operator.New(operator.Options{…})` with the same field names. `operator.New` builds `runtime.Options`.
- **`ui.Pilot` (`ui/run.go:145`):** the method set is unchanged and implemented by `*operator.Runner`. The types become `operator.X`, `ai.Model`, `skills.X`, and `var _ Pilot = (*operator.Runner)(nil)` stays.
- **`internal/standalone`, `ios/onphone`:** `operator.*`. Errors follow D6.
- **`internal/mcp`:** unchanged.

**Packages named like the standard library:** `ui/run.go`, `ui/composer.go`, `ui/connect.go` and six operator tests import the standard library's `runtime`. They name ours `hrt` (D9).

**Import table:** `harness/imports_test.go` walks `harness/...` with `go/build` and checks Imports, TestImports and XTestImports.

- Nothing imports outside `harness/` or the standard library, except:
  - `frontmatter` and `skills` may import `go.yaml.in/yaml/v3`;
  - tests may import `harness/golden`.
- Allowed edges:
  - frontmatter → none
  - golden → none
  - ai → none
  - ai/api → ai
  - ai/providers → ai, ai/api
  - models → ai, ai/providers
  - agent → ai
  - session → ai, agent
  - skills → frontmatter, ai
  - runtime → ai, agent, session
- The runtime takes a resolved `ai.Model` in `Config`. The operator resolves it from `models`, so the runtime does not import `ai/providers`.

`internal/operator/imports_test.go` is today's list, with the `harness/*` packages in place of the old ones.

## 8. Commits

### Step 1: llm A1–A4 in the worktree (D1)

Under D1:

- A3 and A4 replace the `api.go` registry with pi's current shape: `Provider` with `ProviderStreams`, `createProvider`, and the `Models` collection.
- They split `internal/llm` into `api/` and `providers/` subpackages now. `internal/llm/imports_test.go:18` already allows that.
- The catalog methods on `Model` become functions of the `Models` collection or of `providers`.
- Files take pi's names.

The first draft's step 2.7 goes away. After A4 lands, freeze `internal/llm`, `agent`, `transcript`, `harness` and the import lines of ui, cmd, standalone and ios until step 2 is pushed.

### Step 2: the mechanical move

Each commit passes `make check`. Push them together.

**Procedure for each package:**

1. `git mv internal/<old> harness/<old>`. Move the parent only; the package name is unchanged.
2. Rewrite the import path with sed, anchored on the closing quote (`"…/internal/agent"`), over `find . -name '*.go' -not -path './.claude/*'`. Build.
3. `gopls rename -w <file>:<line>:9 <new>`.
   - Rename each local identifier gopls reports, then run it again. Known locals: `session` in `orch.go:114` and `record.go:153`.
   - When it ends with `open …/<new>/…: no such file`, run `git mv harness/<old> harness/<new>`.
4. `gofmt -w`. Edit the string references by hand: the import-test allow lists, `ui/errors_test.go`, doc comments.
5. `make check` and `CGO_ENABLED=0 go build ./...`, with plain `go test`, never `-update`. Then `git status --porcelain -- '*/testdata/*'` must be empty.
6. Review with `git show -M --stat`.

**Commits:**

| # | Commit | Contents |
|---|---|---|
| 2.1 | `refactor: harness/golden and harness/frontmatter` | D7; 6 test importers; guides, skills, definition |
| 2.2 | `refactor!: internal/llm becomes harness/ai` | with its subpackages from step 1 |
| 2.3 | `build: the phone apps' services file from internal/operator` | genservices; both JSON files regenerated; `ModelServicesTest.kt` |
| 2.4 | `refactor!: internal/providers becomes harness/models` | D5 |
| 2.5 | `refactor!: internal/agent becomes harness/agent` | |
| 2.6 | `refactor!: internal/transcript becomes harness/session` | |
| 2.7 | `refactor!: internal/harness becomes internal/operator` | about 200 files, mostly import lines |
| 2.8 | `refactor(harness): pi's file names, doc.go, import table` | renames only for 1:1 files (D3) |
| 2.9 | `docs: the harness foundation` | see below |

The docs commit (2.9) covers:

- `docs/notes/harness.md`: the layers, the map to pi, the deviations.
- `docs/WORKING.md`: rows for `harness/` and `internal/operator/`.
- Updated paths in the living notes and in `ios/README.md`, `ios/app/project.yml`, `Services.swift`, `ModelServices.kt`, `guides/CONTRIBUTING.md`, `ui/icons/providers/README.md`, `docs/notes/chat-thread-plan.md`.
- A one-line "paths moved" banner on historical notes.

### Step 3: extract the runtime

Each commit passes `make check`, with goldens byte-identical.

| # | Commit | Contents |
|---|---|---|
| 3.0 | `test: pin conversations before the runtime split` | the tests in §9 |
| 3.1 | `refactor(agent): the operator's message kinds` | §4b |
| 3.2 | `refactor(session): the app's header fields` | D4 |
| 3.3 | `refactor(skills): harness/skills after pi's skills.ts` | can run beside 3.1/3.2; includes `ui/skills.go` (24 references to `Android`/`IOS`) and the 23 local `skills` identifiers |
| 3.4 | `refactor(runtime): config, status, errors, end` | types only; `Status[A]`; D6 |
| 3.5a | `feat(runtime): AgentSession after pi's agent-session` | new package, white-box tests and a fake app |
| 3.5b | `refactor(operator): conversations run on harness/runtime` | the operator builds hooks; mostly deletions |
| 3.6 | `refactor(operator): jobs on runtime sessions` | `jr.runs` holds `*runtime.AgentSession` |
| 3.6b | `refactor(operator): the orchestrator is an AgentSession` | D10: a session with no phone, its own hooks and tools; it gains the inbox, model switch and restore. A behaviour change: new tests for its run, restart and stop |
| 3.7 | `docs(notes): the runtime and its deviations` | |

### Step 4: llm A5+ and the UI, in the new layout

- A5–A9 land in `ai/api`, `ai`, `agent`, `session` and `runtime`, as the llm plan says, with paths from §3.
- A8 adds `runtime.SetThinking` and a session `thinking` entry (pi `ThinkingLevelChangeEntry`).
- A9 adds `Status.Context` and `ErrTooLong` in `SetModel` (pi `getContextUsage`).
- A10 is the catalog data in `ai/providers`.
- B1–B5 are the UI.

These restart from a fresh worktree after 3.6, rather than rebasing across the moves.

**Parallel work:**

- During step 2, only doc preparation.
- During step 3, 3.3 runs beside 3.1/3.2, and A10 beside all of step 3.
- B1/B2 (composer menus, Settings › Providers, locales) run beside 3.0–3.3 and then rebase over 3.4.

## 9. Tests that pin behaviour

Existing tests must pass unchanged at every commit:

- `TestRecordedRequests` and `TestRecordedRunner` goldens;
- the operator system-prompt goldens and the mcp tools golden;
- agent `equiv_test` and `wire_test`;
- session `TestLoadedRequestEqualsLive` and `TestRawIsByteIdentical`;
- the operator end-to-end tests (`pilot`, `loop`, `steer`, `resume`, `queued`, `transcript`, `leak`, `agents`, `model`);
- ui `ask_test` and `thread*_test`, `standalone_test`, `ios/onphone` `core_test`.

New tests in 3.0:

- **(a)** Session fixtures written by today's code: a person's conversation with a model switch, queued and unqueued messages, a row, a scheduled run, an agent-handed conversation. Each has golden JSON of its Load, Outline and Peek.
- **(b)** Every Status field after a restart and Open equals the live one.
- **(c)** The error texts iOS and the standalone core send.
- **(d)** Each Steer, Edit, Withdraw and Continue is synced to disk before Notify.

Later: the import table (2.8) and the runtime white-box tests (3.5a).

## 10. Risks

- **The llm worktree is paused at `58503b70`** until D1 is decided. A5+ restart after 3.6.
- **Large diffs.** One package per commit. Moved files change only their package clause and imports, so rename detection holds. Review with `-M`.
- **Other sessions' areas.** The move edits import lines in ui, cmd, standalone, ios, guides and the two generated JSON files. Announce a freeze, push step 2 at once, and list it in the report.
- **Phone cores.** Moves are size-neutral. Compare `ios/build.sh` and `scripts/androidcore.sh` output before and after on a machine with the toolchains.
- **Generics in `AgentSession[A]`.** They make every caller name `A`. The operator has one `A` (its handler state), so the cost is one type alias.

## 11. Decisions

Decided by the owner on 2026-12-04. The chosen option comes first in each.

- **D1. Stream A's shape (urgent; the worktree is paused).**
  - Port pi's current `Provider`/`Models` and split `internal/llm` into subpackages in A3/A4 (**chosen**).
  - Keep the `compat.ts` registry and redo it in step 2.
- **D2. Where the registry of conversations lives.**
  - The runtime is one `AgentSession` and the registry stays in the operator (**chosen**). This is faithful to pi and keeps business classes out of the foundation. About 600 lines stay in the operator.
  - The runtime holds the registry. That reuses more, but Hold, Listed, Records and Sweep become foundation API.
- **D3. How much of pi is really ported outside `ai`: feature by feature (chosen).**
  - `ai` is a line-by-line port. `agent` and `session` keep today's tested code and flat file, with their event and entry names brought in line with pi's. pi's own file names are used only for 1:1 counterparts.
  - Compaction, streaming and thinking levels are in scope (owner, 2026-12-04), as whole pi modules, in this order:
    1. compaction (`coding-agent/src/core/compaction/compaction.ts`), because a phone task's screenshots fill the context fastest;
    2. streaming events (`agent-loop.ts` message_start/update/end);
    3. thinking levels.
  - No tree session, fork or rewind. A phone's state cannot go back with the conversation, so a branch from an earlier step would act on a screen that no longer exists.
  - Rejected: a line-by-line port of `agent-loop.ts` now (it re-records the request goldens and delays A5+), and pi's whole session tree.
- **D4. The app's fields in the session header.** v2 is unreleased, so this is free now.
  - Nested `"meta":{…}`, still v2, with this branch's development files deleted (**chosen**).
  - Flattened into the header, which needs a custom marshaller, a key-collision test and a JSON decode per header in the index.
  - pi's custom entry, which means Peek reads a second line.
- **D5. `internal/providers`.**
  - Move it to `harness/models`, after pi's `model-registry.ts` and `models-store.ts` (**chosen**). It is generic, and its name collides with `ai/providers`.
  - Keep it in `internal/`.
- **D6. Error texts.**
  - The runtime defines neutral sentinels. The operator defines its own with today's wording, wrapping the runtime's so that `errors.Is` matches both, and returns those (**chosen**). People see unchanged texts.
  - Neutral texts everywhere. The wording people see changes.
- **D7. `internal/golden`.**
  - Move it to `harness/golden` (**chosen**). The import rule stays absolute, at the cost of 6 test importers changing.
  - A test-only exception.
- **D8. Usage log.** Stream A leaves it in `internal/llm`; step 2 moves it.
  - `harness/runtime` (**chosen**), pi's layer (`usage-totals.ts`).
  - `harness/ai`, as the llm plan had it.
- **D9. The name `runtime`, which clashes with the standard library's `runtime`.**
  - Keep `runtime`, with the import alias `hrt` where both are imported (**chosen**). It is pi's term, and golder also has `internal/runtime`.
  - Rename it, for example to `harness/conversation`.
- **D10. The orchestrator: becomes an `AgentSession` now (chosen, against the recommendation).**
  - It runs as a session with no phone, in commit 3.6b. It gains the inbox, model switch and restore, and the runtime exports no recorder.
  - It changes behaviour, so 3.6b brings its own tests.
  - Not chosen: staying on agent and session with an exported recorder.

## 12. Deviations from pi, kept and recorded

1. The OpenAI-family route and the learned table (`route.go`, `learned.go`).
2. `clear.go`, `check.go` and typed errors are ours.
3. Session files are a flat list (no `parentId`), with type `"transcript"` and version 2.
4. `outline` and `peek` are views we added.
5. The runtime holds back unanswered calls until their results come, and redaction is a hook that touches only the file.
6. Message kinds are open strings.
7. Skills carry metadata, reserved names and built-in fallbacks (guides).
8. Error texts keep Automan's wording at the operator (D6).
9. Many conversations: the registry is the operator's (D2).

## 13. Review log

The first draft was reviewed on 2026-12-04, against the code, pi and golder, with the mechanical steps rehearsed on a copy. Changes from that review:

- Narrowed the runtime to one conversation (F1).
- Fixed the extension interface (F2, F7): a request with the app's state, Compose and Redact per app, optional hooks, `agent.Tool`, one End hook, one lock for the status, `from` on Steer and Continue, `Changed`, and a no-key sentinel.
- Made `by` a generic header field (F3).
- Replaced the move procedure (F4).
- Moved the `ai` split into stream A and deleted the old 2.7 (F5).
- Rewrote D1 now that v2 is known to be unreleased (F6).
- Renamed Masker to Redactor and reshaped it (F8).
- Kept topical file names (F9). Later the owner ruled out attribution in code altogether.
- Removed stopgaps: `ai/utils`, the runtime's dependency on providers, and "internal for now" (F10).
- Covered what skills touch in ui and yaml (F11).
- Settled one rule for error texts (F12).
- Dropped `runtime.Inspect` (F13).
- Added decisions D5–D9.

## Deviations

Step 2 as built, on `feat/chat-thread` at `e8cde3ed`:

1. **Order.** The services-file commit (2.3) comes after the operator move (2.7), since `internal/operator` exists only then: 2.1, 2.2, 2.4, 2.5, 2.6, 2.7, 2.3, 2.8, 2.9.
2. **Usage log.** It stays in `harness/ai` (`usagelog.go`) until `runtime` exists in step 3 (D8).
3. **genservices.** `internal/operator/genservices` is a command that holds `ServicesJSON`, `ServicesFiles`, its `go:generate` line and `TestServicesFiles`: `go generate ./internal/operator/genservices`.
4. **gopls.** It renamed the package clause, the qualifiers and the main import path, but not the import paths of `internal/llm`'s subpackages; sed rewrote those. The only conflicting locals were `models` in `cmd/automan/app.go` (now `catalog`) and `session` in the operator's `orch.go` and `record.go` (now `sid`). None for `ai` or `operator`.
5. **Import alias.** `llmproviders` existed because `internal/providers` had the same name. It went in 2.4: ui and cmd import `ai/providers` as `providers`.
6. **Import table.** The tests of `agent` and `session` import `ai/providers`, an edge §7 does not list; the table allows it for tests only.
7. **Test file names.** `agent/loop_test.go` became `agent_loop_test.go` with its file. `session/transcript_test.go` tests the whole package and keeps its name.
8. **Texts unchanged.** Error and log prefixes `llm:` (in `ai`) and `harness:` (in the operator) stay, since people and tests read them (D6, step 3). Prose that calls the operator "the harness" stays; only paths and qualifiers changed.
9. **Rename detection.** Nine small files in `ai/providers` and `ai/api` (2.2) and `genservices/main.go` (2.3) show as a delete and an add, since most of their lines name `llm.` or changed.
10. **Notes.** Historical notes got a "paths moved" line. `chat-thread-plan.md` got its qualifiers and the one heading; its prose still says harness. `mockups/agent-architecture.html` is left as drawn.

Step 3 as built, on `feat/harness-runtime`:

1. **New and Start.** `Start` of §5 is `New`, which makes the conversation, and `Start`, which runs its first stretch, so that the app holds the session before a hook can run. For a restored conversation `Start` goes on with it.
2. **Redactor.** It is a hook of each conversation (`Hooks.Redact`), not an option of the app: its secrets are the conversation's. It has `Entry` and `Text`; `Turn` and `Entry` of §5 are one method.
3. **Hooks.** `Loaded` is gone: `Restore` takes a function of the file's outline and the restored status, which returns the hooks and fills in the app's part. Added: `Continue` (the status as a new stretch starts), `Meta` (the header's app fields, D4), `Filed` (the file exists or moved), `Ended` (after the file is closed; it shows the end) and `StretchStart` (first, fresh, the loaded messages, by). `Connect` returns `Reached` (ref, system prompt, tools), so `System` and `Tools` are no fields of `StretchHooks`. `End` gets the end the runtime read, its summary and the agent's end.
4. **Options.** `Stream` replaces `HTTPClient`, `Learned` and the models; `Resolve` completes the app's model; `Go` runs a stretch on a goroutine the app waits for, and false (the app is closing) ends it as stopped. `Request` has `FileID`, `Agent` and `Once` (no `Continue`, and an unreached run still gets a file) instead of `Dir` and `Meta`.
5. **Config.** It is `Model` and `Limits`; the model's `Cost` is the person's price. `Check`, `CheckWith` and `ListModels` stay in the operator, which owns the providers' keys.
6. **Stop and Wait.** `Stop` takes no `by`; who stopped (the person, a schedule, a revoked grant) stays in the operator's status. `Wait` returns the status with no error: a done context returns the status as it is. `Done` is not there; `Changed` and `Status().Running()` serve.
7. **Status.** An `Update` that changes only the time waited bumps the version too. After a restart some fields differ from before it (the times, the log's first line); the operator's tests pin the rest (`comparable`).
8. **Load.** A restored conversation reads its file again at the start of each stretch, not in `Restore`.
9. **Type alias.** `internal/operator` names `runtime.AgentSession[taskState]` `conversation`, for brevity.
10. **Commits.** 3.2 is two commits, the code and the session fixtures (`0209d68b`). `0f4f46b4` fixes a test outside the plan: the stop gate of `TestResumeWhileARevokeStillStopsARow` dropped its signal when the stop came before the gate was waited on. On `feat/chat-thread`'s compaction, 3.1 also gives `harness/compaction`'s tests their own `task` and `guide` kinds.
11. **The orchestrator (D10).** Its file is made with its first stretch, so the job's transcript is set through `Filed`, and a job refused before that leaves no file. A resumed orchestrator keeps the model and limits of its file rather than its definition's of the moment. A resume writes a stretch entry. A message the person sends it waits in the file and reaches it after a restart. The operator's recorder is gone.
12. **Skills (3.3).**
    1. `skills.Hooks` has `Fallbacks` (the names an unknown-name reply lists), `Escape` and `Err` beside `Reserved`, `Validate` and `Fallback`.
    2. The `/skill:` handling is split: `Asked` and `Ask` are the package's, the operator's guides answer through `Fallback`.
    3. `Write` no longer refuses an app id with a space; the UI splits ids at spaces anyway.
    4. An `Edit` with no `Metadata` leaves the skill's metadata as it is.
    5. A nil `Store` returns the neutral errors; `Hooks.Err` gives them Automan's texts.
    6. `replaceFile` is copied into `skills/tool.go`, since `harness/` cannot import the operator's.
    7. The operator's `guideIDs` is `allGuideIDs`, and its `CheckName` is gone (`skills.CheckName`).
    8. `ui/errors_test.go` names the skills errors by their `skills.*` keys.
