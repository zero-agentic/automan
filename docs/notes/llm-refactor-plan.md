# Plan: the model layer after pi-ai

> Paths moved on 2026-12-04: `internal/llm` is `harness/ai`, `internal/agent` `harness/agent`, `internal/transcript` `harness/session`, `internal/providers` `harness/models`, `internal/golden` and `internal/frontmatter` are under `harness/`, and `internal/harness` is `internal/operator` ([harness.md](harness.md)).

Status: plan, approved; the owner took every recommendation in section 7 (2026-12-04). Built on `feat/chat-thread` after the model-switch work (`09ee3fbf`, `0d9407ca`, and `Runner.SetModel` with the transcript `model` entry). Checked against the code at `0d9407ca` and against pi's current source (`badlogic/pi-mono`, `packages/ai/src/api/*.ts`).

## Principle (owner, 2026-12-04)

Port pi's own code rather than designing our own: for every llm file, start from the corresponding file of pi-mono `packages/ai/src` (types.ts, models.ts, providers/*, api/transform-messages.ts, api/anthropic-messages.ts, api/openai-completions*.ts, api/openai-responses*.ts, utils/) and translate it to Go, keeping pi's names, structure and compat data; golder's Go translations help. Where this plan and pi differ, pi wins, unless it would break a constraint of ours (byte-identical goldens outside the (G) commits, the recorder's masking, no SDK); each such case goes under Deviations. The code carries no attribution and no compatibility code (owner, 2026-12-04): pi is named here, not in the code; comments stay short.

## 0. Where the model switch stands, and two notes on pi

- `09ee3fbf`: llm replays a turn's `Raw` only to the API and model that wrote it; foreign turns go as text and calls with tool-call ids normalized (`replay.go`); goldens `switch-*.txt`, `switchresponses-chat.txt`.
- `0d9407ca`: `agent.SetModel(m, key)`, `Agent.Model()`, `TurnEnd.Model`; each turn priced with its own model.
- Then: the transcript `model` entry, `Runner.SetModel`, the composer's chip unlocked.
- This plan replaces `replay.go` with `transform.go` and keeps two of its rules: Anthropic's own address replays Claude turns across Claude models; call ids not matching `^[a-zA-Z0-9_-]{1,40}$` are hashed to `call_<24 hex>`.
- Current pi drops another model's thinking (`if (!isSameModel) return [];` in transform-messages); it no longer turns it into text. `09ee3fbf` does the same.

## 1. Facts

### 1.1 llm today
- `Message` (`internal/llm/message.go:56–86`): one struct for every role: Role, Text, Images, Calls, CallID, IsError, Cleared, Dropped, Raw, API (`messages|chat|responses`), Service, Model. `Request` (`:90–102`) has NoImages, Session. `Turn` (`:105–121`): Message, Refused, Tokens, NoImages, Replace.
- `Model` (`model.go:25–48`): Service, Provider (really the API family), Name, BaseURL, Responses, `Price{Input,Output}`. `Tokens` (`:110–115`), cost computed afterwards by `priceOf` (`price.go:123`).
- Bug: a custom price makes cache tokens free (`price.go:124–126`).
- Prices are hand-kept: Claude `prices` (`:32–40`), `servicePrices` (`:47–87`), long tier, peak/off-peak, dated `next` (`:13–26`, `:148–165`).
- No context window, max tokens, picture or reasoning capability anywhere.

### 1.2 Where reasoning lives
- Anthropic (`messages.go:186–198`): the content array is kept as Raw via `echo()` (`:329–351`), thinking with signatures, `redacted_thinking`, `fallback` inside it; `withoutNulls` re-marshals blocks as maps, so keys come out sorted (`:355–374`). `max_tokens` 16000 (`:143`). `output_config.effort:"medium"` only on the official address for priced models (`:157–159`); no `thinking` parameter. Refusal → `Turn.Refused`; `model_context_window_exceeded` → plain-string error (`:200–204`).
- Chat Completions (`chat.go:164–188`): Raw is the whole assistant message incl. `reasoning_content` (DeepSeek, Kimi, `:40–42`) and per-call `extra_content` (Gemini thought signature, `:62–65`). No reasoning parameter sent.
- Responses (`responses.go:130–182`): Raw is the kept output items; reasoning items only with `encrypted_content` (`:158–161`), keep their id (`withoutID`, `:188–202`); an answer with no items is kept as an empty turn (`:174–181`); `rItem` keeps HTML escaping (`:46–51`, phase 1 deviation 4).
- Replay rule: `replay.go:21–26`, `:37–44`, `:52–73`, `:85`.

### 1.3 Pictures and errors
- `postWithoutPictures` (`send.go:120–132`) resends without pictures after a non-tools 400, Chat and Responses only; Anthropic posts directly (`messages.go:177`). `Turn.NoImages` → agent `DropImages` (`send.go:312–321`). `wireUserOf` writes "[The screenshot could not be sent…]" for dropped messages (`:206–212`) and silently leaves out later pictures (`:213–214`). Per conversation: `Snapshot.NoImages` (`agent/message.go:92`), transcript `state` entry (`load.go:122–126`), agent `State` event (`event.go:66–72`).
- `APIError{Status, Message, RetryAfter}` (`errors.go:10–22`); classification spread over string heuristics `needsResponses`, `toolsRefused`, `toolsUnsupported`, `noEndpoint` (`apis.go:145–202`) and `ProblemOf` (`check.go:107–139`). `redact` (`send.go:324`).
- Routing: `send()` (`send.go:32–47`), `sendChatFirst` (`:54–93`, builds `Turn.Replace`), `APIs` (`apis.go:18–109`).

### 1.4 Services catalog
- `services.go:86–176`: 18 hand-kept entries. `ServicesJSON` (`:259–272`) written by `genservices` into `android/.../model_services.json` and `ios/app/App/ModelServices.json`. Android `ModelServices.kt:67–80` and iOS `Services.swift:15–32` ignore unknown keys: new fields are safe.
- models.dev `api.json` per model: `attachment`, `reasoning`, `tool_call`, `interleaved.field`, `cost.{input,output,cache_read,cache_write}`, `limit.{context,input,output}`, `modalities.input`.

### 1.5 Callers of llm outside llm
- agent: `config.go:16,33,55`; `message.go:72,81`; `event.go:42–72`; `loop.go` limit `:34–46`, count `:58–63`, send/Replace/DropImages `:170–285`; `state.go`.
- transcript: `entry.go:46–63,91–96,136–138`; `load.go:201–218,228`; `outline.go:43–45,99–101`; `transcript.go:54–64`.
- harness: `config.go:20–55,68–70,105–109,127–131`; `operator.go:319–381,345–347,393–411,472–480`; `orch.go:206,267–275`; `tablerule.go:59–64`; `check.go:30`; `record.go:98–125,336–353,361–405`; `resume.go:139` (bug: a stretch's cost is recomputed from summed tokens with the header's model — wrong after a switch and for time-dependent prices); `end.go`; `runner.go:51`; `definition.go:531–545`; `agents.go:401`.
- providers: `providers.go:23–32,53–63,124–133`.
- ui: `composermenus.go:409–504`; `providers.go:151,298–308,1415–1417,1705–1712`; `asksettings.go`; `composer.go:551–579`; `threadview.go:355–376`; `run.go:228–244`; `datasetsimport.go:226`.
- standalone: `core.go:170–173,265–311,562–570`; `control.go:116–118,307`. ios/onphone: `core.go:240–241,324`. cmd/automan: `app.go:176–200`.

### 1.6 Goldens
- `internal/llm/testdata/requests` (61 files incl. `switch-*`), `internal/harness/testdata/requests/runner-*.txt` (4), `testdata/operator/*.txt` (4). Kinds (`requests_golden_test.go:205–222`): anthropic (official, claude-opus-5-5), anthropic-custom (glm-5), chat (custom, kimi-k2), responses (custom, gpt-6.1-terra).
- `golden.Pretty` keeps key order as sent; replayed Anthropic blocks show sorted keys (`steps-anthropic.txt:122`). Any rebuild of the model's blocks changes key order in every replayed assistant turn.

## 2. Target design (llm)

### 2.1 Content blocks (`content.go`)
```go
type Content interface{ isContent() }
type Text     struct{ Text, Sig string }                  // Sig: Responses message item's {"phase"}
type Thinking struct{ Text, Sig string; Redacted bool }   // Messages: signature/redacted data; Chat: reasoning field name; Responses: the reasoning item JSON
type Image    struct{ Data []byte; MIME string }
type ToolCall struct{ ID, Name string; Args map[string]any; Bad, Sig string } // Sig: Chat extra_content (Gemini)
type Opaque   struct{ JSON json.RawMessage }               // a block only its own API reads back (Anthropic "fallback")
type Contents []Content // JSON on "type": text|thinking|image|tool_call|opaque; unknown is an error
```
Sealed interface, values not pointers (Snapshot copies stay independent). After pi's `types.ts` (`textSignature`, `thinkingSignature`, `redacted`, `thoughtSignature`). Blocks carry signatures; `Raw` goes. `echo()`'s fallback rule moves to decode time.

### 2.2 Messages (`message.go`)
```go
type Message interface{ isMessage() }
type User       struct{ Content []Content; Cleared bool }
type ToolResult struct{ CallID, Name string; Content []Content; IsError, Cleared bool }
type Assistant  struct {
    Content  []Content   // Text, Thinking, ToolCall, Opaque
    Provider string      // providers id
    API      APIID
    Model    string      // model requested
    Answered string      // model that answered after a server-side fallback
    Usage    Usage
    Stop     StopReason  // stop | length | tool_use | refused | error | aborted
    Err      string
}
type Usage struct{ Input, Output, CacheRead, CacheWrite int64; Cost Cost; Priced bool } // priced at request time
```
`Dropped`, `Request.NoImages`, `Turn`, `Replace` go; `Cleared` stays. `refused` is its own stop reason (harness needs End Refused).

### 2.3 Model metadata (`model.go`, `cost.go`, `thinking.go`)
```go
type APIID string // "anthropic-messages" | "openai-completions" | "openai-responses"
type Model struct {
    Provider, ID, Name, BaseURL string
    API                         APIID
    Known                       bool
    Images, Reasoning           bool
    ContextWindow, MaxTokens    int // 0 unknown
    Cost                        *Cost
    Compat                      Compat
}
type Cost struct{ Input, Output, CacheRead, CacheWrite float64; Tiers []Tier; OffPeak *OffPeak; From time.Time; Next *Cost }
type Compat struct{ Thinking ThinkingFormat; ReasoningField string; Levels map[ThinkingLevel]string }
type ThinkingLevel string
```
`llm.Model.Provider` = `providers.Provider.ID`; the old Provider meaning becomes `API`; `Responses bool` becomes `API == openai-responses`. `UsageRow` keeps JSON `service`; the usage store becomes `UsageLog` (`usagelog.go`).

### 2.4 Reasoning levels per API (`thinking.go`; wire values checked against each service's docs into `docs/notes/model-services.md`)
| Format | off | low / medium / high |
|---|---|---|
| Anthropic official, Reasoning | `thinking:{"type":"disabled"}` | `output_config.effort` (medium = today's request) |
| Anthropic-compatible address | only if the catalog says so | same |
| openai (Chat `reasoning_effort`) | `"none"` only when Levels has it | value from Levels |
| deepseek | `thinking:{type:"disabled"}` | `thinking:{type:"enabled"}` (menu shows Off/On) |
| qwen | `enable_thinking:false` | `true` |
| zai (GLM) | `thinking:{type:"disabled"}` | `"enabled"` |
| openrouter | `reasoning:{effort:"none"}` | `reasoning:{effort}` |
| Responses | `reasoning.effort` from Levels | plus `summary:"auto"`; `include:["reasoning.encrypted_content"]` once confirmed needed |
| unknown model | nothing | nothing |

`max_tokens` = `min(16000, MaxTokens)` (16000 unknown): goldens unchanged.

### 2.5 One API registry shaped as an event stream (`api.go`, `event.go`, `stream.go`, `route.go`)
```go
type API interface{ Stream(ctx context.Context, m Model, c Context, o Options) iter.Seq[Event] }
type Context struct{ System string; Tools []Tool; Messages []Message }
type Options struct{ Key, Session string; Thinking ThinkingLevel; HTTP *http.Client; Learned *Learned }
type Event interface{ isEvent() } // Start, BlockEnd{Index; Block}, Done{Message}, Error{Message}; deltas with streaming
func Stream(ctx, m, c, o) iter.Seq[Event]
func Complete(ctx, m, c, o) (Assistant, error)
```
`iter.Seq` over golder's channel stream (no goroutine/leak; `break` cancels). Golder's dual failure model: every failure is the terminal `Error` event with a partial Assistant. Not streaming yet (Start, one BlockEnd per block, Done); streaming later per API. `route.go`: anthropic-messages as itself; OpenAI family: the API of the model's last turn, else learned Responses or GPT-6 on OpenAI's address, else Completions with retry-and-learn. No SDK (Anthropic SDK ~19 MB, `messages.go:20–21`).

### 2.6 Transform (`transform.go`)
1. Same Provider+API+Model (and Claude→Claude on Anthropic's own address): replay whole. Otherwise drop thinking (skip an empty foreign turn), `Sig`, `Opaque`; hash call ids, results follow.
2. Skip turns that ended `error`/`aborted`.
3. Orphan tool call → error result "No result provided".
4. Pictures for a model that doesn't read them (`Known && !Images`, or `Learned.NoImages(m)`) → today's placeholder wording. The 400 retry stays only for unknown capabilities and is learned per model (`learned.go`, file `model-learned.json`); a catalog picture model is never marked.

### 2.7 Context window
Overflow detection (`overflow.go`): Anthropic's stop reason, pi's message patterns for our services, silent overflow (Input > window). No pre-send estimate. Switching to a smaller model: `Runner.SetModel` returns `ErrTooLong` when the last total is above 90% of a known window; menu row disabled with the reason; unknown window allowed. An overflow at request time ends the stretch Error.

### 2.8 Typed errors (`errors.go`)
`APIError{Kind, Status, Message, RetryAfter}` with `Is` for `ErrAuth`, `ErrCredit`, `ErrNotFound`, `ErrRate`, `ErrServer`, `ErrOverflow`, `ErrNoTools`, `ErrToolsAPI`, `ErrImages`, `ErrRejected`, `ErrUnreachable`, `ErrBadAnswer`; one classification table. `CheckResult.Problem = string(kind)` keeps the UI's and phone `check` values.

### 2.9 Catalog (`catalog.go`, embedded `catalog.json`, `gencatalog/`)
Generated from models.dev by hand (`go run ./internal/llm/gencatalog`, needs the network): tool-calling models of our services, names, capabilities, window, max output, four prices, `interleaved.field`. Hand overrides (`overrides.go`): tiers, peak/off-peak, dated prices, thinking format and levels per service, suggested order, checked addresses. `ServicesJSON` gains optional `context`, `images`, `reasoning`, `levels`.

### 2.10 Files
`content.go`, `message.go`, `model.go`, `cost.go`, `thinking.go`, `catalog.go`, `overrides.go`, `services.go`, `api.go`, `event.go`, `stream.go`, `route.go`, `transform.go`, `anthropic.go` (was messages.go), `completions.go` (was chat.go), `responses.go`, `clear.go`, `http.go`, `errors.go`, `overflow.go`, `learned.go`, `usagelog.go`, `check.go`, `list.go`.

## 3. Layers above
- agent: `Message` embeds `llm.Message` (interface), constructors `llm.UserText(...)`; `Config{Model, Thinking, Send func(ctx, llm.Model, llm.Context, llm.Options) (llm.Assistant, error), FinishTurn(*llm.Assistant)}`; `TurnEnd{Message llm.Assistant; Err}`; `State`, `Snapshot.NoImages`, `replace` go; `SetThinking(level)`; cost limit = dollars of priced turns + tokens of unpriced turns at `TokensPerDollar`.
- transcript (v2 in place): assistant entries as `content` blocks with provider/api/model/usage(cost, priced)/stop; `raw`, `calls`, `state` go; entries `model {provider, api, id, base_url}` and `thinking {level}`, last wins; `Header.Model` becomes that reference; Outline `Stretch` gains Cost, Unpriced, Context from stored usage; `check()` refuses an assistant entry without content.
- harness: `Config{Model llm.Model; Thinking; MaxSteps, MaxTime, MaxCost; NoMemory; Agent}`; `count` takes the turn's Usage; Status Cost, Unpriced, Context, window; `resume.go:139` sums stored costs; `Runner.SetThinking` (commit before apply); `SetModel` → `ErrTooLong`; recorder masks per block (changed thinking or a signature holding a secret dropped; any masked call drops the turn's Thinking/Opaque/Sig); orch/tablerule/check use `llm.Complete`.
- ui (composer mockup): model rows with picture/reasoning icons, window, prices (cache in tooltip), too-small rows disabled; reasoning button and menu (`ui/composerreason.go`); context meter (`ui/contextmeter.go`); Settings › Providers capabilities; locales en/zh-Hans/ja.
- phone cores: `StartRequest.thinking` optional; check/usage JSON unchanged; Kotlin/Swift apps unchanged.

## 4. Commits
Stream A (core):
1. A1 `test: pin the model layer before the refactor` (byte-identical; new scenarios `redacted`, `respitems`, harness `runner-switch-*`, cost pin across a priced↔unpriced switch and DeepSeek off-peak, live and after restart).
2. A2 `refactor(llm)!: messages as content blocks` (Raw kept one more stage; callers mechanical; goldens identical).
3. A3 `refactor(llm)!: one registry of APIs, shaped as an event stream` (typed errors, learned.go; goldens identical).
4. A4 `refactor(llm)!: model metadata and the catalog` (hand-filled catalog.json, providers on APIID, ui mechanical; goldens identical). Stream B starts here.
5. A5 (G) `refactor(llm)!: replay a turn from its blocks` (Raw goes; per-block masking; diff = key order of replayed turns only).
6. A6 (G) `feat(llm): pictures follow what the model reads` (diffs: noimages-*, trimdropped-*).
7. A7 (G) `refactor(llm): Chat Completions moves to Responses without replacing the conversation` (diff: chatfirst-chat).
8. A8 `feat: the conversation's reasoning level` (new reasoning-* goldens; existing unchanged).
9. A9 `feat(harness): the conversation's context and its cost per turn` (ErrTooLong, overflow.go).
10. A10 `chore(llm): the catalog from models.dev` (reviewed data diff).
11. A11 `docs: the model layer after pi-ai`.

Stream B (`ui/`, locales; from A4, rebased onto A8, A9): B1 model capabilities and context in the model menu; B2 Settings › Providers capabilities (+ decision 6 fields); B3 reasoning menu; B4 context meter; B5 screenshots of the new states in each language.

(G) = changes goldens on purpose, alone in its commit, reviewed with a structural JSON diff.

## 5. Tests
transform (same model keeps thinking/signatures; foreign loses them, call+result same new id; Claude→Claude whole; Opaque dropped; error/aborted skipped; orphan result; non-vision placeholder); Contents JSON round trip, unknown type refused; signed non-ASCII thinking byte for byte; cost at request time (DeepSeek off-peak, dated rise, long tier, custom price with cache); Learned (catalog picture model never marked; unknown marked once, kept); reasoning-* goldens and menu offers only Levels; overflow table + silent overflow; agent SetThinking next request, mixed cost limit; transcript LoadedRequestEqualsLive over a switch, last model/thinking wins, no-content assistant refused; harness thinking secret drops block, typed secret drops signatures, leak grep covers `sig`, restarted Status cost equals live after a switch, ErrTooLong known/unknown; catalog covers suggested models, ServicesJSON current; ui menu states, meter threshold.

## 6. Risks
A2 size (mechanical, as chat-thread A4); A5 key-order churn hiding a real change (structural diff); reasoning parameters on third-party services may 400 (only where the catalog says; check by hand with real keys); models.dev ids/prices vs hand-checked docs (overrides win); phone core size of the embedded catalog (filter, measure; cores not built here); Responses HTML escaping must survive; wrong per-model no-images marks (unknown models only); A1 waits for the switch work to land.

## 7. Decisions (owner, 2026-12-04: all as recommended)
1. Reasoning levels: Off/Low/Medium/High, default Medium (recommended), or pi's minimal…xhigh.
2. Model data: models.dev generated + hand overrides (recommended), or hand-kept only.
3. Switching to a model too small for the conversation: refuse with the reason (recommended), warn and let it fail, or clear old results first.
4. Streaming: not now, shape ready (recommended), or now with every golden changing.
5. The model's reasoning in the thread: not now, kept in the transcript (recommended), or a folded "Thought" row.
6. Hand-typed models in Settings › Providers: fields for pictures, reasoning, context window, cache prices (recommended; also fixes free cache tokens under a custom price), or unknown.
7. Changing model or reasoning while a task runs: allow both, from the next request (recommended), or lock while running.
8. Cost of a conversation mixing priced and unpriced models: "US$0.12 + 34K tokens" (recommended), or tokens only.

Superseded by `compaction-streaming-thinking-plan.md` §7 (owner, 2026-12-04): decision 1 (the menu adds xhigh and max where the model has them; Anthropic's off is per-model data), decision 3 (refuse only when the summary input cannot fit; otherwise compact), decision 4 (streaming is in scope) and decision 5 (thinking streamed and kept folded per step). Overflow is compacted and retried once before it ends the stretch.

Lead's decisions: Raw removed in favour of blocks with signatures and Opaque; `iter.Seq` events; Replace removed; cost stored per turn; no SDK; overflow stays End Error (no new End value for the phone apps).

## 8. Deviations

Owner, 2026-12-04: port pi's code where pi has it (`/tmp/ref/pi-mono`, `packages/ai` 1.8.0, MIT; golder, MIT), with Go idioms only where TypeScript does not translate; Automan's constraints (goldens, no SDK, recorder masking) still win. Owner, later the same day: the code carries no attribution and no license files; pi is named in these notes only. No compatibility code, no interim shims, and comments say what a thing is, not its history.

### A2

Plan choices replaced by pi's:
- Block and message names are pi's: `TextContent{Text, TextSignature}`, `ThinkingContent{Thinking, ThinkingSignature, Redacted}`, `ImageContent{Data, MimeType}`, `ToolCall{ID, Name, Arguments, ThoughtSignature}`, `UserMessage`, `AssistantMessage`, `ToolResultMessage{ToolCallID, ToolName, …}`, `Usage{Input, Output, CacheRead, CacheWrite, TotalTokens}`. JSON keys of `Contents` are pi's too (`toolCall`, `textSignature`, …), with golder's dispatch on `"type"`.
- `AssistantMessage{Content, API, Provider, Model, ResponseModel, Usage, StopReason, ErrorMessage}`, stop reasons pi's `stop | length | toolUse | error | aborted`; the API ids pi's `anthropic-messages | openai-completions | openai-responses` (type `API`; the plan's `APIID`).
- Redacted thinking is pi's `{thinking: "[Reasoning redacted]", thinkingSignature: data, redacted: true}`. Chat Completions' reasoning is a `ThinkingContent` whose signature is the field it came in (`reasoning_content`, `reasoning`, `reasoning_text`, pi's order). A Responses reasoning item is a `ThinkingContent` of its summaries (a blank line apart) whose signature is the item's JSON; a message item a `TextContent` whose `TextSignature` is pi's `{"v":1,"id","phase"}`.
- `mapStopReason` (Messages) and `mapFinishReason` (Chat Completions, pi's `mapStopReason`) map the stop reasons.

Automan's own, kept on purpose:
- `StopReasonRefused` ("refused"): pi makes a refusal an error; the harness ends a refused task its own way. A content filter (Chat Completions, Responses) is a refusal too. An unknown stop or finish reason is `stop`, not pi's error, and Anthropic's `sensitive` too: an error stop would change what the agent does before A5.
- `OpaqueContent` keeps Anthropic's `fallback` block, which pi does not know.
- `ToolCall.ID` is the Responses `call_id` alone (pi's is `call_id|item_id`); `ThoughtSignature` holds Chat Completions' `extra_content` JSON (Gemini), which pi keeps only for Google's own API.
- `ImageContent.Data` is bytes (pi's base64 text), and an empty `MimeType` is a JPEG. Messages have no timestamps: `agent.Message.At` has them.
- A message's `Text()` joins its text blocks a line apart. Responses gave its text parts joined with nothing; a turn of several message items (commentary, then the final answer) now has a line between them, also when another model is sent it. No golden has such a turn.
- `Usage.Cost` is not filled: the cost is computed as before until A9.

Interim, until the stage named:
- `Raw` stays on `AssistantMessage` (A5). A turn goes into the conversation when it has `Raw`, as a turn with a role did before: a refusal on Chat Completions or Responses, an empty Anthropic answer and a failed request have none. Builders keep today's rules (`replays`, `foreign`, `skipped`); a foreign turn goes as one text block of `Text()` and its calls, as before.
- `Request`, `Turn{Message, NoImages, Replace}` and `UserMessage.Dropped` stay (A3, A6, A7).
- The usage store is `UsageLog` now (`usagelog.go`, plan 2.3), as pi's `Usage` takes the name.
- agent: `Config.Compose` returns `llm.UserMessage`; `Message` has `Text()`, `Images()`, `Cleared()`, `Dropped()`; a tool's result carries the tool's name. `Config.Send`, `FinishTurn(*llm.Turn)` and `TurnEnd{Turn}` change in A3.
- transcript (v2 in place, no migration): an assistant entry has `content` (the blocks), `raw`, `api` (pi's ids), `model`, `stop` and `usage`, taken from the message; `text` and `calls` go from it, and the `Call` type with them. A tool result has `tool`. The recorder masks per block: text and thinking scrubbed, calls masked as before, a fallback block holding a secret left out; any change drops `raw`.

### A3

Plan choices replaced by pi's:
- The registry is pi's: `APIProvider{API, Stream}` with `RegisterAPIProvider` and `GetAPIProvider` (`api.go`), a `StreamFunction` per API, not an `API` interface. `Stream` and `Complete` are pi's `stream` and `complete`.
- `Context{SystemPrompt, Messages, Tools}` and `Options{APIKey, SessionID, HTTPClient, Learned, NoImages}` carry pi's field names (`systemPrompt`, `apiKey`, `sessionId`); `Thinking` waits for A8.
- Events are pi's `AssistantMessageEvent`: `StartEvent{Partial}`, `TextEndEvent`, `ThinkingEndEvent`, `ToolCallEndEvent{ContentIndex, …, Partial}`, `DoneEvent{Reason, Message}`, `ErrorEvent{Reason, Error, Err}`. The plan's `BlockEnd` is pi's three end events. The start and delta events of each block come with streaming. A failure is the last event, with `StopReason` `error`, or `aborted` when the context ended, and `ErrorMessage` set.
- agent: `Config.Stream llm.StreamFunction` (pi's `streamFn`) in place of the plan's `Send … (llm.Assistant, error)`. The agent reads the answer from the last event; a stream without one fails the Run.

Automan's own, kept on purpose:
- Chat Completions first, then Responses (`sendChatFirst`), is routing, not an API: `Stream` uses it when `route` finds no API, outside the registry.
- `ErrorKind` is a string type that is an `error`, so `errors.Is(err, ErrAuth)` works through `APIError.Is`. The kinds cannot be `CheckResult.Problem` as they stand, as rate limits and server errors are both `busy`: one table (`checkProblems`) maps them. `ErrUnreachable` and `ErrBadAnswer` are not kinds. An error without an HTTP answer stays a plain error, and `ProblemOf` tells the two apart as before. `ErrImages` comes with A6.
- Anthropic's `model_context_window_exceeded` is `&APIError{Kind: ErrOverflow}`, with no status; `Error()` is its message then.
- `TurnEnd` keeps `Model` (`0d9407ca`); `TurnEnd{Message, Err, Model}` and `FinishTurn(ctx, *llm.AssistantMessage)`.

Interim, until the stage named:
- `DoneEvent` and `ErrorEvent` carry `NoImages` and `Replace` (A6, A7), and agent `State`, `Snapshot.NoImages` and `replace` stay.
- `Learned` (`learned.go`) holds what `APIs` held, in `model-learned.json` in the data directory. `model-apis.json` is not read: a model that moved to Responses asks Chat Completions once more.
- The harness still tells a bad key by `APIError.Status == 401`.
- `docs/notes/agent-harness.md` described the old API until A11, which rewrote its Layer 1.

### A3 follow-up: pi's Models and the package split (owner's D1)

The owner chose pi's current shape over the API registry A3 had built (pi `compat.ts`).

Plan choices replaced by pi's:
- No registry and nothing registered at init: `llm.ProviderStreams` (pi `types.ts`) is an API implementation, `llm.CreateProvider` makes a `*Provider` (id, name, address, models, its API), and `llm.CreateModels` a `*Models` collection (`SetProvider`, `DeleteProvider`, `GetProviders`, `GetProvider`) whose `Stream` and `Complete` send each request to the provider of its model (pi `models.ts`). A model that names no provider goes to the collection's first.
- `internal/llm` is split as pi's `packages/ai/src` is: `llm` (types, `Models`, events, errors, learned, clear, check), `llm/api` (`anthropic_messages.go`, `openai_completions.go`, `openai_responses.go`, `transform_messages.go`, `json_request.go`, `error_body.go`, `models_list.go`, `route.go`, `provider_streams.go`) and `llm/providers`. `imports_test.go` allows llm → nothing, api → llm, providers → llm and api.

Automan's own, kept on purpose:
- `api.Routed()` is the one ProviderStreams of every provider until A4 gives models their API: it routes each request as `Stream` did (Messages API, the conversation's own API, learned or GPT-6 Responses, else Chat Completions first). The three APIs are also `api.AnthropicMessages()`, `OpenAICompletions()` and `OpenAIResponses()`.
- `llm.EventsOf` (`event_stream.go`) makes the events of an answer that came whole, after pi's `AssistantMessageEventStream`; `llm.Answer` carries the interim `NoImages` and `Replace`.
- The wire units that `ClearOld` and the Chat Completions and Responses builders share are exported from `clear.go` (`WireUnits`, `WireUserOf`, `ToolOutput`, `KeepChars`, `KeepResults`, `ClearedText`), and so are `OwnAPI`, `AnthropicOfficial`, `Marshal` and `Redact`, which `llm` and `api` both need. A5 and A6 change what they hold.
- `llm.Check(ctx, models, m, key, o)` takes the collection; `api.ListModels` replaces `llm.ListModels`.
- The providers the person adds in Settings are in the app's `Models`: `providers.Open(path, models)` sets and deletes them as the list is saved (`llm/providers.Custom`). `harness.Options.Models`, nil for the providers Automan knows.
- `agent.Config.Stream` is a function of `Models.Stream`'s shape. The tests of `agent` and `transcript` may import `llm/providers` to reach a fake server.
- The request goldens moved with their test to `internal/llm/api/testdata/requests`, byte for byte.

### A4: model metadata and the catalog

Model and cost, after pi (`types.ts`, `models.ts`, `providers/model-schema.ts`):
- `llm.Model{ID, Name, API, Provider, BaseURL, Reasoning, ThinkingLevelMap, Input, Cost, ContextWindow, MaxTokens, CompletionsCompat, MessagesCompat}`. `Service` became `Provider`, the old `Provider` became `API`, `Name` became `ID` (the label is `Name`), `Responses` is `API == openai-responses`, `Price` is `Cost`. No `Known`: an unknown model is one without `Input` or `Cost`. `Input []string` ("text", "image") replaces `Images`.
- `ThinkingLevel` is pi's full set (off, minimal, low, medium, high, xhigh, max), with `SupportedThinkingLevels` and `ClampThinkingLevel` as pi's. `ThinkingLevelMap` is pi's (an absent key is the API's default, nil is not offered). Two compat structs, as pi has them per API: `OpenAICompletionsCompat{RequiresReasoningContentOnAssistantMessages, SupportsReasoningEffort, ThinkingFormat}` and `AnthropicMessagesCompat{ForceAdaptiveThinking, SupportsMidConvoEffort}`. The plan's single `Compat` and `Levels` are dropped.
- `ModelCost{ModelCostRates; Tiers; OffPeak; Next}` with pi's `inputTokensAbove` tiers; `OffPeak{rates, Peak}` and `Next{From, Cost}` are Automan's (DeepSeek, Gemini's announced rise) and not in JSON. `llm.CalculateCost(m, at, usage) (dollars, priced)` replaces `Model.Cost`; nil Cost is unpriced (pi uses zero).
- The person's price is the `Cost` of the reference a task names (`harness.Config.Price`, `transcript.Model.Price`, `providers.Provider.LLM`); the catalog's fills in only when it is nil, in `providers.Normalize`.

Catalog, in `llm/providers` (pi's per-vendor layout, not `catalog.json`):
- `<vendor>.go` holds the service (id, name, region, API, address, suggested models), `<vendor>_models.go` its models. Prices are today's; models.dev data waits for A10, so there is no `gencatalog/` and no `overrides.go`, and ContextWindow and MaxTokens stay 0.
- Thinking data is filled for Claude (Opus 5.5 and Fable 5.2 have `off: nil`; Sonnet 5.5's off is `between_tools`; every Claude model has xhigh and max), DeepSeek, Kimi K3 and OpenAI. Gemini, Qwen and GLM wait for A10. No request reads ThinkingLevelMap yet (A8).
- `llm.Normalize`, `KeyName`, `KeyOptional`, `Priced` and `Cost` left the core: `providers.Normalize(m)`, `providers.KeyName(id)`, `providers.KeyOptional(id)`, and `harness.Config.LLM()` is the resolved model. `transcript.ReadOutline(path, resolve)` takes the resolver.
- `llm.Check` no longer checks for a key; `harness.CheckWith` does (`CheckNoKey`).
- `genservices` moved to `llm/providers/genservices`. The phone JSON keeps its `api` values `anthropic` and `openai` (Kotlin and Swift read them) through its own struct.

Behaviour and storage:
- `providers.json` stores `api` as llm API ids (`openai-completions`, `openai-responses`, `anthropic-messages`); a provider saved with the old values speaks Chat Completions. Transcript entries store the model as `{provider, api, id, base_url, price}`; older transcripts lose their model and resume on the default. No migration, by the owner's rule.
- `llm.OpenUsageLog(path, models)`: a row records the address only when its provider is not in `models` or has none. `UsageRow` keeps JSON `service`; `model-learned.json` entries key the provider as `provider`.
- `api.OpenAI()` replaces `api.Routed()`: the one ProviderStreams of every OpenAI-API provider, which routes as before. Anthropic's providers use `api.AnthropicMessages()`. `Models.GetProvider("")` is nobody: a model must name its provider.
- No default address: a model on an OpenAI API without a BaseURL is an error, and Normalize gives every known service its own.
- Chat Completions sends `reasoning_content: ""` on an assistant turn it rebuilds (not one replayed as it came) to a reasoning model whose compat requires it, or DeepSeek's (pi's rule). No golden has such a model.
- `llm.EventsOf` emits pi's start, one delta and end for each block, with `ContentIndex` and `Partial`; `DoneEvent` and `ErrorEvent` still carry `NoImages` and `Replace` (A6, A7).
- `harness.Config` keeps its flat fields (`Provider`, `API`, `Model`, `BaseURL`, `Price`) rather than `Model llm.Model`; `Responses` and `Service` are gone.

### A10: the catalog's data

Source: pi's published catalog at the revision pi-mono pins (`nix/model-catalog.json`, `sha256-b7931392…`), which is models.dev with pi's corrections (`catalog/providers`, `catalog/families`); the live catalog of 2026-12-05 has the same values for these models. The values are copied by hand into `harness/ai/providers/<vendor>_models.go`: still no `catalog.json`, no generator and no overrides file.

Filled for every model: `ContextWindow`, `MaxTokens`, `Input`, `Reasoning`, `ThinkingLevelMap` and the compat pi gives (`ThinkingFormat`, `RequiresReasoningContentOnAssistantMessages`, `SupportsReasoningEffort`, `ForceAdaptiveThinking`, `SupportsMidConvoEffort`).

Automan's own, kept on purpose:
- Anthropic, verified by the owner: Sonnet 5.5's off is `between_tools` (pi: not offered); Opus 5.5 has no off and no minimal, so off clamps to low.
- Qwen 3.8 Max and Flash read no images (pi: they do); Model Studio lists only 3.7 Plus under visual understanding.
- Gemini 4 Carbon and Argon keep their dated price (pi has only the price after the rise, which is ours from 2026-12-01). DeepSeek keeps its off-peak rates, which pi cannot express.
- OpenRouter's two suggested models are in the catalog for their limits and levels, but unpriced: pi prices them, while `model-services.md` decided that their price depends on the provider OpenRouter routes to.
- `ThinkingFormat` is left empty where pi detects it from the address (Gemini's OpenAI-compatible address, `openai`); OpenRouter's is written out.

pi's data where it is not the service's own:
- Qwen: pi has no Model Studio pay-as-you-go provider; the limits, levels and compat are those of its Qwen Token Plan entries, whose prices (zero, a plan) are not taken. 3.7 Plus's output limit there is 65,536 (models.dev's pay-as-you-go entry says 131,072).
- `glm-cn` gets the models of pi's `zai-coding-cn`, unpriced: pi gives them Z.ai's USD rates, and BigModel's own prices are not verified. GLM-5.3-FlashX is not in pi and keeps only its price.

Prices that changed:
- Kimi is priced from pi (US dollars a million tokens, input / output / cache read; cache writes free): international K3 $3 / $15 / $0.30, K3.1 Pro $2 / $10 / $0.20, K3.1 Pro Highspeed $4 / $20 / $0.20; China K3 $3 / $15 / $0.30, K3.1 Pro $1.9437 / $10.1671 / $0.1944, K3.1 Pro Highspeed $3.8874 / $20.3342 / $0.1944. The China address now has its own list.
- OpenAI gains pi's cache-write rates (1.25 times the input) and the tier over 272K input tokens (twice the input and cache rates, 1.5 times the output). Neither changes a cost today: Chat Completions and Responses report no cache writes, and the window is 272K.
- Every other base rate equals pi's.

Models added: `gpt-6.2-astra` (OpenAI's newest flagship), `glm-5.4` (GLM's, priced on Z.ai), `qwen4-max` (Qwen's, unpriced: pi has no price for it), and OpenRouter's two suggested models.

Not filled, as the model has no field for it:
- pi's `supportsMidConvoEffort` of the GPT-6 models on Responses: there is no Responses compat struct.
- A reasoning field: pi's compat has none, and Chat Completions reads `reasoning_content`, `reasoning` and `reasoning_text` in turn.
### A5: replay a turn from its blocks

Built on `feat/chat-thread` after the runtime (step 3), in the new layout.

Plan choices replaced by pi's:
- `api/transform_messages.go` is pi's `transformMessages`: a turn of the request's model (provider, API and id; any Claude model on Anthropic's own address) goes with its thinking and signatures; another model's loses its thinking, signatures and opaque blocks, its calls get ids every API takes (the hash rule of `09ee3fbf`) which their results follow, and it goes when it has neither text nor calls. Turns that ended `error` or `aborted` go, and a call with no result gets pi's "No result provided" error result.
- Each API builds a turn from its blocks, as pi's converters do. Messages: empty text is left out, thinking without a signature goes as text, redacted thinking as `redacted_thinking`. Chat Completions: the reasoning goes back in the field it came in (`reasoning_content`, `reasoning`, `reasoning_text`, pi's field case of `resolveReasoningReplay`), and `reasoning_content: ""` is added to every turn of a model whose compat asks for it.
- A failed request's turn does not join the conversation, and its calls are not answered: pi skips error turns. So Anthropic's `model_context_window_exceeded` turn no longer goes back (`window-*`).

Automan's own, kept on purpose:
- A turn joins the conversation when the request worked, unless the model declined without a word (a refusal on Chat Completions or Responses). An empty Messages answer joins the log and is left out of the request, as pi leaves it out; Chat Completions sends an empty turn of its own model as `content: null`, as it came, where pi leaves it out.
- Responses: a turn of the request's model goes item by item, reasoning items as they came and only with their `encrypted_content`, messages and calls with `status: "completed"` and without an id (store is false; pi sends the item ids). Another model's turn keeps its shape of before (one message of its text, calls without a status).
- Anthropic's fallback rule moved to decoding: before the last fallback block only text and fallback blocks are the turn's, so the declining model's calls are not run. Fallback blocks keep their JSON, less null fields.
- Arguments are written from the parsed object, so their keys come sorted and U+2028 escaped (`escapes-*`): the same JSON.
- Session entries lose `raw`; the session fixtures lost their `raw` keys with it (v2 in place, no reader of the old key). The recorder masks per block: a block of reasoning holding a secret, in its text or its signature, is left out; a turn with any block masked or left out keeps no reasoning, fallback blocks or signatures.

Goldens (structural diff, key order ignored): 47 request files and the 7 operator `runner-*` files change in key order only (replayed Messages blocks, Responses items). `respitems-responses`: the commentary message of two `output_text` parts goes back as one part. `window-anthropic` and `window-anthropic-custom`: request 3 no longer carries the overflowed turn. Session fixtures `*.load.json`: `Raw` gone.

### A6: pictures follow what the model reads

- Whether a model reads pictures is the model's, not the conversation's: its `Input` when the catalog knows it, else what `ai.Learned` learned (`no_images` in `model-learned.json`, next to `responses`). `ai.ReadsImages(m, learned)` decides for `ClearOld` and for every API's request, so the two agree.
- A 400 to a request with pictures is retried without them only for a model of unknown inputs; a model known to read pictures gets the service's error. The model is learned to read none only when the retry is answered: a retry refused too teaches nothing (`trimdropped-*`, request 12 sends the pictures again).
- Every picture for a model that reads none is a note, the earlier and the later alike: "[The pictures could not be sent: …]" after the person's text, "[The screenshot could not be sent: …]" for the results' (`noimages-*`, `trimdropped-*`). Before, the pictures before the refusal were notes and later ones were left out without a word. pi writes its note in each block; here the note stands where the pictures would go on the wire. Anthropic writes the same notes for a model known to read none.
- No `ErrImages` kind: a 400 is known to be about pictures only once the request without them is answered.
- Gone: `UserMessage.Dropped`, `DropImages`, `Options.NoImages`, `NoImages` on `DoneEvent`, `ErrorEvent` and `Answer`, the agent's `State` event, `Snapshot.NoImages`, `Message.Dropped()`, and the session `state` entry (no reader of it). `agent.Config.Learned` and `runtime.Options.Learned` carry the operator's `Learned` to `ClearOld` and the requests.

Goldens: `noimages-*` (requests 5 and 6: the person's picture is a note), `trimdropped-*` (a note after each result once pictures were refused; request 12 refused again). Session fixtures `*.load.json`, `person.outline.json`: `Dropped` and `NoImages` gone.

### A7: Chat Completions moves to Responses without replacing the conversation

- When Chat Completions refuses the tools and points at Responses, the same conversation goes to Responses, whoever began it, and stays there (the route reads the API of the model's last turn). The person's messages before the first answer are no longer merged into one: Responses takes them as they are.
- Gone: `Replace` on `DoneEvent`, `ErrorEvent` and `Answer`, and the agent's `replace`; the wire's ids stay as they were.
- A refusal of Responses for a reason of its own returns Responses' error, whether or not a model had answered (before, a conversation no model answered got Chat Completions' answer with it).

Goldens: `chatfirst-chat` request 8 and `chatfirstafter-chat` requests 3 to 6: two user items where one merged item was.

### A8: the conversation's reasoning level

- `Options.Thinking` is the person's level; each request clamps it to its model (`ai.ClampThinkingLevel`). Empty sends nothing, so the service's default applies; pi sends `high` markers when no level is given. The runtime, the operator (`DefaultThinking`, medium) and the standalone server always set one.
- Anthropic, adaptive models: `thinking:{type:"adaptive", display:"summarized"}` and `output_config.effort`. Off is the model's off value from the catalog (`between_tools` on Sonnet 5.5), else `disabled`; a model whose off is nil (Opus 5.5) is clamped to its lowest level instead. pi always sends `disabled`. Models without adaptive thinking get no thinking fields: the catalog has none, so pi's budget-based thinking is not ported.
- The mid-conversation effort (a `system` message with `output_config.effort` before each of the provider's turns that had one, and one at the end; top-level effort `low`; `block_binding: drop_block`; betas `mid-conversation-output-config-2026-07-01` and `thinking-binding-controls-2026-08-01`) is sent only on Anthropic's own address. pi sends it to any address whose model has `supportsMidConvoEffort`. Off sends no efforts, as in pi.
- A turn records the effort its request set within the conversation (`AssistantMessage.Effort`, the session entry's `effort`), so later requests can set it again before the turn.
- Responses: `reasoning:{effort, summary:"auto"}` and `include:["reasoning.encrypted_content"]` whenever an effort is set. GPT-6 models (`OpenAIResponsesCompat.SupportsMidConvoEffort`) keep `effort:"medium"` and carry the level in `configuration_update` items, as in pi. Off sends the model's off value or `none`; a model that cannot stop is clamped.
- Chat Completions: the thinking formats `zai`, `qwen`, `deepseek`, `openrouter` and the default `reasoning_effort` are ported; `together`, `baseten`, `chat-template`, `qwen-chat-template` and `string-thinking` are not (no model in the catalog uses them). A level a model has as not offered (nil) sends no `reasoning_effort` in the `qwen` format, where pi sends the level's name.
- The session's `thinking` entry keeps the person's choice; the last one wins, and the header holds the first. `runtime.Status.Thinking` is the level the requests go at, clamped to the model; `Config.Thinking` is the choice, which comes back when the person switches back to a model that has it.

Goldens: every `*-anthropic` file, and `switch-anthropic-custom`, `switch-chat`, `switchresponses-chat` (whose first turns are on Anthropic's own API), and the operator's `runner-anthropic`, `runner-switch-*`: the new thinking and effort fields, the betas, and the effort messages; nothing else changed (checked by removing those and comparing). New: `reasoning-anthropic`, `reasoning-chat`, `reasoning-responses`. Session fixtures: the zero `Thinking` and `Effort` in the load and outline dumps.

### A9: the conversation's context

- `ai.IsContextOverflow` and `ai.OverflowMessage` port pi's patterns (lookarounds as `\b`) and its silent and cut-off overflows. A 4xx answer (not 429) whose message says so, or a 413, is `ErrOverflow` (`kindOf`). Cerebras' bodiless 400 is not ported: Automan has no Cerebras provider. Nothing acts on a silent overflow yet; C4 does.
- `runtime.Status.Context{Tokens, Window, Estimated}`: the last answer's usage (input, output and cache, of an answer that is not an error or aborted) as each turn ends; `Estimated` until an answer tells it. pi adds an estimate of the messages after the last answer; here the status would then differ after a restart, which reads the outline's last usage (`session.Outline.Context`) without rebuilding the messages. The check before a request (C4) estimates them. `Window` is the resolved model's, 0 when unknown. The operator's `Status.Context` is the runtime's.
- `SetModel` returns `ErrTooLong` (D4) only when the context is over the new model's threshold (`window − 16384`) and a request that summarizes the whole wire would not fit there either (`compaction.SummaryInputTokens`, with the default result serialization until C5 gives the operator's). The whole wire is more than the summary reads (the kept turns stay out of it), so this refuses a little early. The plan's "above 90% of a known window" rule is gone.
- The cost is not stored per turn: each reader (the agent's count, the status, the usage log, the outline) prices a turn's usage with the model of the turn at its time, as before. `ai.Usage` has no `Cost`. The prices are dated, so the result is the same, and old files need no reader for a new field.
- `runtime` imports `compaction` now (`harness/imports_test.go`).
