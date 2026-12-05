# The harness foundation

`harness/` is a generic foundation for AI agents, in the same module as Automan. Its packages are laid out after pi's ([pi-mono](https://github.com/badlogic/pi-mono)). Automan's phone business builds on it in `internal/operator`. The plan and its decisions are in [harness-extract-plan.md](harness-extract-plan.md).

## Layers

| Package | What it is | Imports |
|---|---|---|
| `harness/golden` | golden files for tests | nothing |
| `harness/frontmatter` | the YAML front matter of Markdown files | `go.yaml.in/yaml/v3` |
| `harness/ai` | models, messages, events, streams, costs | nothing |
| `harness/ai/api` | the model APIs | `ai` |
| `harness/ai/providers` | the known providers and their models | `ai`, `ai/api` |
| `harness/models` | the providers of Settings › Providers, known and added, and what the person said of the models they typed in | `ai`, `ai/providers` |
| `harness/agent` | the agent loop | `ai` |
| `harness/session` | a conversation's file | `ai`, `agent` |
| `harness/compaction` | summaries of what a conversation outgrew | `ai`, `agent` |
| `harness/skills` | skills in the Agent Skills format, and the tool that reads them | `frontmatter`, `ai`, `go.yaml.in/yaml/v3` |
| `harness/runtime` | one conversation, and the usage log | `ai`, `agent`, `session`, `compaction` |

Nothing under `harness/` imports `internal/*`, `ui`, `cmd` or `guides`. `harness/imports_test.go` holds the table: each package's imports, its tests' imports (`golden`, and `ai/providers` for `agent` and `session`), and the third-party modules.

`internal/operator` is Ask Automan on these layers: the registry of conversations, the hooks of a conversation on a phone (phone tools, prompts, guides, notes, the nudge, how a run ends, redaction), definitions, jobs, the orchestrator, memories, schedules and templates. `internal/operator/genservices` writes the phone apps' services file.

## The runtime

`runtime.AgentSession[A]` is one conversation: its stretches (one agent run each), the messages the person sends it, its file and its model. `A` is the app's part of the status: the operator's `taskState` (phone, screen, waiting, log, job row), `struct{}` for the orchestrator.

- `New` makes a conversation from a `Request` (ids, agent, task, by, `Config`, `Once`); `Start` runs its first stretch. `Restore` reads one back from its file, and `Start` then goes on with it. `EndInterrupted` writes the end of a file a restart cut off.
- `Status`, `Update`, `Changed` and `Wait` read and change the status under one lock, with a version.
- `Steer`, `Edit` and `Withdraw` are the inbox: messages, with their pictures and the app's details, wait in the file as queued entries until the agent reads them, and a restore keeps them. An edit changes the words only. `Continue` starts a new stretch with a message. `SetModel` and `SetThinking` switch the model and the thinking level between requests. `Compact` makes the next request summarize the start of the conversation first. `Stop` ends the stretch.
- `Streaming` is a copy of the answer as far as it came, while it streams in; `Status.Context` is how much of the window the conversation fills (estimated until an answer tells it, and again right after a summary); `Status.Compacting` is the summary being written, `Compactions` the summaries, `CompactFailed` why the last one failed.
- `Options` are what every conversation of an app shares: the key, the stream, `Resolve` (the app's model as the API needs it: the operator's reads the person's providers, `models.Store.Describe`), `Compose`, `Compaction` (the app's part of the summaries: prompts, `TurnStart`, `Result`, `Details`), the usage log, the folder, `Go` (a goroutine the app waits for), `Notify`, never called under a lock, and `Streamed`, called as an answer streams in, at most every 50 ms.
- `Hooks` are the app's part: `Stretch` (asked for each stretch, returns `StretchHooks`: `Connect`, `Open`, `AfterTool`, `FinishTurn`, `On`, `End`), `Continue`, `Meta` (the header's app fields, D4), `Filed`, `Ended` and `Redact`.
- Errors are neutral (`runtime: …`); the operator gives them Automan's texts (D6).

Compaction, streaming and thinking levels are in [compaction-streaming-thinking-plan.md](compaction-streaming-thinking-plan.md); §8 there lists what was built otherwise than planned.

## Map to pi

| Package | pi |
|---|---|
| `ai` | `packages/ai/src`: `types.ts`, `models.ts`, `utils/event-stream.ts`, `utils/overflow.ts` |
| `ai/api` | `packages/ai/src/api/*.ts`, `utils/error-body.ts` |
| `ai/providers` | `packages/ai/src/providers/*.ts`, `models.generated.ts`, `env-api-keys.ts` |
| `models` | coding-agent `model-registry.ts`, `models-store.ts` |
| `agent` | `packages/agent/src`: `agent.ts`, `agent-loop.ts` (`agent_loop.go`), `types.ts`; the wire's side of coding-agent compaction (`compaction.go`) |
| `compaction` | coding-agent `core/compaction/compaction.ts`, `utils.ts` |
| `session` | coding-agent `session-manager.ts`: `session_manager.go`, `entries.go`, `context.go` (`buildSessionContext`), `load_entries.go` (`loadEntriesFromFile`), `list.go` (`SessionManager.list`) |
| `frontmatter` | coding-agent `utils/frontmatter.ts` |
| `skills` | coding-agent `core/skills.ts` |
| `runtime` | coding-agent `core/agent-session.ts` (`agent_session.go`); the usage log is ours |

A file takes pi's name, in snake_case, only where it is a 1:1 counterpart. Topical files keep theirs. `session`'s `outline.go`, `inbox.go` and `cut.go`, and `golden`, are ours.

## Deviations from pi

1. The OpenAI-family route and the learned table (`ai/api/route.go`, `ai/learned.go`).
2. `clear.go`, `check.go` and typed errors are ours.
3. Session files are a flat list (no `parentId`), with type `"transcript"` and version 2.
4. `outline` and `peek` are views we added.
5. The runtime holds back unanswered calls until their results come, and redaction is a hook that touches only the file.
6. Message kinds are open strings.
7. Skills carry metadata, reserved names and built-in fallbacks (guides).
8. Error texts keep Automan's wording at the operator.
9. Many conversations: the registry is the operator's.
10. A conversation runs in stretches, each a new agent with the tools and prompt of the moment; `Continue` starts one.
11. The inbox lives in the file as queued entries, and a restore keeps unread messages.
12. A compaction never cuts after the call of the oldest of the 5 newest results, and the app says which messages start a turn, what the summary reads of a result, and what it keeps verbatim (`compaction.Hooks`).
13. A typed model's capabilities come from Settings › Providers at resolution (`models.Store.Describe`), not from the session file.
