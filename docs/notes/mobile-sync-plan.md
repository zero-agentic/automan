# Plan: the phone apps on the new core

The iOS app and the Android companion run the Go core (`internal/standalone`, built by `ios/build.sh` and `scripts/androidcore.sh`). A rebuilt core already brings automatic compaction, the mid-stream retry, Claude's step notes on Opus 5.5 and medium thinking by default. This plan brings the rest to the phone screens.

## Decisions (owner, 2026-12-05)

| | Decision |
|---|---|
| M1 | This round: the reasoning menu, switching model and level mid-task, context and compaction, streamed words and thinking. Thinking folded per step waits. |
| M2 | Capabilities: `ModelServices.json` (genservices) carries each model's levels and window for the menus before a task. Once a task runs, its state carries what the core resolved, and the screens trust that. |
| M3 | Streaming: a snapshot of the answer being written (words and thinking) in the state, pushed on `subscribe` at most every 200 ms, shown on the task screen only; thinking folded. Not in the Live Activity or the floating window. |
| M4 | Switching mid-task may go to another service; the app sends that service's key with the command, as `continue` does. |
| M5 | An agent installs a stable NDK with `sdkmanager` so the Android core builds and runs on the emulator. |

## 1. The contract (`internal/standalone`)

`AgentState` gains:

| Field | From |
|---|---|
| `thinking` | `Status.Config.Thinking`, the person's choice |
| `thinking_used` | `Status.Thinking`, after clamping to the model |
| `levels` | `ai.SupportedThinkingLevels` of the resolved model; empty when it does not reason |
| `context` `{tokens, window, estimated}` | `Status.Context` |
| `compacting` `{reason, started_ms}` | `Status.Compacting` |
| `compactions` `[{ms, reason, tokens_before, cost, tokens}]` | `Status.Compactions` |
| `compact_failed` | `CompactFailed != ""`; the screens say it in their language |
| `live` `{text, thinking}` | `Streaming()` while an answer is written; absent otherwise |

New commands:

- `model {service, model, base_url, key}`: `SetModel`. A model that cannot read the task fails with code `too_long`; a missing key with the code `continue` uses.
- `thinking {level}`: `SetThinking`.

`subscribe` pushes the state when `Streamed` fires, throttled to 200 ms; other changes push as today.

`genservices` adds, per model, `levels` (the supported levels) and `context_window`; both apps' copies are regenerated.

## 2. The screens (both apps, same behaviour)

- **Settings:** a default reasoning level next to the model, with only the model's levels (from `ModelServices.json`); medium by default; sent as `thinking` with `start`.
- **Task screen:**
  - a model and level chip; tapping it opens a sheet to change the model (any service with a key) and the level, while the task runs or after it ended, before continue;
  - a context ring (amber from 80%, "about" when estimated);
  - "Summarizing earlier steps…" while compacting, a line per summary in the steps, and a line when a summary failed;
  - the words being written under the steps, with the thinking folded above them.
- **Locales:** English, Simplified Chinese and Japanese, in each app's catalogs (`Localizable.xcstrings`; `values`, `values-b+zh+Hans`, `values-ja`), with the terms they already use.

## 3. Order of work

1. **Core** (one agent): the contract, the commands, the throttled push, genservices, Go tests, `docs/notes/standalone-phone.md`.
2. **iOS** and **Android** in parallel (one agent each), on the merged contract: the screens, the locales, the apps' own tests, and screenshots from the simulator or emulator.
3. A review, fixes, and the owner's check on real phones.

## 4. Verification and prerequisites

- `CGO_ENABLED=0 make check` (except `internal/ocr`, which fails on this machine because of macOS Vision), and race tests for `internal/standalone`.
- **iOS:** `xcode-select` points at the Command Line Tools, so builds use `DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer` without changing the system setting; `ios/build.sh`, then a simulator build and screenshots.
- **Android:** the SDK and emulator are installed but no NDK, so the Android agent installs one with `sdkmanager` (M5).
- The core's size before and after, per platform.
- Agents never use real phones; the owner checks on real devices last.

## Deviations (§1, the core)

The contract as built is in [standalone-phone.md](standalone-phone.md#the-screens-contract-model-thinking-context-and-the-answer-being-written).

1. **The iPhone too.** Its core answers `Call` with `wait` and a `rev`, not `subscribe`. `ios/onphone` gained `model` and `thinking`, and its state moves on as the answer streams in, at most every 200 ms, as `subscribe` does.
2. **`model` and `thinking` need a task the screens can act on:** one that runs, or one that ended while `continuable`. Otherwise they fail with `cannot_continue`, the code `continue` uses, rather than changing a task nobody can continue.
3. **`live` is absent until a word or a thought of the answer came**, and while a summary is written, as on the desktop (`ui/threadstream.go`). Hidden thinking is left out.
4. **Empty lists are absent.** `levels`, in the state and in the services files, is left out for a model that does not reason, and `context_window` when the window is unknown.
5. **An unknown level** fails without a code: the screens send only `levels`.
6. **The pace.** A change that comes while `subscribe` waits out the 200 ms of the answer goes with the state sent then, up to 100 ms later than before. A state is sent only after the channels that woke it are drained, so none is sent twice for one wake.
7. **The key.** The core keeps the key of a `model` command only while the task runs. The harness's conversation still held the key it was last given after the task ended; since the review it drops it (below).

## Deviations (§3, the review)

1. **Where the summary lines go.** The steps' `ms` is how long a step took, so Android's placement by time put every summary at the end, and iOS put them there on purpose. Each `compactions` entry now carries `step`, the index of the first step that started once it was written, and `compact_failed` became `{ms, step}` (the harness keeps when a summary failed: `runtime.Status.CompactFailedAt`). The core works the index out from the gateway's step times, for the task screen and for a past task in Activity alike, so both apps place the lines without times of their own.
2. **`agent.base_url`.** The address the task's requests go to. A switch to a model of the task's own service sends it back; another service's goes to the address Settings has for that service.
3. **The key after a task.** `runtime.AgentSession` drops the key as each stretch ends, its last agent's too (`agent.Agent.DropKey`), and the agent asks the session for it rather than keeping a copy; a `model` on an ended conversation keeps none. `continue` and `model` send the key again, as before.
4. **iOS unit tests.** A hostless `AutomanTests` target and `ios/build.sh test`; `Reasoning` moved to `App/Reasoning.swift` so the tests build without the rest of the app.
5. **`cannot_continue` on Android** from `model` and `thinking` reads as on the iPhone ("This task has ended and can't go on.").
