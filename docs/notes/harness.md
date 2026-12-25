# The harness foundation

`harness/` is a generic foundation for AI agents, in the same module as Automan. Its packages are laid out after pi's ([pi-mono](https://github.com/badlogic/pi-mono)). Automan's phone business builds on it in `internal/operator` ([builtin-agent.md](builtin-agent.md)).

## Decisions (owner)

- Port pi's own code where Automan has a counterpart (pi-mono `packages/ai`, `packages/agent`, `packages/coding-agent`), keeping pi's names, structure and data. pi wins over a design of ours unless it breaks a constraint: byte-identical request goldens, the recorder's masking, no SDK. Every such case is under [Deviations from pi](#deviations-from-pi).
- The code carries no attribution and no license files; pi is named in these notes only. No compatibility code: no readers of old formats, migrations, aliases or interim shims. Comments are short and say what a thing is.
- No vendor SDK: Anthropic's Go SDK added about 19 MB to the binary (4 MB to the download) for one endpoint. Every API is plain HTTP.
- The runtime is one conversation; the registry of conversations is the operator's.
- No session tree, fork or rewind: a phone's state cannot go back with the conversation, so a branch from an earlier step would act on a screen that no longer exists.
- The app's header fields are nested under `meta`.
- Error texts in `harness/` are neutral (`runtime: …`); the operator wraps them with Automan's wording, so `errors.Is` matches both and people see Automan's texts.
- `harness/runtime` keeps pi's name; where the standard library's `runtime` is imported too, it is imported as `hrt`.
- `harness/golden` lives under `harness/`, so the import rule has no exception.
- Compaction is client-side for every provider, Anthropic's own API included; it triggers only at `window − 16384` and uses the conversation's own model, key and thinking level. Manual compaction is a runtime API only (`AgentSession.Compact`), with no button.
- Every request streams; a transient error mid-stream is asked again by the agent loop up to 2 times, the partial answer discarded.
- Reasoning levels: Off, Low, Medium, High, and Extra high and Max where the model has them, each limited to what the model supports; default Medium. A chosen level is clamped per request and comes back when the person switches back to a model that has it.
- Switching a conversation to a model with a smaller window is refused (`ErrTooLong`) only when the summary input cannot fit the new model; otherwise the next request compacts with it.
- Model and thinking level may change while a stretch runs, from the next request.
- What a model can do (reasoning, levels, pictures, window, longest answer) is a fact about the model, kept in one place: the catalog, overlaid by what the person typed in Settings › Providers. The price stays with the conversation.

## Layers

| Package | What it is | Imports |
|---|---|---|
| `harness/golden` | golden files for tests | nothing |
| `harness/frontmatter` | the YAML front matter of Markdown files | `go.yaml.in/yaml/v3` |
| `harness/schema` | JSON Schema validation (drafts 2020-12 and 7), with coercion and the format checks | `golang.org/x/text/unicode/norm` |
| `harness/ai` | models, messages, events, streams, costs, and the validation of tool arguments | `schema` |
| `harness/ai/api` | the model APIs | `ai` |
| `harness/ai/providers` | the known providers and their models | `ai`, `ai/api` |
| `harness/models` | the providers of Settings › Providers, known and added, and what the person said of the models they typed in | `ai`, `ai/providers` |
| `harness/agent` | the agent loop | `ai` |
| `harness/session` | a conversation's file | `ai`, `agent` |
| `harness/compaction` | summaries of what a conversation outgrew | `ai`, `agent` |
| `harness/skills` | skills in the Agent Skills format, and the tool that reads them | `frontmatter`, `ai`, `go.yaml.in/yaml/v3` |
| `harness/extensions` | the extension runner: events, tools, the API extensions get | `ai`, `agent`, `session`, `models` |
| `harness/runtime` | one conversation, its extension runner and system prompt, and the usage log | `ai`, `agent`, `session`, `compaction`, `extensions`, `models` |
| `harness/tools` | the file tools: read, write, edit, ls, find and grep, with their diff, glob matching and folder walk | `ai`, `agent`, `extensions`, `schema`, `golang.org/x/text/unicode/norm` |

Nothing under `harness/` imports `internal/*`, `ui`, `cmd` or `guides`. `harness/imports_test.go` holds the table: each package's imports, its tests' imports (`golden`, and `ai/providers` for `agent` and `session`), and the third-party modules.

`internal/operator` is Ask Automan on these layers: the registry of conversations, the hooks and extensions of a conversation on a phone (phone tools, prompts, guides, notes, the nudge, the limits, how a run ends, redaction, the phone's summary), definitions, jobs, the assistant's subagent tasks, memories, schedules and templates. `internal/operator/genservices` writes the phone apps' services file ([model-services.md](model-services.md)).

## Models: `harness/ai`

The caller keeps the conversation and every request carries it. Every request streams.

- `ai.Model{ID, Name, API, Provider, BaseURL, Reasoning, ThinkingLevelMap, Input, Cost, ContextWindow, MaxTokens, CompletionsCompat, MessagesCompat, ResponsesCompat}`. APIs: `anthropic-messages`, `openai-completions`, `openai-responses`. `Input` empty, `Cost` nil and 0 for a size are unknown.
- Messages are pi's: `UserMessage`, `AssistantMessage{Content, API, Provider, Model, ResponseModel, Usage, StopReason, ErrorMessage}`, `ToolResultMessage`; blocks `TextContent`, `ThinkingContent`, `ImageContent`, `ToolCall`, and `OpaqueContent` (a block only its own API reads back: Anthropic's `fallback`). Signatures ride on the blocks. Stop reasons are pi's plus `refused`.
- `ai.Models` holds the providers (`CreateProvider`: id, name, address, models, and the `ProviderStreams` of its API); `Stream` and `Complete` send a request to its model's provider. `ai/api` has the three APIs and `OpenAI()`, the route of every OpenAI-API provider; `ai/providers` the services Automan knows, their models (the catalog, `<vendor>_models.go`) and `Normalize`, which fills a model as a task names it from the catalog.
- Events are pi's `AssistantMessageEvent`: start, text, thinking and tool-call start, delta and end, then `DoneEvent` or `ErrorEvent`, the last. `ai/api/sse.go` decodes server-sent events (LF, CRLF and CR, splits across reads, `id:`, a byte order mark). Tool arguments are parsed once at the end, with pi's repair. A 2xx answer that is not `text/event-stream` is a bad answer; a 2-minute idle timeout between reads replaces a total timeout.
- Errors are typed (`APIError`, `ErrorKind`: auth, credit, not found, rate, server, overflow, no tools, tools only on Responses, rejected); the key is in none. The API layer tries a request three times (429, 5xx, no connection) before the answer begins; after that the agent asks again.
- **Routing** (`ai/api/route.go`): a model on an OpenAI API goes to the API of its last answer in the conversation; else Responses for a model whose `API` is Responses (the GPT-6 models at OpenAI's address) or that `ai.Learned` knows needs it; else Chat Completions first, which moves the same conversation to Responses, for good, when it refuses the tools and points there. An address without Responses gets Chat Completions' error.
- **Another model's turns** (`ai/api/transform_messages.go`, pi's `transformMessages`): a turn of the request's model (provider, API and id; any Claude model on Anthropic's own address, whose API takes another Claude model's thinking) goes with its thinking and signatures. Another model's loses thinking, signatures and opaque blocks; its call ids that fail `^[a-zA-Z0-9_-]{1,40}$` become a hash of the old, which their results follow; a turn with neither text nor calls is left out. Turns that ended `error` or `aborted` go; a call with no result gets pi's "No result provided".
- **Pictures** follow the model: its `Input` when the catalog knows it, else `ai.Learned` (`model-learned.json` in `~/.automan`). A 400 to a request with pictures is retried without them only for a model of unknown inputs, and the model is learned to read none only when the retry is answered. Each picture a model cannot read is a note where it would go ("[The screenshot could not be sent: …]").
- **Thinking**: `Options.Thinking` is the person's level, clamped per request (`ClampThinkingLevel`, pi's: up, then down). Anthropic adaptive models get `thinking:{type:"adaptive", display:"summarized"}` (the progress notes and reasoning summaries, which the default `omitted` leaves empty) and `output_config.effort`; off is the model's off value (`between_tools` on Sonnet 5.5), else `disabled`; Opus 5.6, Sonnet 5.6 and Opus 5.5 have none and clamp to low. On Anthropic's own address the effort of each turn is sent as a mid-conversation effort message, so a level change keeps the cache. Responses: `reasoning:{effort, summary:"auto"}` and `include:["reasoning.encrypted_content"]`; GPT-6 carries the level in `configuration_update` items. Chat Completions: the formats `reasoning_effort`, `deepseek`, `qwen`, `zai` and `openrouter`, and `reasoning_content: ""` on turns of a model whose compat needs it. `max_tokens` is the model's longest answer up to 64,000, else 16,000.
- **Context**: `IsContextOverflow` and `OverflowMessage` are pi's patterns; a 413, or a 4xx (not 429) whose message says so, is `ErrOverflow`; so is an empty answer whose input filled the window.
- `ClearOld` is ours: past `KeepChars` (160,000 characters, a screenshot counting 6,000) the results of all but the last `KeepResults` (5) calls are flagged `Cleared`, all at once, so the cache breaks once per clear. Not for services that clear themselves (Anthropic's own address, `clear_tool_uses`), nor for a Claude model behind another address, by its name or by the model its answers name (`ResponseModel`): its thinking belongs to the history as it was.
- `ValidateToolCall` and `ValidateToolArguments` are pi's `validation.ts`: the arguments, copied, are coerced and checked by `harness/schema` (formats on, a `$ref` that names nothing rejects only its place), with one compiled validator per schema, kept by its JSON; a failure reads `Validation failed for tool "X":`, a `  - path: message` line per error, then the arguments received.
- `CalculateCost(m, at, usage)` prices a turn with the model it went to, at its time: dated prices (`Next`), Anthropic and OpenAI tiers, DeepSeek's off-peak. A model without `Cost` is unpriced (counted in tokens).
- The catalog's data is pi's published catalog (models.dev with pi's corrections), copied by hand into `<vendor>_models.go`: no generator. Where Automan differs from pi: Sonnet 5.5's off is `between_tools`; Opus 5.6, Sonnet 5.6 and Opus 5.5 have no off or minimal; Qwen 3.8 Max and Flash read no pictures; Gemini keeps its dated price and DeepSeek its off-peak rates; OpenRouter's models are unpriced (the price depends on the routed provider). [model-services.md](model-services.md) has the services.

The person's own models are in `harness/models` (Settings › Providers). A model they typed in may carry `models.Capabilities` (reasoning, the level map, pictures as `*bool`, window, longest answer); `models.Store.Describe` resolves a model as `Normalize` does and lays those over it. The operator resolves every conversation's model through it (`operator.Options.Resolve`). A typed reasoning model on a Messages address thinks adaptively unless the person said otherwise.

## The loop: `harness/agent`

A generic loop after `pi-agent-core`'s `Agent`. It knows nothing of phones, files, MCP or the gateway.

An `Agent` keeps two views of one conversation. The log (`Messages`) is what happened: every message has an id (`m<n>`, from a counter `Snapshot.Seq` carries), a kind, a sender (`From`, empty for the person) and its quotes. The wire is what the model is given, in the order the APIs need: the results of the model's calls, then one user message that `Config.Compose` makes of everything sent with them. The agent owns the wire, so `ClearOld` and compaction work on one slice for the agent's life; `session.Load` rebuilds it with the same functions.

- Kinds: `said`, `assistant`, `tool_result`, `summary`, `custom`; an app adds its own (the operator's `task`, `resume`, `guide`, `note`, `nudge`, `skills`, `screen`, `mode`). The session accepts any kind matching `^[a-z_]+$`.
- `AgentTool` is pi's: the `ai.Tool` it is offered as, `Label`, `PrepareArguments` (raw arguments before validation), `OutputSchema`, `Execute(ctx, id, params, onUpdate)`, `Replay`, `ExecutionMode` (`Sequential`, `Parallel`; empty follows `Config.ToolExecution`, whose own default is parallel). `AgentToolResult{Content, Details, StructuredContent, Usage, IsError, Terminate}`: `Content` is what the model reads, `Details` the UI's and the log's; a batch whose results all say `Terminate` asks for no more requests.
- `Config`: `Model`, `System`, `Tools`, `Session`, `Thinking`, `Learned`, `Snapshot` (the conversation to go on from), `Key`, `Stream`, `Compose` (pi's `convertToLlm`), `Compact`; pi's hooks `ToolExecution`, `BeforeToolCall` (may block a call), `AfterToolCall` (may replace a result field by field), `FinishTurn` (after every turn, also one whose calls ended the run: `ActionEnd` ends the run, `ActionContinue` makes sure one more request goes), `PrepareRequest` (before every request: context, model, level), `PrepareNextTurn` (before each later turn: the same, and messages to send) and `TransformContext` (the messages of a request). The loop has no limits: they are the app's extension. `Append` adds messages for the next request (a boundary's entries).
- `Run(ctx, first...)`, `Messages`, `Snapshot`, `Subscribe`, and from any goroutine `SetModel(m, key)`, `SetThinking`, `SetSystemPrompt`, `SetTools`, `DropKey`.
- pi's two queues (`queue.go`, `PendingMessageQueue`): `Steer` and `FollowUp` queue a message, `ClearSteeringQueue`, `ClearFollowUpQueue` and `ClearAllQueues` empty them (returning what they held), `HasQueuedMessages`, `PeekQueuedMessages`, `CanContinue`. `Config.SteeringMode` and `FollowUpMode` are `one-at-a-time` (the zero value, pi's default) or `all`; the runtime uses `all`.
- A `MessageEnd` handler may `Replace` the answer before the log keeps it (pi's `message_end` replacement).
- `End{Reason, Err}`: `terminated`, `idle`, `aborted`, `steps`, `time`, `cost`, `refused`, `failed` (a stream error comes back as it is, so `errors.As` finds `*ai.APIError`).
- Events, by value on the goroutine of `Run`, in order: `MessageAdded`, `MessageStart`/`MessageUpdate`/`MessageEnd` (the model's answer as it streams, a failed one too; the file keeps none of them), `Cleared`, `TurnStart` (the wire message's id and its parts), `ToolExecutionStart`, `ToolExecutionUpdate`, `ToolExecutionEnd` (every call, blocked and unknown ones too), `TurnEnd` (the answer, the error, the model it went to, which prices it), `Compacted`, `RunEnd`. The runtime writes the file in a subscriber, so an entry is on disk before the next request.

A turn: `PrepareNextTurn` (after the first); a done context ends the run (`Aborted`, with the context's cause); compact if `Compact` says so; take the steering queue; compose the send (the last turn's results, then one user message of the first messages, the unsent appended messages and follow-ups, then the steered messages, never inside a result); `PrepareRequest`; `ClearOld`; `TransformContext`; stream; add the answer. Calls run in the model's order, one after the other when any call's tool is sequential, else prepared one by one and run together. Each call: an answer cut off at its length (`stopReason: length`) runs none of its calls; then pi's pipeline: the tool looked up (`Tool X not found`), `PrepareArguments`, validation, `BeforeToolCall`, `Execute`, `AfterToolCall`. A call with bad arguments, of an unknown tool or blocked gets an error result. A context done before a call runs ends the run there. Every call gets its result: one taken up once the context is done gets `Operation aborted`, and a declined turn's calls `No result provided`, so the conversation stays valid. Then `FinishTurn`; with no calls, or a batch whose results all terminate, steered messages are the answer (go on), else a follow-up, else the run ends (`Terminated` after such a batch, else `Idle`). An answer that broke off after it began is asked again after 1 s, then 3 s; its usage counts.

## Session files: `harness/session`

What the model read, kept in a JSONL file, one entry a line, in the order it happened. A flat list after pi's session manager, without `parentId`; header type `"transcript"`, `version` 2 (another version is not read).

| Entry | Holds |
| --- | --- |
| header (`transcript`) | `id`, `agent` (the definition), `created` (the conversation's start), `task` (Go `Ref`: what the conversation works as outside the file, the gateway task; empty for one that never reached the phone), `by` (who started it, empty for the person), `words`, `model` (`{provider, api, id, base_url, price}`), `thinking`, `limits` (of each stretch), `session`, `cwd` (the extensions' folder, which `Restore` takes), and `meta`, the app's part (the operator's: device, memory switch, apps, read-only, mode, screen, pictures, schedule, skills, job and row) |
| `message` | One message of the log: `kind`, `text`, `from`, `quotes`, pictures by file name, and for `assistant` its `content` blocks, `api`, `model`, `stop`, `usage`, `effort`; for `tool_result` `call`, `tool`, `error`, `screens` (a count: screenshots are never kept) |
| `send` | A request: `id` is the wire's user message, `parts` the messages it was composed of |
| `clear` | Wire messages `ClearOld` newly marked |
| `stretch` | The conversation goes on (Continue); `by` who continued it. The header opens the first |
| `queued` / `unqueued` | A message sent to the conversation that the model has not read, on disk before any window shows it, with its `queue` (`steer` or `follow_up`). `unqueued` takes ids out of their queue with a `reason`: `taken` (back to the person's box; the pictures go), `returned` (a stretch stopped: waiting for the box, the pictures stay) or `stopped` (another's message dropped). The `message` that reads it keeps the id |
| `end` | A stretch ended: the end, its summary, `met` (a scheduled task's condition held) |
| `model` / `thinking` | The person chose another model or level, from the next request; the last wins. A turn is priced with its own model |
| `compaction` | A summary: `first_kept`, `tokens_before`, `reason`, the model and usage, `details` (the app's appendix data) |
| `usage` | What a request used that no other entry keeps (a summary that was not applied) |
| `app` | A change of the app's own state (the operator's skills list, mode); the model never reads it |

- `Create`, `Open` (to append; cuts off a last line a crash cut short), `Append`, `Sync`, `Close`, `Remove` (the file and its pictures). Pictures the person sent are files in `<id>.pictures` next to it.
- Readers: `Load` (the `Snapshot` and the pending messages; an agent started from it builds the same next request as the one that wrote the file, `TestLoadedRequestEqualsLive`), `ReadOutline` (stretches, messages read, pending and returned, calls with their results, compactions, switches, context; for the window), `Stat`, `Peek` (the header and the last line), `List(dir, since)`.
- A crash: a turn whose calls were not all answered, and what follows it, is left out of `Load` and `ReadOutline` alike (`cut.go`); a message it had read is pending again. A `queued` message no `message` read and no `unqueued` took is pending; `Restore` gives the person's back (`returned`) and drops the others (`stopped`).
- `Load` applies `compaction` entries in file order. Lines are written with HTML escaping off.

## The runtime: `harness/runtime`

`runtime.AgentSession[A]` is one conversation: its stretches (one agent run each), the messages the person sends it, its file and its model. `A` is the app's part of the status: the operator's `taskState` (phone, screen, waiting, log, job row).

- `New` makes a conversation from a `Request` (ids, agent, task, by, `Config`, `Once`); `Start` runs its first stretch. `Restore` reads one back from its file, and `Start` then goes on with it, reading the file again at the start of each stretch. `EndInterrupted` writes the end of a file a restart cut off.
- `Status`, `Update`, `Changed` and `Wait` read and change the status under one lock, with a version.
- One `agent.Agent` per conversation, made by `New` or `Restore`; each stretch sets its model, key, level, prompt and tools.
- `Steer` and `FollowUp` queue a message in the agent's queues (`Status.Steering`, `Status.FollowUp`), with its pictures and the app's details, synced to the file as a `queued` entry before the status shows it. `ClearQueue(take)` takes the messages `take` accepts out of both queues, as pi's `clearQueue` does. `Stop` aborts; the person's queued messages go to `Status.Returned` and the others are dropped, as a restore of a conversation that was running does; `TakeReturned` hands them over. `Continue` starts a new stretch with a message. `SetModel` and `SetThinking` switch from the next request (writing the entry first). `Compact` makes the next request summarize first.
- **When a run would end with messages queued** the stretch starts another `agent.Run`, after a normal end only. Otherwise it asks `agent_before_settle`, and runs again when a handler sets `Continue` or messages were queued meanwhile and `CanContinue` holds. The queues close at the last look, under the session's lock: a message after it gets `ErrNotRunning`.
- `Streaming` is a copy of the answer as far as it came; it does not bump the version. `Status.Context{Tokens, Window, Estimated}` is how much of the window the conversation fills: the last answer's usage, estimated until an answer tells it and right after a summary. `Status.Compacting`, `Compactions`, `CompactFailed`.
- The runtime holds a model's turn back until its calls have their results, since whether a call was secret is known only from its result, then writes the turn and its results together; redaction (`Hooks.Redact`) touches only the file. It syncs at each `send` and at the end of a stretch. A write error stops writing for that stretch and is logged once; the conversation goes on.
- `Options` are what every conversation of an app shares: the key, the stream, `Resolve` (the app's model as the API needs it), `Compose`, `Compaction` (the app's part of summaries: `TurnStart`, `Details`), the usage log, the folder, `Go` (a goroutine the app waits for), `Notify` (never called under a lock) and `Streamed` (as an answer streams, at most every 50 ms).
- `Hooks` are the app's part: `Stretch` (asked for each stretch, returns `StretchHooks`: `Config`, `Extensions`, `Tools` (pi's tool allowlist: the registered tools the stretch has, kept in the registry's order), `CompactionInstructions` (pi's custom instructions of its summaries), `Prompt` (the app's part of the built system prompt: its preamble, sections and guidelines; the runtime adds the active tools, their snippets and guidelines, and `Options.Cwd`), `UI` (the extensions' `UIContext`, nil for a stretch nobody watches, which makes `HasUI` false), `OnError`, `On`, `End`), `Continue`, `Meta`, `Filed`, `Ended`, `Redact` and `Local` (a conversation that works on nothing outside its file: it never has a `Ref` and is `Continuable` all the same). `Options.Cwd` is the extensions' folder, which an app may give each conversation.
- Each stretch loads its `Extensions` into a runner of its own and installs it as pi's `AgentSession` does: `session_start` (`new` for the first stretch, `resume` after; the operator's phone extension connects there and gives the `Ref` with `SetRef`, and aborts with `EndCause` when it cannot), the file is created once the first stretch got that far, the active tools' definitions wrapped as the agent's tools, `BuildSystemPrompt` (pi's `system-prompt.ts`; a forced prompt goes as it is), `before_agent_start` (its messages go with the first request, after the opening, and its handlers may change the prompt's options; the phone extension's opening and its sections come from here), `tool_call` and `tool_result` as `BeforeToolCall` and `AfterToolCall`, `turn_end` as `FinishTurn` (its entries go with the next request, its `continue` makes one more), `context` as `TransformContext`, the agent's events as pi's, `agent_end`, `agent_before_settle` and `agent_settled`. `SetActiveTools` changes the tools from the next turn. An extension that aborts with `EndCause` ends the stretch with that end. `SendMessage` is pi's `sendCustomMessage`; `SetModel` and `SetThinking` fire `model_select` and `thinking_level_select`.
- `Config.Limits` (`Steps`, `Time`, `Cost`; tokens at `TokensPerDollar` for an unpriced model) are the app's to keep: the operator's `limits` extension.
- The usage log (`usage_log.go`, `model-usage.json`) counts requests, tokens and cost by day, provider and model, kept 180 days, never sent anywhere.

## Compaction

`harness/compaction` is pi's `compaction.ts`; `agent.ApplyCompaction` applies a summary to the wire, and `session.Load` replays it with the same function.

- **When**: before each request, the first of every stretch included, when the context (the last valid usage plus a chars/4 estimate of what follows) passes `window − 16384`; and once after a request the model could not read for its length, which then goes again. Never with an unknown window, nor when what it would keep is still above the threshold.
- **The cut**: back to about 20,000 tokens, never at a result, never after the call of the oldest of the 5 newest results (`KeepResults`), cleared or not. A turn starts at a message of the person or their agent, the operator's `task` and `resume`, or a summary; a phone stretch is one turn, so a cut usually splits it, and pi's split-turn summary (history plus turn prefix) applies.
- **The summary request**: pi's prompts, with pi's custom instructions as an additional focus when the stretch gives them, the conversation serialized without pictures or thinking (results cut to 2,000 characters), an earlier summary updated; the conversation's own model, key and level. A `length`, `error` or `refused` stop or a tool call is a failure.
- **Applying it**: the wire becomes the summary in pi's wrapper, then the kept tail. Kept assistant turns lose their thinking, opaque blocks, signatures and usage on the wire (Anthropic refuses edited history with thinking in it); the log keeps them whole.
- **Failure**: a threshold summary that fails is passed over (`Status.CompactFailed`); one that fails with an overflow, or a summary that leaves the context above the threshold, ends the stretch Failed ("the task outgrew what the model can read at once"). Stop during a summary writes nothing.
- **Cost**: the summary's usage counts as a turn's: status, stretch, usage log and the cost limit, live and restored; a summary that was not applied keeps its usage in a `usage` entry. The limits are checked again before the request.

The operator's part ([builtin-agent.md](builtin-agent.md#compaction)): the phone's custom instructions, and the details.

## Map to pi

| Package | pi |
|---|---|
| `ai` | `packages/ai/src`: `types.ts`, `models.ts`, `utils/event-stream.ts`, `utils/overflow.ts`, `utils/validation.ts` (`validation.go`) |
| `ai/api` | `packages/ai/src/api/*.ts`, `utils/sse.ts`, `utils/error-body.ts` |
| `ai/providers` | `packages/ai/src/providers/*.ts`, `models.generated.ts`, `env-api-keys.ts` |
| `models` | coding-agent `model-registry.ts`, `models-store.ts` |
| `agent` | `packages/agent/src`: `agent.ts`, `agent-loop.ts` (`agent_loop.go`), `types.ts`; the wire's side of compaction (`compaction.go`) |
| `compaction` | coding-agent `core/compaction/compaction.ts`, `utils.ts` |
| `session` | coding-agent `session-manager.ts`: `session_manager.go`, `entries.go`, `context.go` (`buildSessionContext`), `load_entries.go` (`loadEntriesFromFile`), `list.go` (`SessionManager.list`) |
| `frontmatter` | coding-agent `utils/frontmatter.ts` |
| `schema` | `packages/schema/src`: every file but `typebox-static.ts`; `formats/` as `formats.go`, `format_*.go` and `idna_*.go`. Values are JSON values, so bigint, bytes and undefined are left out; patterns run as RE2 (`ecmaRegexp`) |
| `skills` | coding-agent `core/skills.ts` |
| `extensions` | coding-agent `core/extensions/types.ts` (`types.go`, `events.go`), `runner.ts` (`runner.go`), `tools/tool-definition-wrapper.ts` and `event-bus.ts` (`wrapper.go`); the API's methods (`api.go`) |
| `runtime` | coding-agent `core/agent-session.ts` (`agent_session.go`, and the runner's binding, `host.go`), `system-prompt.ts` (`system_prompt.go`), `resource-loader.ts`'s context file and `APPEND_SYSTEM.md` of one folder (`resource_loader.go`); the usage log is ours |
| `tools` | coding-agent `core/tools/`: `read.ts`, `write.ts`, `edit.ts`, `edit-diff.ts`, `ls.ts`, `find.ts`, `grep.ts`, `truncate.ts`, `path-utils.ts`, `file-mutation-queue.ts`, `index.ts` (`tools.go`); `utils/mime.ts` and `image-process.ts` (`image.go`, the resizer injected); jsdiff 8.0.4's line diff and patch (`diff.go`); minimatch 11.0.9 and brace-expansion (`glob.go`). ripgrep's and fd's work is `walk.go`, `ignore.go` and the local search in `grep.go` and `find.go`; `text.go` decodes as Node and ripgrep do |

A file takes pi's name, in snake_case, only where it is a 1:1 counterpart. Topical files keep theirs. `session`'s `outline.go`, `inbox.go` and `cut.go`, `schema`'s `values.go` and `format_url.go`, and `golden`, are ours.

## Deviations from pi

1. The OpenAI-family route and the learned table (`ai/api/route.go`, `ai/learned.go`).
2. `clear.go`, `check.go` and typed errors are ours; `refused` is a stop reason, and an unknown stop reason is `stop`.
3. Session files are a flat list (no `parentId`), with type `"transcript"` and version 2.
4. `outline` and `peek` are views we added.
5. The runtime holds back unanswered calls until their results come, and redaction is a hook that touches only the file.
6. Message kinds are open strings.
7. Skills carry metadata, reserved names and built-in fallbacks (guides).
8. Error texts keep Automan's wording at the operator.
9. Many conversations: the registry is the operator's.
10. A conversation runs in stretches on one agent, each with the tools and prompt of the moment; `Continue` starts one.
11. The queues live in the file as `queued` and `unqueued` entries; a restore, and Stop, give the person's unread messages back (`Status.Returned`) and drop others'. Queued messages go on after a normal end only. `ClearAll*` return what they took.
12. The agent owns the wire, and `Load` replays compactions with the same function.
13. A compaction never cuts after the call of the oldest of the 5 newest results; a turn starts at the person's or an agent's words; the app says what the summary reads of a result (status line and 500 characters, not 2,000) and what it keeps verbatim (`compaction.Hooks`); kept turns lose their thinking; a picture counts 6,000 characters.
14. A typed model's capabilities come from Settings › Providers at resolution (`models.Store.Describe`), not from the session file.
15. The thinking entry keeps the person's choice and requests clamp it; Anthropic's off is per-model data; the mid-conversation effort goes to Anthropic's own address only.
16. Streaming does not bump the status version; it has its own throttled callback. Tool arguments are not parsed while they stream.
17. `OpaqueContent` keeps Anthropic's `fallback` block; before the last fallback block only text and fallback blocks are the turn's, so the declining model's calls are not run. `ImageContent.Data` is bytes.
18. A Responses turn of the request's model goes item by item without item ids (`store: false`); a Responses `ToolCall.ID` is the `call_id` alone.
19. `schema` validates JSON values as encoding/json decodes them (any Go number and any slice count too), so bigint, bytes and undefined are left out; keys are walked by name, as Go maps keep no order; patterns are translated to RE2 (`ecmaRegexp`), and one that needs lookaround or backreferences fails as a bad pattern does; `$id`/`$ref` resolution and `URL.canParse` are on `net/url`; NFC is `golang.org/x/text/unicode/norm`'s; one `Validator` type, whose `Coerce` needs `CompileOptions.Coerce`, and safe for concurrent use. `ai` keeps tool validators by the schema's JSON, not weakly by the schema object.
20. The extension runner leaves out what needs a terminal, a command line, loading code at run time, bash, a session tree, one session at a time, slash commands, codemode or cache warming ([agent-tools.md](agent-tools.md) §1). Extensions are Go values the agents' definitions name. Each stretch has a runner of its own, so `session_start` fires per stretch. The prompt is one string per stretch; its default preamble names Automan, an app may give its own (`BuildSystemPromptOptions.Preamble`, which keeps the tools and rules where `CustomPrompt` drops them), and it has no `docs` section. A session with no `Cwd` has no `<cwd>` section. `BuildSystemPrompt` returns pi's error for a bad section name. The resource loader is only its context file (`LoadContextFile`, pi's names in pi's order) and `APPEND_SYSTEM.md` (`LoadAppendSystemPrompt`) of one folder: no walk up from the `cwd`, no `SYSTEM.md`.

## Working on it

- Refactors keep the request goldens byte-identical: `harness/ai/api/testdata/requests` (`TestRecordedRequests`), the operator's `testdata/requests` (`TestRecordedRunner`) and `testdata/operator` (`TestRecordedOperator`, the system prompt and tools). Pin behaviour in a commit of its own before a refactor. A change of goldens on purpose is alone in its commit, reviewed with a structural JSON diff.
- `-update` rewrites goldens; run plain `go test` and check `git status -- '*/testdata/*'`.
- `TestStreamFixtures` runs every SSE fixture (`ai/api/testdata/sse`, each with a golden of its events) at every chunk size with LF, CRLF and CR; `ai/api/apitest` turns a fake server's whole answer into each API's stream for the layers above.
