# Plan: compaction, streaming and thinking levels

Status: approved 2026-12-04 (§7); built 2026-12-05 but for the window (B-S, B-C), which waits for the UI. The deviations are at the end. Part of the harness foundation (`harness-extract-plan.md`). The rules there hold: no attribution in code, no compatibility code, short comments.

## Verification (2026-12-04)

The Anthropic facts below were checked against the claude-api reference (model-migration guide, "Migrating to Claude Opus 5.5", "Migrating to Claude Sonnet 5.5", "Breaking change 3").

- **Opus 5.5 thinking.** `{type:"disabled"}` returns 400 at every effort, so effort is the only lever. On Sonnet 5.5, off is `{type:"between_tools"}`, accepted at effort `high` or below, with no other field.
- **Display.** `display` defaults to `"omitted"` on Opus 5.5 and Sonnet 5.5. Opus 5.5 also returns the notes it writes between tool calls as progress-update `thinking` blocks, and under `"omitted"` those are empty.
  - `harness/ai/api/anthropic_messages.go` sets no `display`, so today on the default model a step's note (`noteOf` of the turn's text) can be empty. A8 must fix this (D5).
  - `display:"updates"` (beta `thinking-display-updates-2026-08-18`) returns only the progress notes. `"summarized"` returns them mixed with reasoning summaries.
- **The history-editing check.** Editing or removing an earlier turn invalidates every later thinking block. Accounts created on or after 2026-08-31 are enforced on Opus 5.5 and Sonnet 5.5, and get a 400.
  - Server-side context editing (our `clear_tool_uses` on Anthropic's own API) and server-side compaction (beta `compact-2026-01-12`, whose `instructions` take our own prompt) are not edits.
  - Client-side keep-tail compaction is allowed if the kept turns lose their thinking blocks, as §1.3 step 6 does. Anthropic's recommended client-side shape is a summary plus the new turn, with nothing else replayed. Dropping thinking once at a compaction "has little effect".
  - Do not compact in the middle of a tool round.
- **Effort.** Changing the top-level `output_config.effort` invalidates the messages cache. A per-message effort system message (beta `mid-conversation-output-config-2026-07-01`; Opus 5.5 and Sonnet 5.5 with thinking on) does not.


## 0. Findings that change the approved plans

1. **On the default model, Claude Opus 5.5, thinking cannot be turned off.** `thinking:{type:"disabled"}` is a 400 at every effort level. On Claude Sonnet 5.5 "off" is spelled `thinking:{type:"between_tools"}`. So `llm-refactor-plan.md` §2.4 ("Anthropic official, off → `thinking disabled`") is wrong for Anthropic's current models. "Off" has to come from per-model data, as pi does it: a level map where `off:null` means "not offered", and `getSupportedThinkingLevels` / `clampThinkingLevel` in `ai/src/models.ts:1316-1348`.
2. **Thinking text is empty by default on Anthropic's current models.** `display` defaults to `"omitted"`, so thinking blocks arrive with no text. "Watch the agent think" therefore needs `thinking:{type:"adaptive", display:"summarized"}`, which is what pi sends (`anthropic-messages.ts:1426-1459`). It costs nothing extra but changes the request.
   - Related: on Opus 5.5 the text the model writes between tool calls arrives as thinking blocks. `noteOf(e.Message.Text())` (`internal/operator/operator.go`, on `TurnEnd`) may already be empty there, which would leave `Step.Note` blank. Check this with a real key.
3. **Anthropic's preserved-thinking check rejects edited history.** It ties replayed thinking blocks to an unedited history and is enforced for accounts created after 2026-08-31. A client-side compaction rewrites the history, so after one the kept turns must be replayed without their thinking (see §1.4). Anthropic also offers server-side compaction (beta `compact-2026-01-12`); that choice is D1.
4. **pi's "turn" is one step for us.** Our wire adds a user message after every send, even an empty one (`agent/loop.go` `send`, worktree), so a pi turn is a single step here. Split-turn detection needs our own definition of where a turn starts (§1.3).
5. **ClearOld only flags old results.** It sets `Cleared` and drops picture bytes but keeps result text (`harness/ai/clear.go:126`, `forgetPictures` at `:209`). The session file never stores tool screenshots, only their count (`session/entries.go:83` `Screens`). So the summarizer can still read old result text, and after a restart old screenshots are already gone.
6. **A 1M-token window rarely fills before the cost limit hits.** On Opus 5.5 (1M window, $0.20/M cache reads), pi's trigger fires near 984k tokens. At that size each step costs about $0.20 against a $2 per-stretch limit (`DefaultMaxCost`, `internal/operator/config.go`). Compaction will mostly fire on 128k–272k-window models. For the 1M models the real issue is cost per step; the owner kept pi's threshold (D2).

## 1. Automatic compaction

### 1.1 Where it lives

| Piece | Place | pi source |
|---|---|---|
| Pure logic: settings, `EstimateTokens`, `EstimateContextTokens`, `ShouldCompact`, `FindCutPoint`, `Prepare`, `Compact`, `Serialize`, the prompts | new `harness/compaction/` with `compaction.go`, `serialize.go`, `prompts.go` | `coding-agent/src/core/compaction/compaction.ts`, `utils.ts` |
| Applying a summary to the wire; the `Compact` hook; the `Compacted` event | `harness/agent/compaction.go` | `agent/src/types.ts:271-283` (`prepareRequest`); `agent-loop.ts:195-247` |
| `compaction` entry, and `Load` applying it | `harness/session/entries.go`, `context.go` | `session-manager.ts:91-104` (`CompactionEntry`), `:461-464`, `buildContextEntries` (`:476-519`), `appendCompaction` (`:1300-1325`) |
| Policy: threshold before each request, overflow retry, cost, Status | `harness/runtime/compaction.go` | `agent-session.ts:863-872` (`_compactBeforeNextAssistantResponse`), `:3169-3283` (`_checkCompaction`), `:3295-3460` (`_runAutoCompaction`), `:2986-3110` (`compact`) |
| Overflow detection | `harness/ai/overflow.go` (already llm A9) | `ai/src/utils/overflow.ts:147-180` |
| The phone summary prompt, the deterministic details, result serialization | `internal/operator/compaction.go` | stands in for `utils.ts` file-ops (`compaction.ts:60-88`, `:1036-1038`) |

Import table: add `compaction → ai, agent` and `runtime → compaction`. `compaction` works on the agent's wire, not on session entries, so it never imports `session`.

**Deviation: the agent owns the wire.** pi rebuilds every request from the session projection (`agent-session.ts:874-890`). Our agent owns the wire (`agent/agent.go:15`), and `TestLoadedRequestEqualsLive` pins file and memory as equal. So the agent applies a summary, and `session.Load` replays the same function: one `agent.ApplyCompaction(wire, ids, c)` used by both.

### 1.2 Data shapes

```go
// harness/compaction
type Settings struct {
	Enabled          bool
	ReserveTokens    int64 // 16384, compaction.ts:126-130
	KeepRecentTokens int64 // 20000
}

type Prompts struct{ System, Summary, Update, TurnPrefix string } // defaults: pi's, unchanged

type Hooks struct {
	Prompts   Prompts
	TurnStart func(m agent.Message) bool        // which log kinds start a turn
	Result    func(r ai.ToolResultMessage) string // what the summary reads of a result
	Details   func(prev json.RawMessage, summarized []agent.Message) (json.RawMessage, string) // data, appendix
}

// harness/agent
type CompactReason string // "threshold" | "overflow" | "manual"

type CompactRequest struct {
	Reason   CompactReason
	Wire     []ai.Message // as the next request sends it
	IDs      []string
	Messages []Message // the log
	Model    ai.Model
	Usage    *ai.Usage // last answer's usage after the latest summary; nil = estimate
}

type Compaction struct {
	Summary      string // the model's text plus the appendix, without the wrapper
	FirstKept    string // wire id
	TokensBefore int64
	Model        ai.Model // that wrote the summary
	Usage        ai.Usage // of the summary request(s)
	Details      json.RawMessage
}

// Config.Compact: nil result = nothing to do.
// Compacted{Message Message (KindSummary), Compaction Compaction} is a new event.

// harness/session: Entry for TypeCompaction = "compaction".
// Reuses ID (the summary message's id), Summary, Model, Usage, and adds:
//	FirstKept    string          `json:"first_kept"`
//	TokensBefore int64           `json:"tokens_before"`
//	Reason       string          `json:"reason"`
//	Details      json.RawMessage `json:"details,omitempty"`

// harness/runtime: Status[A] gains
//	Context     Context        // A9: {Tokens, Window int64; Estimated bool}
//	Compacting  *Compacting    // {Reason, Started}; nil when idle
//	Compactions []CompactionAt // {At, Reason, TokensBefore, TokensAfter, Cost, Tokens}
```

### 1.3 The algorithm, ported

1. **When.** The agent calls `Config.Compact` before each request. That includes the first send of every stretch, which covers Continue (pi `_prepareRun`, `agent-session.ts:2034-2038`). It runs before the agent takes the queue, so messages the person sends while a summary is written still go into the next request (pi polls steering after preparation, `agent-loop.ts:208-213`).
2. **The threshold.**
   - Context tokens = the last valid usage (`input + output + cacheRead + cacheWrite`, skipping error, aborted and zero-usage answers) plus a chars/4 estimate of the messages after it (`compaction.ts:140-224`).
   - The trigger is `tokens > window − reserve` (`:267-270`).
   - Usage from before the latest summary is ignored. pi guards against stale usage at `:227-264` and `agent-session.ts:3186-3193`; our agent and `Load` simply reset the last usage when a summary is applied.
3. **Estimating.**
   - pi's `estimateTokens` (`:298-350`).
   - Deviation: an image counts as 6000 chars (`imageChars`, `clear.go:22`, about 1,500 tokens for a phone screenshot), not pi's 4800 (`:276`).
   - A cleared message counts as `ClearedText`.
4. **The cut** follows pi's `findCutPoint` (`:448-505`): walk back to `KeepRecentTokens`, never cut at a tool result, and keep a result's call with it.
   - Phone deviation 1: the cut never falls after the call of the oldest uncleared result. ClearOld keeps the last 5 results verbatim (`KeepResults`) because the model still needs those screens, and 5 × (1.5k image + ~2k text) is close to pi's 20k anyway.
   - Phone deviation 2: a turn starts at a send whose parts hold the person's or an agent's words (`KindSaid`, plus the operator's `KindTask`/`KindResume`, via `Hooks.TurnStart`). Automan's guides, notes and nudges do not start one.
   - A phone stretch is then one turn, so a cut usually splits it. That triggers pi's split-turn path: a history summary plus a turn-prefix summary, merged (`:984-1031`, prompt `:931-946`).
5. **The summary request** follows pi's `generateSummaryWithUsage` (`:698-758`):
   - system `SUMMARIZATION_SYSTEM_PROMPT` (`utils.ts:162`);
   - one user message `<conversation>…</conversation>`, then `<previous-summary>` when there is one, so an earlier summary is updated (`:542-585`);
   - no images and no thinking (`serializeConversation`, `utils.ts:121-157`);
   - no prompt cache (pi `cacheRetention:"none"`, `:620-644`; for us `ai.Options.CacheRetention`);
   - the conversation's own model and thinking level (`createSummarizationOptions`, `:597-618`).
   - A `length` or `error` stop, or a tool call, is a failure (`getSummarizationFailure`, `:587-595`).
   - Phone deviation: results are serialized through `Hooks.Result`. The operator sends the status line plus 500 chars, not pi's 2000 (`utils.ts:95`). Screen dumps are stale and would blow up the summary input over hundreds of steps. Cleared results are serialized from their kept text, not the placeholder, because the summary must know what each action did.
6. **Applying it.**
   - New wire: `[UserText(prefix + summary + suffix)]` followed by `wire[firstKept:]`, with pi's wrapper text from `coding-agent/src/core/messages.ts:11-17`.
   - The summary is also a `KindSummary` log message; the kind already exists for this (`agent/message.go:36-39`).
   - Kept assistant turns are replayed as a foreign model's: their Thinking, Opaque blocks and signatures are dropped (finding 3; the same rule as `transform-messages.ts:130-156`).
   - Cleared marks stay. The recorder writes the `compaction` entry after the forced held turn and before the next `send` entry.
7. **Overflow** (pi cases 1 and 2, `agent-session.ts:3221-3260`):
   - Applies when `ErrOverflow`, a silent overflow, or a length stop with zero output comes from the same model (`overflow.ts:147-180`).
   - Compact with reason `overflow` and retry the request once. A second overflow ends the stretch Failed with today's "the task outgrew what the model can read at once" (`anthropic_messages.go`, `mapStopReason`).
   - An overflow answer from another model does not trigger compaction (`:3176-3184`).
   - A summary that leaves the context still above the threshold ends the stretch the same way: no loop.

### 1.4 Phone questions

**Screenshots and ClearOld: keep both, as two tiers.**
- ClearOld (and Anthropic's `clear_tool_uses` edit, `anthropic_messages.go:147`) is free and lossless where it matters. It drops stale screens, which are wrong information about a phone that has moved on, and keeps every action and intent verbatim. It clears in batches so the prompt cache survives until the next clear.
- Compaction costs a model call and loses detail. It is for what ClearOld cannot remove: hundreds of assistant turns and guides.
- With ClearOld, a step leaves roughly 0.5–1.5k tokens behind, so a 128k window fills after about 100 steps (one long stretch) and 1M after about 1000.
- Compaction must not replace ClearOld. Waiting for compaction to remove screens would mean 1.5k extra tokens per step, cached at $0.20/M on every later request, until the window fills.

**What the summary keeps about the phone.**
- The model writes pi's sections (Goal, Constraints & Preferences, Progress, Key Decisions, Next Steps, Critical Context), reworded for the phone:
  - "Preserve exact names, numbers, amounts, addresses and text typed" in place of "file paths, function names";
  - a new `### Done on the phone (cannot be undone): messages sent, payments, posts, deletions, settings changed. Never repeat these.`
- Code then appends sections, the way pi appends file lists (`compaction.ts:1036-1038`), carried across compactions through `Details` (`:60-88`):
  - **The person's words**: the task and every `KindSaid` message, verbatim, capped at 2000 chars each. Always the task's own words, then the newest.
  - **Done with the person's approval**: steps that ran after an approval, with intent, time and status; the newest 50, plus a count of earlier ones.
- The current app and screen are not summarized: the kept tail always holds the latest screens (the cut rule in §1.3).
- The approval policy is a backstop: a repeated payment asks the person again.
- To check: whether an approved step can be told apart in the session file. `phoneResult.approvalID` (`tools.go:123`) is not written today; if the result text does not show it, the redactor's result entry must carry it.

**Which model writes the summary (D3).** The conversation's own, as pi does. That model has a key, reads its own history best, and a cheaper one may not exist (one key per person). Example cost on Opus 5.5 at 200k context:
- The summary input is about 100k tokens uncached, $0.40, plus about 3k tokens of output, $0.06.
- Each later step drops from about $0.04 of cache reads to about $0.006.
- So a compaction pays for itself after roughly 14 steps.

**The cost limit.**
- Summary usage counts like a turn: in the run's counters (`agent/loop.go` `count`), `Status.Cost/Tokens`, `Stretch.Cost` and the `UsageLog`. pi counts it in session totals (`usage-totals.ts:81-83`).
- Tokens of an unpriced model count at `TokensPerDollar`.
- The limit is checked again after a summary and before the request. If the summary used up the budget, the stretch ends with Cost, the summary is already on disk, and the next Continue starts compacted.
- Summary time counts against MaxTime. Stop cancels it and writes nothing.

**When compaction fails.**
- Threshold reason: carry on uncompacted. The request is still below the window; the failure is noted on `Status` live and is not persisted, the way pi only emits it (`:3430-3455`).
- Overflow reason, or a second failure: the stretch ends Failed with ErrOverflow.
- A crash in the middle writes no entry, and the next request compacts again.
- `post` keeps retrying 429 and 5xx answers for the summary request.

**Model switching (D4).**
- Recommended: refuse only when the summary input cannot fit the new model.
  - `SetModel` estimates both the context and the serialized summary input.
  - If the context is at or below the new threshold, or the summary input fits `newWindow − reserve`, the switch is allowed. The next request then compacts with the new model, as pi does: the threshold is measured against the current model before each request (`agent-session.ts:854-872`).
  - Otherwise it returns `ErrTooLong`.
- This narrows llm plan decision 3. pi lets the summary request itself fail.

**Restore after a restart.**
- `Load` applies compaction entries in file order. A later summary already includes the earlier ones.
- `Status.Compactions` comes from the entries.
- `Status.Context` comes from the last usage after the latest compaction, or else from the estimate (`Estimated:true`).
- The redactor's `Text` scrubs the summary and the details before they are written, so the file holds the mask while the live wire holds the text. That is the same gap other entries already have (plan §12, deviation 6).

## 2. Streaming events

### 2.1 Where it lives

| Piece | Place | pi source |
|---|---|---|
| The full event set: `TextStart/Delta/End`, `ThinkingStart/Delta/End`, `ToolCallStart/Delta/End`, `Done`, `Error`, each with `ContentIndex` and `Partial` | `harness/ai/event.go` (extends today's events) | `ai/src/types.ts:856-872` |
| SSE decoder (LF, CRLF and CR; splits across chunks; comments; multi-line `data`) | `harness/ai/api/sse.go` | `utils/sse.ts:13-84` |
| Anthropic parsing | `api/anthropic_messages.go` | `anthropic-messages.ts:826-1065` |
| Chat Completions parsing (`[DONE]`, `include_usage`, reasoning fields, tool calls by index, all blocks finished at stream end) | `api/openai_completions.go` | `openai-completions.ts:306-645`, `:758-760` |
| Responses parsing (slots by `output_index`, blocks end at `output_item.done`) | `api/openai_responses.go` | `openai-responses-shared.ts:545-873` |
| `MessageStart`, `MessageUpdate`, `MessageEnd` events | `harness/agent/event.go`, `agent_loop.go` | `agent-loop.ts:390-479`, `agent.ts:575-622` |
| The streaming message, throttled Notify | `harness/runtime/agent_session.go` | `agent.ts:71-75` (`streamingMessage`); `agent-session.ts:1238-1258` (persists only at `message_end`) |
| The live row in the thread | `ui/threadview.go` | `interactive-mode.ts:3748-3846`; TUI 16 ms minimum interval (`tui/src/tui.ts:617,1193-1210`) |

### 2.2 Shapes and rules

- **`iter.Seq` with no goroutine.** The SSE loop calls `yield` directly. A `Partial` is a value, and anything that keeps one past the callback clones `Content`; strings are shared safely. `strings.Builder.String()` per delta is O(1).
- **No partial tool arguments.** pi parses arguments as they stream (`streaming-json.ts:109-505`). Deviation: a phone call's arguments are under 200 bytes, and Anthropic buffers tool input unless `eager_input_streaming` is set, which we don't. So `ToolCallDelta` carries the raw text, and arguments are parsed once at the end with pi's repair, `parseToolCallArguments` (`json-parse.ts:106-123`). That saves porting about 500 lines.
- **Agent events.** `MessageStart{Partial}`, `MessageUpdate{Partial, Event}` and `MessageEnd{Message}` fire for the model's answer only, including a failed one. `MessageAdded` stays the log event. The recorder ignores the first three. Tools run after `Done`, as in pi (`agent-loop.ts:251-278`).
- **Runtime.**
  - `func (s *AgentSession[A]) Streaming() (ai.AssistantMessage, bool)` returns a snapshot under the lock.
  - Streaming does not bump `Status.Version`, because `Wait`, the MCP pollers and the phone cores would wake on every delta.
  - Notify is throttled to one call per 50 ms per session, with the trailing call guaranteed, plus an immediate one at start and end.
  - `ui.Pilot` gains `Streaming(id)`.
  - To check: whether MyGo merges several `Invalidate` calls into one frame (`ui/run.go:725-745`).
- **Who gets deltas.** Only the desktop thread view.
  - The phone cores push their whole `State` on each change at 10/s at most (`internal/standalone/control.go:371-391`); deltas would cost battery and bandwidth for an app that shows steps, not prose.
  - MCP agents poll and would spend tokens reading partial text.
  - Every request still streams; there is no second, non-streaming path.
- **Persisted.** Nothing from deltas, as in pi. An aborted partial is not persisted either: the thread has no item for it.
- **Requests.**
  - Anthropic and Responses gain `"stream":true`.
  - Chat Completions gains `"stream":true,"stream_options":{"include_usage":true}`, unless the compat flag `SupportsUsageInStreaming` is false.
  - `requestOnce`'s 5-minute total timeout (`json_request.go:42`) becomes an idle timeout of about 2 minutes without a byte; the time limit governs the rest.
  - Non-2xx bodies are read as today, so the picture retry, `ErrNoTools` and the move to Responses stay decided before the stream starts.
  - A 2xx answer that is not `text/event-stream` is `ErrBadAnswer`.
- **A connection dropped mid-stream (D8).** Today `post` retries a body that fails mid-read. Recommended: the agent loop retries a transient error (`ErrUnreachable`, `ErrServer`, `ErrRate`) up to 2 times. It emits `MessageEnd` for the failed partial, which never joins the wire, then starts again. This is pi's auto-retry (`agent-session.ts:3935-3939`, `:3990-4030`).

### 2.3 Goldens and tests

- **Goldens.** Every file in `testdata/requests` (61) and in the operator `runner-*` and `operator/*` goldens gains the stream keys, in one (G) commit, checked with a structural diff that may show only `stream` and `stream_options`.
- **Fake servers.** The test servers (`requests_golden_test.go`, `answer`) learn to encode an `answer` as each API's SSE.
- **Fixtures.** Add `harness/ai/api/testdata/sse/<api>-<case>.sse`:
  - hand-written from the documented sequences: text, thinking with `signature_delta`, `redacted_thinking`, tool use, `fallback`, refusal, `max_tokens`, `event: error` mid-stream, usage only in `message_delta`;
  - for Chat: `reasoning_content` (DeepSeek, Kimi), tool calls by index, a usage chunk, and no finish reason;
  - for Responses: a reasoning summary, `output_item.done` overwriting text, `response.incomplete`, `response.failed`;
  - plus one real capture per API with ids scrubbed. pi has no recorded fixtures; it builds payloads inline (`ai/test/anthropic-sse-parsing.test.ts`).
- **Tests.** Every fixture is fed at every chunk size from 1 byte up, with LF, CRLF and CR line endings, and must give identical events (pi `sse.test.ts:13-28`). Each fixture's `Done` message must equal the golden content blocks.

## 3. Thinking levels

### 3.1 Where it lives

| Piece | Place | pi source |
|---|---|---|
| `ThinkingLevel` (`off`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`); `ThinkingLevelMap` | `harness/ai/types.go`, `models.go` | `providers/model-schema.ts:16-40,110-112` |
| `SupportedThinkingLevels`, `ClampThinkingLevel` (search upward, then downward) | `harness/ai/models.go` | `models.ts:1316-1348` |
| Anthropic mapping | `ai/api/anthropic_messages.go` | `:1071-1139`, `:1349-1350`, `:1426-1459`; mid-conversation effort `:1717-1730` |
| Chat Completions formats (openai, deepseek, qwen, zai, openrouter…); `requiresReasoningContentOnAssistantMessages` | `ai/api/openai_completions.go`, `openai_completions_reasoning.go` | `:803-903`, `detectCompat` `:1537-1640`, replay `:1232-1308` |
| Responses: `reasoning:{effort, summary:"auto"}`, `include:["reasoning.encrypted_content"]`, off = `effort: map.off ?? "none"` | `ai/api/openai_responses.go` | `:388-406` |
| Per-model data (`reasoning`, the level map, compat) | `ai/providers` catalog (A10) | `catalog/families/anthropic.ts:42-127`, `deepseek.ts:6-21`, `kimi.ts:22-36`, `zai.ts:18-43`, `openrouter.ts:72-95` |
| `SetThinking`; the `thinking` entry; restore | `runtime/model.go`, `session/entries.go` | `agent-session.ts:2834-2907`; `session-manager.ts:69-72`, `:418-433` |

```go
type ThinkingLevelMap map[ThinkingLevel]*string // absent: the API's default; nil: not offered

// Model gains Reasoning bool, Levels ThinkingLevelMap and
// Compat{ThinkingFormat, ReasoningField, RequiresReasoningContent, ForceAdaptive, MidConvoEffort}.
// runtime.Config.Thinking ai.ThinkingLevel is what the person chose.
// session TypeThinking = "thinking", carrying Thinking string.
```

### 3.2 Rules

- **Clamp per request, not when the level is set.** Deviation from pi (`setThinkingLevel` clamps and records the result): the entry keeps the person's choice and the request clamps it. Switching back to a model brings their choice back. `Status` shows the effective level.
- **Anthropic.**
  - Adaptive models get `thinking:{type:"adaptive", display:"summarized"}` plus `output_config.effort` (`low`…`max`).
  - "Off" is offered only when the map has an off value. That value is the thinking type (`between_tools` on Sonnet 5.5); deviation: pi always sends `disabled`. Opus 5.5 has `off:null`.
  - Medium stays today's effort, so only the `display` addition changes the goldens.
- **Mid-task level changes.**
  - Llm decision 7 allows changing the level mid-task.
  - A changed top-level effort invalidates Anthropic's messages cache. At 200k tokens on Opus 5.5 that is about $1 of cache write, against about $0.04 of cache read.
  - Recommendation: port pi's mid-conversation effort messages for models with `MidConvoEffort` (beta `mid-conversation-output-config-2026-07-01`).
- **Replay** is unchanged (A5 transform): the same model replays thinking with its signatures; another model's thinking is dropped; DeepSeek gets `reasoning_content:""`. After a compaction, the kept turns are treated as a foreign model's.
- **The default** comes from a new Ask Automan setting, `PilotThinking` (default medium), into `Config.Thinking`.
  - The standalone `StartRequest.thinking` is optional, as the llm plan says.
  - A conversation's `thinking` entry, the last one winning, overrides the default after a restart.
- **The UI** is the composer mockup's menu (`docs/notes/mockups/composer.html:169,222,244`).
  - It shows {Off, Low, Medium, High} ∩ what the model supports. On Opus 5.5 that is Low/Medium/High; on DeepSeek V4, Off/High.
  - The button is disabled for a model without reasoning; the badge is the effective level.
  - en, zh-Hans and ja locales.
- **Cost.** Thinking tokens are billed as output tokens, whatever `display` says. Effort is the lever. The summary request uses the conversation's level (pi).

## 4. Order of work

Plan steps 1–4 stand. The new commits:

| When | Commit | Depends on | Parallel with |
|---|---|---|---|
| After step 2 | S1 `feat(ai): SSE decoder` (+ fixtures and the chunk-split test) | `harness/ai` | step 3 |
| After 3.1 | C1 `feat(compaction): harness/compaction after pi's compaction.ts` (pure, unit tests) | `agent` types | step 3, S1 |
| A4/A10 | the level map and compat in the catalog | — | — |
| Step 4 | A5, A6, A7 (G), as planned | — | — |
| | A8 (G) `feat: the conversation's reasoning level`: clamping, `SetThinking`, entry, `display:"summarized"`, mid-conversation effort | A5 | B3 |
| | A9 `feat(runtime): context and overflow`: `Status.Context`, `overflow.go` | — | — |
| | S2 (G) `feat(ai/api): stream every API`: SSE parsing for all three, the `stream` keys, idle timeout, fake servers emit SSE | S1, A7 | C2–C3 |
| | S3 `feat(agent): message start, update and end`, plus the mid-stream retry (D8) | S2 | |
| | S4 `feat(runtime): the streaming message` (`Streaming()`, throttled Notify) | S3 | |
| | C2 `feat(agent): compaction of the wire` (hook, apply, `Compacted`) | C1, 3.5a | S2 |
| | C3 `feat(session): compaction entry` | C2 | |
| | C4 `feat(runtime): automatic compaction` (threshold, overflow retry, cost, Status, refined `SetModel` `ErrTooLong`) | C3, A9 | |
| | C5 `feat(operator): the phone's summary` (prompts, `Result`, `Details`) | C4 | |
| | B-S `feat(ui): the model's words as they come`; B-C `feat(ui): summarized steps in the thread` (an `itemCompaction`, "summarizing" in the live run); locales | S4, C4 | |
| | `docs(notes): compaction, streaming, thinking` with the deviations | | |

The (G) commits go one at a time, in the order A5, A6, A7, A8, S2.

## 5. Tests that pin behaviour

- **compaction**:
  - `FindCutPoint` table: never at a result; never after the oldest uncleared result; a split turn; one result larger than the budget keeps its call.
  - Estimate with images and cleared results.
  - Iterative update carries the previous summary and `Details`.
  - A `length` stop, an `error` stop or a tool call fails.
  - `Serialize` uses kept text for cleared results and drops thinking and images.
- **agent**:
  - Apply gives `[summary] + tail`, with thinking and signatures gone from kept turns and the usage reset.
  - The steer queue is taken after a compaction.
  - An overflow compacts and retries exactly once.
  - A threshold failure still sends the request.
  - The limit is checked after the summary.
- **session**: `TestLoadedRequestEqualsLive` over one compaction and over two; restoring a file with a compaction then a cut turn.
- **runtime**:
  - Summary cost is in `Status.Cost`, `Stretch.Cost` and `UsageLog`, live and after a restart.
  - Stop during a summary writes nothing.
  - `SetModel` refuses or allows by both estimates.
  - The `thinking` entry: last wins, clamped per model, survives a switch away and back.
  - `Streaming()` does not change `Version`; at most 21 Notifies per second over 1000 deltas.
- **operator**:
  - A golden of the phone summary request.
  - `Details` keep the task verbatim and the approved steps across two compactions.
  - The leak test covers the summary and the details.
- **ai/api**: SSE fixtures × every split; `reasoning-*` request goldens; clamp tables (`models.ts` cases: DeepSeek low → high, Opus 5.5 off → low).
- **ui**: thread states for streaming, compacting and compacted; the reasoning menu per model; screenshots in each language.

## 6. Risks

- **Preserved thinking.** The Anthropic history-editing check vs our ClearOld at custom addresses and our compaction. Mitigation: kept turns lose their thinking. Verify with a real key on an enforced account.
- **Irreversible repeats after a summary.** Mitigated by the "Done on the phone" section, the deterministic approved-steps list, and approvals.
- **Summary quality on small models.** It is the model's own summary. Pin the operator prompt with a golden and review summaries of real tasks.
- **Each service streams a little differently.** DeepSeek, Kimi, Qwen, GLM and local servers differ (no `include_usage`, no `finish_reason`, reasoning field names). Compat flags come from data; check by hand with keys.
- **Estimate errors** cause an overflow at request time; the overflow path recovers once.
- **UI cost** of redrawing at 20 Hz on large threads. Measure; the live row could get its own invalidation.
- **Golden churn.** Five (G) commits in a row; structural diffs only.
- **The beta features** (mid-conversation effort, `display`, server-side compaction) may change.

## 7. Decisions

Decided by the owner on 2026-12-04.

- **D1. Compaction is client-side for every provider,** including Anthropic's own API. One phone prompt, the deterministic appendix, kept turns without their thinking. Server-side compaction was not chosen.
- **D2. Compaction triggers only at pi's threshold, `window − 16384`.** There is no lower cap: `Settings.MaxContext` goes. On 1M-window models the cost limit usually ends a stretch first (finding 6); that is accepted.
- **D3. The summary uses the conversation's own model,** key and thinking level, as pi does.
- **D4. Switching to a smaller model is refused only when the summary input cannot fit the new model.** Otherwise the switch is allowed and the next request compacts with the new model.
- **D5. Thinking is streamed and kept per step.**
  - Anthropic requests `display:"summarized"`, which returns the progress notes and the reasoning summaries; that fixes today's empty step notes on Opus 5.5.
  - The thread shows a folded "Thinking…" line while the model thinks. When the step ends it folds into that step, and the person can open it to see why the agent acted.
  - Thinking is stored in the session file anyway (for replay), so the folded rows come back after a restart.
- **D6. The reasoning menu offers Off, Low, Medium, High, and xhigh and max where the model has them,** each limited to what the model supports. A chosen level is clamped per request, and comes back when the person switches back to a model that has it.
- **D7. Manual compaction is a runtime API only,** used by tests, with no button in the UI.
- **D8. A transient error mid-stream is retried by the agent loop up to 2 times,** and the partial answer is discarded.

## 8. Deviations from pi to record

1. The agent owns the wire, and `Load` replays compactions with the same function.
2. A turn starts at the person's or an agent's words.
3. The cut keeps the 5 newest results with their calls, cleared or not.
4. An image is estimated at 6000 chars.
5. Results are serialized through an app hook (status line plus 500 chars).
6. The appendix is the person's words and the approved steps, not file lists.
7. Kept turns lose their thinking.
8. Tool arguments are not parsed while they stream.
9. Streaming does not bump the status version; it has a callback of its own (`Options.Streamed`), throttled to one call every 50 ms.
10. The thinking entry keeps the person's choice; requests clamp it.
11. Anthropic's off value is data (`between_tools`).

## Deviations (S1, C1)

**S1, the SSE decoder** (`harness/ai/api/sse.go`):

1. `SSE(r)` is an `iter.Seq2[SSEEvent, error]`. An event has `Event`, `Data` and `ID`, not pi's raw lines; the event and its data are enough for an error message.
2. `id:` sets the last event ID, which stays on later events until another, and a byte order mark at the start is dropped, both as the SSE standard says. pi reads neither.
3. A read error ends the sequence with the error, and the event it cut off is dropped. The end of the stream ends a last event that has no blank line after it, as in pi.
4. The fixtures are hand-written, with no `fallback` case and no real captures; S2 adds those. The test also checks that each fixture has one event per `data:` line, and that its data is JSON whose `type` is the event's name, or `[DONE]`.
5. `chat-no-finish.sse` also ends without `[DONE]` and without a blank line, as a local server's stream can.

**C1, `harness/compaction`:**

1. It works on the wire. `Request` carries `Wire` and `IDs`, the log, and `Sends`: the ids of the log messages each user message of the wire was composed of, which is the agent's `sends` map. A user message starts a turn when one of its parts does (`Hooks.TurnStart`; nil is `KindSaid` and `KindSummary`). §1.2's `CompactRequest` has no `Sends`.
2. `Request.Previous` is the latest compaction, and its summary is `Wire[0]`. The previous summary and `Details` come from it, and the cut starts after it.
3. `Request.Usage` is given, not found. `EstimateContextTokens(msgs, usage)` adds an estimate of the messages after the last assistant message to `usage`; without usage it estimates every message. pi scans the messages for the last valid usage, which would read the stale usage of kept turns. `ContextUsage` is pi's rule for which answers count, for the caller.
4. The model, the stream function and the options are arguments of `Compact`, not fields of the request. There is no `Reason` yet; it belongs to C2.
5. `ShouldCompact` is false when the window is unknown (0).
6. The summary request sets no `cacheRetention:none` and no thinking level, because `ai.Options` has neither yet. C4 adds them, or A8 does.
7. A refusal (`StopReasonRefused`) is a failure too (`ErrRefused`). pi has no such stop reason. `ErrIncomplete` and `ErrToolCall` are the length and tool-call failures, and an error answer wraps its own error, so that `errors.Is(err, ai.ErrOverflow)` works. On a failure, `Compaction.Usage` still holds what the requests used.
8. There are no custom instructions ("Additional focus"), since manual compaction has no UI (D7).
9. Without a `Details` hook, the previous `Details` are kept as they are.
10. Estimates count bytes, as `ai.ClearOld` does, not UTF-16 units. Opaque blocks count their JSON. A dropped message of the person's counts no pictures, and a cleared one counts `ClearedText` in their place. `ResultText` cuts a result at 2000 runes.
11. A call's arguments are serialized in key order, since Go maps have none.
12. The summary's wrapper text (pi `messages.ts:11-17`) is C2's, where the summary is applied.

**A8, the reasoning level** (details in `llm-refactor-plan.md`, "A8"):

1. `ai.Options.Thinking` exists now; empty sends no thinking fields, so a summary request without a level gets the service's default. C4 passes the conversation's level (D3).
2. The mid-conversation effort is sent only on Anthropic's own address.
3. Deviations 10 and 11 of §8 are built as written.

## Deviations (S2–S4, C2–C5, the typed model)

**S2, every API streams:**

1. No real captures (no keys): the new fixtures (`anthropic-fallback` with pings, `responses-function-call` with two summary parts, sequence numbers and obfuscation, `responses-refusal`, `chat-error` as OpenRouter sends it) are hand-written in the APIs' documented shapes. Each has a golden of its events and final message.
2. A fallback block mid-stream drops the declining model's other blocks already streamed; the partial shrinks, and later blocks count their indexes from the kept ones.
3. A refusal on Chat Completions or Responses clears what streamed: the final message has no blocks, as before streaming.
4. Between two reasoning summary parts of Responses, `"\n\n"` streams when the next part starts, not after each part as in pi, so thinking never ends with a blank line.
5. Arguments of `null` stay nil, without an error, as before.
6. The test fakes keep their whole-answer scripts: `ai/api/apitest` turns an answer into each API's stream (text, thinking and arguments in two deltas each). The phone cores' `fakemodel` uses it too.
7. The API layer retries (429, 5xx, no connection) only before the answer begins. A 2-minute idle timeout between reads replaces the 5-minute total.

**S3, message start, update and end:**

1. `MessageStart` and `MessageEnd` fire for an answer that failed before it began too, as in pi: every request gives one pair.
2. The agent asks again after 1 s, then 3 s, only for an answer that began (D8). A broken attempt's usage counts through a `TurnEnd` with its error (cost, usage log, limits); the file keeps none of it.

**S4, the streaming message:**

1. Deltas go to `runtime.Options.Streamed` (and `operator.Options.Streamed`), not to `Notify`, whose callers (the phone cores, MCP waits) never wake for a delta. The desktop sets it to its redraw; the phone cores leave it nil.
2. `Streaming()` is a copy of the partial with its own content, taken under the session's lock at each event.

**C2, compaction of the wire:**

1. `Compaction` and `CompactRequest` are `agent` types; `harness/compaction` takes and returns them. The request carries the next request's model and options (key, session, thinking), so the summary uses the conversation's own (D3).
2. The request has no usage. `ApplyCompaction` zeroes the kept turns' usage, so `compaction.LastUsage` is always an answer since the latest summary (this replaces C1's deviation 3).
3. The summary's log message fires `Compacted`, not `MessageAdded`.
4. Kept turns lose thinking, opaque blocks, text and thought signatures and usage on the wire; the log keeps them whole.
5. No summary is asked while the wire is empty.
6. Overflow means an `ErrOverflow` error, or an empty answer whose input filled the window. An answer with content is kept, and the threshold compacts before the next request. A threshold summary that fails with `ErrOverflow` ends the run Failed; other failures are passed over and the request goes as it is.

**C3, the compaction entry:**

1. On `Load` the entry's summary is a log message of `KindSummary`, which counts for the cut turn and for `Seq`.
2. `Stat`'s tokens and the outline's stretch tokens and cost count the summaries' usage. `Outline.Compactions` lists them, without the tokens after (the entry does not keep them). `Outline.Context` is 0 after a compaction until the next answer.
3. A compaction that keeps a message the file does not have fails `Load`.

**C4, automatic compaction:**

1. Manual compaction is `AgentSession.Compact()`: the next request, in the stretch that runs or the next one, summarizes first (`agent.CompactNext`).
2. A summary that leaves the context above the threshold is not applied, and the stretch ends Failed with "the task outgrew what the model can read at once".
3. A summary's other failures are passed over; `Status.CompactFailed` says why. Stop during a summary writes nothing and sets no `CompactFailed`.
4. Right after a compaction, `Status.Context` is the estimate of the new wire, `Estimated` true, until the next answer tells it, as pi does. A restored conversation whose last event is a compaction shows 0 until then.
5. `ai.Options` has no cache retention, so the summary request is cached as any other (pi asks none).
6. The summary's usage counts in `Status.Tokens` and `Cost`, the stretch, the usage log and the cost limit, live and restored. The redactor's `Text` runs over the summary and over each string of the details.

**The cut** (`fix(compaction)`, before C5): the cut never falls after the call of the oldest of the 5 newest results (`Settings.KeepResults`), cleared or not. The planned rule, the oldest uncleared result, never let a cut pass the first call on Anthropic's own API, which clears results on its server and marks none here.

**C5, the phone's summary:**

1. The prompts are pi's, worded for a phone, with "Done on the phone (cannot be undone)" and never a password or a code.
2. A result is read as its status line and 500 characters of the rest.
3. A turn starts at `said`, `task`, `resume` and a summary.
4. An approved step is told from its result: the gateway's line "The person allowed this …", for a call or a step of a batch. The model reads that line and the transcript keeps it, so the list is the same live, restored and on the phone cores, with no new field in the file.
5. The details keep the task (from the first message's `<task>`), the newest 20 messages of the person or their agent, each cut at 2,000 characters, and the newest 50 approved steps (time, tool, intent, status), each list with a count of the earlier ones. The appendix defangs tags in them.
6. Every conversation of the Runner gets the phone summary, the orchestrator's too.

**Thinking per step** (`feat(operator)`):

1. `Step.Thinking` is the thinking of the answer that made the step, on its first step as `Note` is: hidden or encrypted thinking shows nothing, and it is cut at 4,000 characters. Live it loses a row's secret values (`run.scrub`) and what the calls typed into secret fields so far (the transcript's redactor, taught each call's secret at its `ToolEnd`, before the file is).
2. Read back, `Status.Log` has the tool steps as well as the messages: `Outline.Calls` are the calls with a result, each with its result's first line and, on an answer's first call, the answer's words and thinking. The file's thinking is already without the turns that typed a secret. No entry changed.
3. `Runner.Streaming` takes a row's secret values out of the words and thinking as they stream.

**The typed model** (`feat(models)`):

1. A model the person types in may carry `models.Capabilities`: reasoning, the level map, pictures, the window and the longest answer. Nil is what Automan knows of it.
2. Resolution reads them, not the conversation: `operator.Options.Resolve` is `models.Store.Describe`, which is `providers.Normalize` with the person's capabilities over it, for that provider's model of the ID, on or off. `Config`, the status and the transcript keep naming the model (provider, API, ID, address, price). What a model can do is a fact about the model, kept in one place the person edits, and found where the catalog's facts are; a correction applies to every conversation, also those read back from their files. The price stays with the conversation, as the cost of its history.
3. `Runner.Check` and `TableRule` resolve through it too. A provider removed from Settings leaves its conversations with the catalog's knowledge.

## Deviations (review fixes)

**The wire:**

1. A summary never goes out again as a message of the person's: after a stretch boundary, the unsent tail skips `KindSummary`.
2. `agent.Snapshot` carries `Sends`, and `session.Load` fills it from the send entries, so a restored conversation's summary keeps the person's words as the live one does.
3. After an overflow's summary, the loop checks the limits again before it asks again; a limit reached there ends the stretch with that limit.

**The APIs:**

1. A request without pictures after a 400 goes only when the 400 is not an overflow; an overflow teaches nothing of pictures.
2. A mid-stream error gets its kind from the event's type or code: `context_length_exceeded` and `model_context_window_exceeded` are an overflow, a numeric code in 400–599 is that status, any other is a 500, or a 400 when its message reads as an overflow. Chat Completions' errors without a type and Responses' `response.failed` are read the same way. An event with no data, or `[DONE]`, is passed over, not read as JSON.
3. At off on Anthropic, the turns that carried a per-message effort go without their thinking; turns at off keep theirs. Sonnet 5.5's off (`between_tools`) needs it; Haiku 5.5 and Opus 5, whose off is `disabled`, get the same; Opus 5.5 clamps off to low and is unchanged.
4. `max_tokens` is the model's longest answer, up to 64,000 (model-migration guide, Sonnet 5.5: "64,000 is a reasonable starting point"); 16,000 when the model does not say.

**The typed model:**

1. `Capabilities.Images` is a `*bool`: nil leaves the catalog's or the service's answer, so saving reasoning or a window never says a model reads no pictures.
2. A typed reasoning model on a Messages address thinks adaptively (`MessagesCompat.ForceAdaptiveThinking`) unless the person said otherwise.
3. Minimal follows low in the level map: off when low is off.

**Compaction:**

1. `EstimateContextTokens(msgs)` takes the last answer whose usage counts (`ContextUsage`) and estimates the messages after it, as pi does; `LastUsage` goes (this replaces C2's deviation 2). The estimate no longer freezes on a kept turn.
2. A threshold summary is not asked when what it keeps would still be above the threshold (a small typed window); the stretch goes on, D2 unchanged.
3. A summary that failed keeps its usage in a `usage` entry, which `Stat` and the outline count, so a restored conversation costs what the live one did.

**The log:**

1. `Step.Answered` is when the answer that called the tool came; `session.Call.Asked` is the same read back. The thread puts a step's thinking under the first gateway step that began after it and by the time the log step ended, so the connection, the release and a Continue's new connection never take it.
2. The step's words are scrubbed as its thinking is, of the row's secret values and of what the answer's calls typed into secret fields; a later call of the same answer scrubs the first step's words and thinking again, in a copy of the log. Thinking is scrubbed before it is cut.
3. Read back, a call the loop answered itself (arguments it could not read, an unknown tool) is no step, as live.
4. `Runner.Streaming` scrubs a copy of the content, never the session's.
