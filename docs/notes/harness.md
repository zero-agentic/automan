# The harness foundation

`harness/` is a generic foundation for AI agents, in the same module as Automan. Its packages are laid out after pi's ([pi-mono](https://github.com/badlogic/pi-mono)). Automan's phone business builds on it in `internal/operator`. The plan and its decisions are in [harness-extract-plan.md](harness-extract-plan.md).

## Layers

| Package | What it is | Imports |
|---|---|---|
| `harness/golden` | golden files for tests | nothing |
| `harness/frontmatter` | the YAML front matter of Markdown files | `go.yaml.in/yaml/v3` |
| `harness/ai` | models, messages, events, streams, costs, the usage log | nothing |
| `harness/ai/api` | the model APIs | `ai` |
| `harness/ai/providers` | the known providers and their models | `ai`, `ai/api` |
| `harness/models` | the providers of Settings › Providers, known and added | `ai`, `ai/providers` |
| `harness/agent` | the agent loop | `ai` |
| `harness/session` | a conversation's file | `ai`, `agent` |

Nothing under `harness/` imports `internal/*`, `ui`, `cmd` or `guides`. `harness/imports_test.go` holds the table: each package's imports, its tests' imports (`golden`, and `ai/providers` for `agent` and `session`), and the one third-party module.

`harness/runtime` (one conversation) and `harness/skills` come in step 3 of the plan; the usage log moves to `runtime` then.

`internal/operator` is Ask Automan on these layers: the registry of conversations, phone tools, definitions, jobs, the orchestrator, redaction, guides, memories, schedules and templates. `internal/operator/genservices` writes the phone apps' services file.

## Map to pi

| Package | pi |
|---|---|
| `ai` | `packages/ai/src`: `types.ts`, `models.ts`, `utils/event-stream.ts` |
| `ai/api` | `packages/ai/src/api/*.ts`, `utils/error-body.ts` |
| `ai/providers` | `packages/ai/src/providers/*.ts`, `models.generated.ts`, `env-api-keys.ts` |
| `models` | coding-agent `model-registry.ts`, `models-store.ts` |
| `agent` | `packages/agent/src`: `agent.ts`, `agent-loop.ts` (`agent_loop.go`), `types.ts` |
| `session` | coding-agent `session-manager.ts`: `session_manager.go`, `entries.go`, `context.go` (`buildSessionContext`), `load_entries.go` (`loadEntriesFromFile`), `list.go` (`SessionManager.list`) |
| `frontmatter` | coding-agent `utils/frontmatter.ts` |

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
