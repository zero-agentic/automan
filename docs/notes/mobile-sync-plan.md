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
