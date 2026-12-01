# Handoff: where the work stands

For an agent taking over. Written 2026-12-02; `main` = `origin/main` = `48d670f1`. Read [CLAUDE.md](../../CLAUDE.md) and [WORKING.md](../WORKING.md) first, then this note, then [agent-harness.md](agent-harness.md) (the design) and [agent-harness-phase3.md](agent-harness-phase3.md) (the next phase).

## What was done, in order

| Work | State | Commits |
| --- | --- | --- |
| Pinky renamed Automan, new icon, versions semver from 0.0.1 | Pushed | `22bdcbf6` |
| Agent harness design ([agent-harness.md](agent-harness.md)) | Pushed | `66daedc1` |
| Pinky-era compatibility and Homebrew removed; `scripts/companion-key.sh` keeps the Android key in files | Pushed | `dea7e4b1` |
| Phase 1: `internal/llm` | Built, pushed | `4e3bca6f` .. `408be902` (7 commits) |
| Phase 2: `internal/agent`, `internal/transcript`, `internal/harness` (was `internal/pilot`), Interrupted tasks | Built, reviewed, pushed | `10f40d03`, `299e6eb1` .. `48d670f1` |
| Phase 3: definitions, skills | Planned and decided, **not started** (the owner stopped it on 2026-12-01) | none |
| Phase 4: jobs, datasets, orchestrator, task center | Designed in agent-harness.md; mockups only | none |
| Phase 5: the rest of the window | Designed in agent-harness.md | none |

Nothing has been released under the name Automan. `CHANGELOG.md` and `CHANGELOG.zh-CN.md` hold phase 2's bullets under `## Unreleased`; the release waits for the signing setup below.

Start phase 3 only when the owner says so. Its plan, the owner's decisions and the order of commits are in [agent-harness-phase3.md](agent-harness-phase3.md).

## How the phases were built

This worked for phases 1 and 2; keep it.

1. **Record before moving.** Before a refactor, a commit records what the code sends today: request goldens (`internal/llm/testdata/requests`, `internal/harness/testdata/requests`), pin tests for loop behaviour (`10f40d03`). The refactor must leave them byte-identical; a change to them is its own, reviewable commit. Phase 3 commit 1 records the operator's system prompt and tools, which today's goldens mask.
2. **Plan read-only.** A planner subagent reads the code and writes a plan with facts, ordered commits, tests and the decisions it needs. The lead checks it against the code.
3. **The owner decides** what people see. Technical choices the lead makes and writes down.
4. **Build in parallel where files are disjoint.** At most 3 subagents at once, each in its own git worktree, one commit each; the lead cherry-picks their commits onto `main` and runs `make check`.
5. **Review independently.** A reviewer subagent that did not write the code reads the diff against the plan; a fix subagent fixes what it confirms (`48d670f1` is phase 2's).
6. **Record what was built** in agent-harness.md (the phase row says what differs from the plan, on purpose) and the CHANGELOG bullets, in the phase's docs commit.

The lead used Opus; the subagents Sonnet 5.5 at high effort.

### Rules every subagent's brief carried

- Never push. Only the lead pushes, when the owner asks. (One subagent pushed in phase 2 anyway; the lead rebased onto it.)
- No `Co-Authored-By` trailer or other agent signature in commit messages (owner, 2026-12-02; the trailers of earlier commits were removed and `main` force-pushed).
- Never use the owner's real phones; tests use fakes and the demo phones.
- Locales: en, zh-Hans and ja in the same commit, then `go tool mygo generate cmd/automan`.
- UI: labels and states only, no explanatory sentences; selection is a full-row fill, never a short accent bar.
- A forced departure from the plan takes the option that keeps today's behaviour and is written down (see Deviations); never silently.
- Commit messages `feat(): / fix(): / refactor(): / test(): / docs(): / chore():`, short.

## Open items for the owner

### Signing and the first release

1. **Apple team.** The Pinky team `492J8Q67PF` (NATURAL SELECTION LABS) is still written in: `Makefile` (`RELEASE_SIGN`), `scripts/dist.sh`, `ios/build.sh`, `ios/app/project.yml`, `internal/update/install_darwin.go` (`TeamID`: the updater accepts only this team), `internal/update/install_darwin_test.go`, `cmd/automan/update_e2e_test.go`, `docs/RELEASING.md`, `docs/notes/{updates,ios,integration}.md`. The owner will give their team; replace every one in one commit. The Mac used so far has "Developer ID Application: suan liu (N2H7JT8GXD)", valid until 2031-05-09; whether that is the team to use is the owner's call.
2. **Apple App IDs** `app.automan.iphone.standalone`, `.tunnel`, `.activity` in that team.
3. **Secrets** in `zero-agentic/automan` (none set yet; `gh` is logged in with admin): `MACOS_CERTIFICATE`, `MACOS_CERTIFICATE_PASSWORD`; `NOTARY_API_KEY`, `NOTARY_API_KEY_ID`, `NOTARY_API_ISSUER` (or `APPLE_ID`, `APPLE_TEAM_ID`, `APPLE_APP_PASSWORD`); `COMPANION_KEYSTORE`, `COMPANION_KEYSTORE_PASSWORD`. The owner runs `scripts/companion-key.sh <folder outside the repo>` for the last two and keeps the files it writes (they are the only copy of the Android signing key). [RELEASING.md](../RELEASING.md) has the steps.
4. **Release 0.0.1** with `scripts/release.sh tag -push` once the secrets are set. No CI run has been seen on the repo yet; watch the first.

### Repository

5. **Old worktrees.** Phase 2's four worktrees under `.claude/worktrees/` (`agent-a11c1d37…`, `agent-a5060f04…`, `agent-a7af717f…`, `agent-ad37d380…`) and their branches are merged and can go (`git worktree remove`, `git branch -D`). Not removed: the owner was asked and did not answer.

### Left from the rename

6. `assets/readme/*` screenshots and GIFs, and `social-preview.png`, still show Pinky's window.
7. The client's watermelon accent (selection, focus ring) is unchanged; the new orange logo sits near the amber "Needs you" hue ([client.md](client.md)).
8. The iOS app was not built after the rename (no XcodeGen on the machine used); its Swift files were only read.
9. `automanctl` is not on the Mac's PATH after install; the docs give its full path.

## Known issues

- `go test -race ./ui` can time out: `TestBezelFollowsOrientation` runs ffmpeg and is slow under the race detector. Unrelated to the harness work.
- After the rename one `make check` failed once and passed in the two full runs after; not reproduced. The runner test also hung once for 15 s in phase 1 and never in 40 runs after.
- `GOOS=android` and `GOOS=ios` vet cannot run on the computer (no cgo); the phone cores build with `scripts/androidcore.sh` and `ios/build.sh`.

## Mockups

Self-contained HTML in [mockups/](mockups/); open in a browser. Not the app's code, and not exact: the decisions in the phase notes win.

- `phase3-settings-agents.html` (+ four PNGs): Settings › Agents with Connected / Definitions / Skills, the import sheet, a new definition. Approved direction for phase 3.
- `phase4-batch-task.html`, `phase4-task-center.html`: the batch task form and the task center, for phase 4.
- `agent-architecture.html`: Automan's agent layers next to pi's.

## Deviations

What the work did differently from its plan, and why. Phase 2's are also summed up in its row of the phase table in agent-harness.md.

### Rename: Pinky to Automan

- iOS bundle ids `cc.diygod.pinky…` became `app.automan.iphone…`, not `app.automan…`: `policy.IPhoneApp` treats every id under it as the iPhone app, and `app.automan` would have swallowed the Android companion and test apps (`app.automan.companionx` broke `TestIsAutomanApp`).
- MCP bundle author `DIYgod` became `zero-agentic` (`internal/agents/bundle.go`); Claude Desktop derives the extension id from it (`local.mcpb.zero-agentic.automan`).
- `ui.releaseDay` read the release day from the date-based version. Semver has no date, so it takes the feed's date in Asia/Shanghai, the day CHANGELOG.md's heading gets.
- `Copyright © 2026 DIYgod` (mygo.json files) and LICENSE are kept: Apache 2.0 requires keeping the notices.
- The unused `lemon` colour (`ui/style.go`) and `brand/explorations/` are gone.
- Test fixtures redone: test APKs rebuilt (throwaway key, signer 83f5df35), netmux auth-tag vector recomputed, passcode "Agent7!", sort-order expectations.
- Android launcher vectors have no shadow (vector drawables have no blur). The 16 px icon has plain white eyes with no pupils (pupils read as quote marks).
- Pinky-era compatibility removed in `dea7e4b1`: the old public companion signer, implicit claims, feature fallbacks, rules-file and history migrations, settings saved before services, the coreutils check, the Windows socket fallback, the CA key move, the old label, `companionctl keepon`. `cmd/automan/shimtools.go` stays: it handles tool changes between any two Automan versions.

### Phase 1: `internal/llm`

Accepted by the lead:

1. A 400 on Continue after a failed send is retried without pictures (the picture retry looks at the pictures after the last assistant message).
2. A refusal on the first turn followed by Continue may fall back from Chat to Responses again.

Forced by edge cases, keeping today's behaviour:

3. Role constants are `RoleUser`, `RoleAssistant`, `RoleTool`, because `Tool` is the schema type.
4. Responses user and tool items still escape `<`, `>` and `&` (`rItem.MarshalJSON` uses `json.Marshal`); the plan assumed none. The goldens showed it.
5. A Responses answer with no kept items returns an assistant message with `Raw` `[]` and API "responses", so the conversation stays on Responses with a nil `APIs`.
6. `Turn.Replace` resets the caller's `noImages`.
7. Bytes of pictures that will no longer be sent are freed on clearing, their count kept, as the old code did.
8. `run.count` is guarded by `err == nil || Tokens != zero`.
9. `NewSession()` always generates; the header goes only to OpenCode addresses.
10. `check`/`CheckResult` moved in step 4, not 3, because `check` needs `Send`.
11. `APIs.Responses` and `SetResponses` are exported.
12. Steps 2 and 3 used `lm`-prefixed names in pilot; step 4 renamed them.

New, not in the plan:

13. `internal/golden` (`Pretty`, `Compare`, `IgnoredHeaders`, `-update`) holds what `llm`'s golden test and the harness's `TestRecordedRunner` share; it imports nothing of Automan's and is allowed for tests only.
14. The runner goldens stay in `internal/harness/testdata/requests` (`runner-*.txt`); the other 56 moved to `internal/llm/testdata/requests`. `TestRecordedRunner` has its own small reply builders; the stale-file check exists for `llm` only.
15. `llm.Check(ctx, hc, apis, m, key) (CheckResult, Tokens)` replaces the key-less `pilot.Check`. `TestCheckFallsBackToResponses` and `TestCheckNoResponsesAPI` moved to `llm`; `TestCheckCountsUsage` stays in the harness.
16. `TestClearOldKeepsNotes` uses a literal notes text.

### Phase 2: agent core, transcripts, harness

Owner's decisions (2026-12-01): the Runner keeps its device-keyed signatures; closing Automan writes no `end`, the next start shows the task Interrupted, in the Ask box and in Activity (a new gateway outcome `interrupted`); Continue after a restart is a new gateway task; Dismiss writes `end: interrupted`; tasks agents hand Automan are not restored; the phone cores keep no transcripts; notifications are not written; a password in the task's own words stays in the `task` entry, as history keeps it in the title.

- The test type `harness` in `internal/standalone/standalone_test.go` and `ios/onphone/core_test.go` became `rig`; the test type `agent` in `agents_test.go` became `mcpAgent` (names only, they collided with imports). The `pilot:` error prefix became `harness:`.
- File names inside `internal/harness` kept (`pilot.go`, `pilot_test.go`). `pilot.go` keeps `Config`, `Status`, `Runner` and `run`; only the loop moved (`operator.go`, `tools.go`, `end.go`). The split into `runner.go`, `run.go`, `status.go`, `config.go` is left for later.
- `TurnEnd` carries `Turn` and `Err` only; newly cleared ids are a separate `Cleared` event, fired before `TurnStart` (the clear must be on disk before the request).
- `harness.Message` stays its own struct, not `= agent.Message`: tests build it with composite literals, which a type embedding `llm.Message` cannot take. `messageOf` converts.
- Each stretch (first or Continue) gets a new `agent.Agent` made of the last one's `Snapshot()` and its pending messages (`run.agentFor`). The agent's clock starts at `Run`, so a new agent takes the time already spent off `Limits.Time` (at least 1 ns). Continue in one process goes through the same path as a restart.
- Messages the person sends before the first agent exists wait in `run.early` with ids `m<n>`; the agent keeps them and numbers on after them. A restored run numbers from `transcript.Info.Seq`, so ids stay unique over any number of restarts.
- A `finish` call with unreadable arguments gets `invalid_argument` and the model may retry; it used to end the task failed with no summary.
- One `Notify` per message the model reads, not one per batch.
- `imports_test.go` for `harness` allows `internal/dataset` already; it checks non-test imports only.
- `phone_read_list` has a kept form of its own: history keeps none of a read's text, and the lines did carry a typed code. `Kept.Scan` holds `ScanView.keptSections`, masked by `scanMasker`. The agent's own result is unchanged (`gateway.TestKeptHidesTypedSecretsInAListRead`).
- `transcript.Header` has `Screen` (a task about the screen) and `Scheduled.On` (a schedule's task at all); `no_memory` is the effective memory switch, so a restart rebuilds the same tools.
- The transcript is created after `phone_connect`, so the header has the task id. Agent-handed tasks get one too (header `by`) and are never restored.
- The first `task` message and each `resume` message hold the phone's first screen in its kept form.
- Secrets are decided per result; a turn's assistant message is written after its last result; its `raw` is dropped when any call of the turn was masked or holds a secret. The list of secrets lives in memory only; a restarted task starts with none, which is safe because the file already holds only the mask.
- A secret the model writes in its text one turn before it types it cannot be caught: that entry is already written. History gives the same guarantee, not a stronger one.
- A write error to a transcript stops writing for that stretch and is logged once; the task goes on.
- `Gateway.MarkInterrupted` also relabels `disconnected` (a clean quit ends each task's MCP session first, recorded as `disconnected`), not only `gateway stopped`. Only the transcripts' last gateway tasks are touched (`TestMarkInterrupted`).
- The sweep runs at start and daily, not on every task event. A transcript a run holds, one under a minute old, or one with no task id is not swept by task; one with no task is deleted when ended or open for 24 h.
- A restored run's Steps is the transcript's tool-result count, Cost is computed from its tokens, Log is empty; `Suggested` and the guides already sent are not restored (a guide may be sent once more on Continue).
- A Continue that fails to load the transcript leaves the run restored, so Dismiss still ends it.
- A wire that ends at a `send` the crash left gets the continuing message as a second user message; `llm` merges them.
- Review fixes (`48d670f1`): the fail-closed kept form is an MCP receiving middleware (`mcp.keepSafely`); an error result's kept text is `error: internal`. `transcript.Open` and `Append`'s rollback truncate with `os.Truncate`, not through the O_APPEND handle (Windows). `Transcript.Ended()` is new. `Runner.abandon` does its file work off the UI thread. `TestScheduledRunCutOffByARestart` pins that a scheduled unattended run cut off by a restart continues as the person's.
