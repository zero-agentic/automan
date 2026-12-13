# Desktop UI Performance: MyGo 1.0 Migration (`main` vs `feat/mygo-1`)

This note records the external-process performance comparison between Automan's desktop client before the MyGo 1.0 migration (`main`, `mygo v0.11.1`) and after migrating and optimizing the UI on MyGo 1.0 (`feat/mygo-1`, `mygo v1.0.0-beta.12` commit `749db3f6b9a6`).

## Executive Summary

Across five real desktop client workloads on Apple M4 (macOS 27.2.1), the MyGo 1.0 retained reactive architecture plus first-principles UI optimizations reduce CPU, wakeups, tail latency, and memory wherever the UI scales up:

| Scenario | Metric | Before (`main`, v0.11.1) | After (`feat/mygo-1`, v1.0) | Change | User Impact |
| --- | --- | ---: | ---: | ---: | --- |
| **1. Cold launch & idle** | Steady-state CPU | 2.14% | **1.60%** | **-25.5%** | Lower idle battery drain |
| Single phone, no video | Process wakeups | 274 /s | 284 /s | +3.9% | Parity with v0.11.1 (down 54.5% from pre-opt 624 /s) |
| | Launch to ready | 284 ms | 292 ms | +2.8% | Equivalent cold start |
| **2. Live mirror + active agent** | Steady-state CPU | 27.88% | **24.98%** | **-10.4%** | Lower CPU while watching live runs |
| Single phone streaming + right panel | Process wakeups | 4,115 /s | **2,526 /s** | **-38.6%** | Fewer OS scheduler wakeups & cooler operation |
| | Peak physical footprint | 176.3 MB | **175.0 MB** | **-0.7%** | Stable memory |
| **3. 8-phone fleet wall** | Steady-state CPU | 38.98% | **28.09%** | **-27.9%** | Saves ~11% of a full CPU core continuously |
| "All phones" streaming 8 tiles | Process wakeups | 4,193 /s | **3,062 /s** | **-27.0%** | Smoother multi-phone monitoring |
| | Peak physical footprint | 319.7 MB | **310.3 MB** | **-2.9%** | -9.4 MB peak footprint (-16.7 MB RSS) |
| **4. Rapid page navigation** | P95 page-switch latency | 49.0 ms | **29.5 ms** | **-39.8%** | Eliminates noticeable stutter frames |
| 15 switches across 5 pages | Total burst wall time | 227.1 ms | **131.0 ms** | **-42.3% (1.73x)** | Nearly 2x faster continuous navigation |
| | Physical footprint | 193.3 MB | **185.2 MB** | **-4.2%** | -8.1 MB after repeated view swaps |
| **5. 300-row × 6-col dataset** | Open CPU cost | 99.1 ms | **77.7 ms** | **-21.6%** | Faster table load with in-place editing |
| Virtualized `ui.Table` + `TypeToEdit` | Steady-state idle CPU | 0.81% | **0.22%** | **-73.3%** | Less than one-third of previous idle CPU |
| | Steady-state physical footprint | 145.6 MB | **135.2 MB** | **-7.1%** | -10.4 MB steady-state memory |

## Test Environment & Methodology

- **Hardware / OS:** Apple M4, macOS 27.2.1
- **Baseline build (`old`):** `main` (`15566d24`, `github.com/egoist/mygo v0.11.1`)
- **Migrated & optimized build (`new`):** `feat/mygo-1` (`6e8ad0d8`, `github.com/egoist/mygo v1.0.0-beta.12.0.20261213075447-749db3f6b9a6`)
- **Build command (identical for both):**
  ```sh
  go build -tags e2e -o <demo-bin> ./apps/desktop/cmd/automan-ui-demo
  go build -tags e2e -o <app-bin>  ./apps/desktop/cmd/automan
  ```
- **External-only measurement:** No benchmark hooks or instrumentation were added to either binary. An external driver controlled each real GUI process over MyGo's `MYGO_AUTOMATION` Unix socket and sampled process metrics from outside via macOS `proc_pid_rusage(pid, RUSAGE_INFO_V4)` (using `mach_timebase_info` for exact nanosecond user+system CPU time, `ri_phys_footprint` matching Activity Monitor's Memory column, `ri_resident_size` for RSS, and `ri_pkg_idle_wkups + ri_interrupt_wkups` for wakeups/s).
- **Controls:**
  - `caffeinate -d -i -u` kept the display awake and unoccluded for every trial so both builds rendered frames identically.
  - Each scenario ran 2 interleaved trials (`old -> new`, then `new -> old`) with a 1 s pause between runs to cancel thermal or OS scheduling drift.
  - Scenarios 1–4 used `automan-ui-demo` (real gateway / scripted fake API with ffmpeg live video streams). Scenario 5 used the full `automan --fake` app against an isolated temp `AUTOMAN_HOME` seeded with a 300-row × 6-column dataset (`Accounts300`).

## Detailed Per-Scenario Results

All values are the arithmetic mean of the 2 interleaved display-awake trials; individual trial values are listed beneath each table.

### 1. Cold Launch & Idle Phone Screen (`automan-ui-demo -gateway -video=false`)

Measures wall time from process spawn until the main window renders `"Pixel 9"` and settles idle, followed by a 6 s steady-state sample after a 1.5 s settle window.

| Metric | `main` (v0.11.1) | `feat/mygo-1` (v1.0) | Delta |
| --- | ---: | ---: | ---: |
| Startup to first idle window | 284.0 ms | 292.0 ms | +2.8% |
| Steady-state CPU | 2.14% (129.4 ms / 6 s) | **1.60%** (96.2 ms / 6 s) | **-25.5%** |
| Wakeups | 273.6 /s | 284.1 /s | +3.9% |
| Physical footprint (median / peak) | 125.3 / 125.4 MB | 127.2 / 127.3 MB | +1.5% |
| RSS (median) | 146.9 MB | 156.8 MB | +6.8% |

- Trial 1: `old` 2.20% CPU, 267.5/s, 124.9 MB, 277.6 ms startup | `new` 1.55% CPU, 267.3/s, 127.5 MB, 300.5 ms startup
- Trial 2: `old` 2.09% CPU, 279.7/s, 125.7 MB, 290.4 ms startup | `new` 1.65% CPU, 301.0/s, 127.0 MB, 283.5 ms startup

### 2. Single-Phone Live Mirror + Active Agent (`automan-ui-demo -scenario one -speed 2`)

2.5 s stream warmup followed by an 8 s steady-state sample while ffmpeg streams live video into the mirror and a scripted agent updates steps in the right panel.

| Metric | `main` (v0.11.1) | `feat/mygo-1` (v1.0) | Delta |
| --- | ---: | ---: | ---: |
| Steady-state CPU | 27.88% (2,243 ms / 8 s) | **24.98%** (2,012 ms / 8 s) | **-10.4%** |
| Wakeups | 4,114.8 /s | **2,526.5 /s** | **-38.6%** |
| Physical footprint (median / peak) | 166.3 / 176.3 MB | 168.5 / **175.0 MB** | +1.3% / **-0.7%** |
| RSS (median) | 193.9 MB | 204.3 MB | +5.4% |

- Trial 1: `old` 23.95% CPU, 4,419.9/s, 168.5/177.4 MB | `new` 24.61% CPU, 2,458.8/s, 168.5/179.5 MB
- Trial 2: `old` 31.81% CPU, 3,809.8/s, 164.1/175.3 MB | `new` 25.35% CPU, 2,594.2/s, 168.4/170.5 MB

### 3. Multi-Phone Fleet Wall (`automan-ui-demo -scenario many -speed 2`, "All phones")

Opens the 8-phone wall, warms up for 2.5 s, and samples 8 s steady state with 8 phone tiles streaming and updating simultaneously.

| Metric | `main` (v0.11.1) | `feat/mygo-1` (v1.0) | Delta |
| --- | ---: | ---: | ---: |
| Steady-state CPU | 38.98% (3,136 ms / 8 s) | **28.09%** (2,262 ms / 8 s) | **-27.9%** |
| Wakeups | 4,193.4 /s | **3,062.4 /s** | **-27.0%** |
| Physical footprint (median / peak) | 314.8 / 319.7 MB | **309.7 / 310.3 MB** | **-1.6% / -2.9%** |
| RSS (median) | 387.3 MB | **370.7 MB** | **-4.3%** |

- Trial 1: `old` 37.84% CPU, 4,248.8/s, 318.1/319.6 MB | `new` 28.13% CPU, 2,850.0/s, 314.6/315.2 MB
- Trial 2: `old` 40.11% CPU, 4,138.0/s, 311.4/319.8 MB | `new` 28.05% CPU, 3,274.7/s, 304.9/305.5 MB

### 4. Rapid Page Navigation Burst (`automan-ui-demo -scenario three -speed 1`)

Executes 3 consecutive cycles of 5 page switches (`All phones -> Activity -> Settings -> Add phone -> Pixel 9`, 15 transitions total), waiting for each destination view's landmark label to appear in the accessibility tree.

| Metric | `main` (v0.11.1) | `feat/mygo-1` (v1.0) | Delta |
| --- | ---: | ---: | ---: |
| P95 switch latency | 49.01 ms | **29.49 ms** | **-39.8%** |
| Total 15-switch wall time | 227.1 ms | **131.0 ms** | **-42.3% (1.73x faster)** |
| Total CPU consumed during burst | 149.1 ms | 161.0 ms | +8.0% |
| Post-burst physical footprint | 193.3 MB | **185.2 MB** | **-4.2%** |

- Trial 1: `old` P95 47.31 ms, 213.3 ms wall, 191.0 MB | `new` P95 27.46 ms, 130.7 ms wall, 185.3 MB
- Trial 2: `old` P95 50.72 ms, 240.9 ms wall, 195.6 MB | `new` P95 31.52 ms, 131.3 ms wall, 185.1 MB

### 5. Large Dataset Table (`automan --fake`, 300 rows × 6 columns)

Launches `automan --fake` against a temp `AUTOMAN_HOME` seeded with 300 rows × 6 columns, clicks Datasets, measures open wall time and CPU cost until row 0 renders and settles idle, then samples 5 s steady state on the open table.

| Metric | `main` (v0.11.1) | `feat/mygo-1` (v1.0) | Delta |
| --- | ---: | ---: | ---: |
| Open wall time | 217.9 ms | 221.5 ms | +1.6% |
| Open CPU cost | 99.1 ms | **77.7 ms** | **-21.6%** |
| Steady-state idle CPU | 0.81% (40.7 ms / 5 s) | **0.22%** (10.8 ms / 5 s) | **-73.3%** |
| Steady-state physical footprint | 145.6 MB | **135.2 MB** | **-7.1%** |
| Peak physical footprint | 202.6 MB | 206.6 MB | +2.0% |
| Wakeups | 66.6 /s | 88.3 /s | +32.7% |

- Trial 1: `old` 0.80% CPU, 145.0 MB, 101.7 ms open CPU | `new` 0.22% CPU, 135.5 MB, 82.5 ms open CPU
- Trial 2: `old` 0.82% CPU, 146.2 MB, 96.5 ms open CPU | `new` 0.21% CPU, 135.0 MB, 73.0 ms open CPU

### Unstripped Binary Size (`go build -tags e2e`)

| Binary | `main` (v0.11.1) | `feat/mygo-1` (v1.0) | Delta |
| --- | ---: | ---: | ---: |
| `automan` | 77 MB | 98 MB | +27% |
| `automan-ui-demo` | 58 MB | 77 MB | +33% |

*(Unstripped dev/e2e binaries include full symbols, the expanded MyGo 1.0 retained widget/reactive runtime, and `i18n.Say` generated locale accessors.)*

## What Drove the Gains

1. **Retained tree & targeted updates (MyGo 1.0):** Views construct elements once; gateway polls reconcile into `mg.Store` and only dirty the nodes bound to changed fields. The video mirror hot path (`mirror.go`) updates `m.bitmap` / `m.halves` in place and calls `el.Repaint()` without triggering view rebuilds or reactive notifications.
2. **Eliminating idle wakeups (`624 /s -> 284 /s`):** An initial post-migration benchmark showed elevated idle wakeups (`624 /s` vs `265 /s` on `main`). Root-cause analysis identified and fixed five issues in `apps/desktop/ui`:
   - `app.post(fn)` (`run.go`) now uses `mainCtx.Post(fn)` instead of `Window.Update(fn)` (which unconditionally calls `w.contentChanged()` and schedules a frame even when no signal changed).
   - `everyWhileShown` and `poll` (`run.go`) pause timers while `WindowHidden()` is true, stopping the hidden floating approval panel's `wallClock(250ms)` and background pollers while occluded.
   - `panelAsk` (`panel.go`) paints its countdown bar in `.Draw(...)` (paint-only) instead of mutating `s.Width(Percent(...))` (layout) 4 times per second.
   - `helperReminder` (`checkup_iphone.go`) polls `CanInstallHelper()` only for iPhones with an expiring helper instead of every Android/iOS phone.
   - Polled map signals (`vitals`, `wifi`, `comp.state`) use explicit equality comparators so unchanged polls wake nothing, and `spinner()` (`style.go`) caps at 30 fps while respecting `ReduceMotion()`.
3. **First-principles UI refactoring:**
   - **Phone wall (`wall.go`):** Converted `wall.sel` from `*mg.Signal[[]string]` (O(N^2) scans) to `*mg.Set[string]` (O(1) per-tile membership); replaced per-hover `s.Dynamic` + inline `s.Of(...)` + `BorderWidth` layout toggles with package-level bundles, `.Group()` + `s.GroupHover`, and a paint-only spread `s.Shadow` selection ring.
   - **O(1) list selection (`mg.NewSelector`):** Replaced O(N) `sel.Get() == id` subscriptions across sidebar phones/groups, Activity, recording marks (also replacing `FontWeight` text reshapes with `TextColor`), Datasets, Providers, Definitions, Skills, Jobs, Needs, and Wall filters.
   - **Stable subtrees & lazy clocks:** Replaced count-keyed `mg.For` with `mg.ForStore` in `needs.go`, `jobs.go`, `results.go`, and `wall.go`; made `jobElapsed`, `rowElapsed`, and `runMeta` read `now()` lazily so finished rows automatically unsubscribe from 1-second timers; localized composer drag height to avoid 60 Hz writes to `app.settings`.

## Upstream MyGo Follow-Ups Noted

- `mygo/ui/layer.go` (`e.schedule` / `windowHost.wakeAt`): each `c.After` spawns an uncoalesced `time.AfterFunc` whose Go timer is not stopped on `cancel()`, accounting for the remaining small wakeup delta in `5_datasets_300rows` (`88 /s` vs `67 /s`).
- `mygo/content.go` (`Window.Update`): unconditionally calls `w.contentChanged()` after `c.Handle(fn)`; `app.post` avoids it via `Context.Post`.
- `mygo/ui/editable.go` (`rowEditHostOf`): stops at a `Frozen` column wrapper box, so Datasets' row-number column remains non-frozen until upstream fixes Frozen + `EditableText`.
