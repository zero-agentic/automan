# Telemetry: usage statistics, crash reports, feedback

What people get and how to turn it off is in [docs/TELEMETRY.md](../TELEMETRY.md); the backend is in [services/telemetry/README.md](../../services/telemetry/README.md). These notes are for working on it.

## Decisions (owner)

- Usage statistics and crash reports go to a Cloudflare Worker with D1 in Automan's own Cloudflare account, https://telemetry.automan.run (`telemetry.Endpoint`), deployed with `cf` since 2026-12-09. 0.0.2 sends to its workers.dev address, https://automan-telemetry.telanflow.workers.dev, which stays on while 0.0.2 is in use. Stored in D1 only; `services/telemetry/report.sh` reads them. 0.0.1 sent nothing: the Worker Pinky used was in the RSS3 account.
- Usage statistics are on by default and the first run shows no note about them. Crash reports go out by themselves while they are on: Settings › Privacy has one switch, and `DO_NOT_TRACK` stops both.
- Feedback goes to GitHub: Send Feedback opens a new issue in zero-agentic/automan with the Feedback form (`.github/ISSUE_TEMPLATE/feedback.yml`) filled in, and the person submits it with their own account. No e-mail field and no backend for it. The `feedback` label exists for the form.

## How it fits together

- `internal/telemetry.Client` (`Open`) owns `~/.automan/telemetry.json`: counters (`Count`, `Add`), gauges (`Max`), phones counted once a period by salted hash (`SeePhone`). `Run` saves every five minutes, sends crash reports at once and a usage report once a period is 24 hours old, backing off from an hour to a day after failures. The process that holds the gateway opens it (apps/desktop/cmd/automan `startTelemetry`), so one process at a time writes the file.
- Counting comes from three places, none of them inside the gateway: `Client.Observe` reads the gateway's views (phones, runs, needs); `telemetry.Gateway` wraps `*gateway.Gateway` for the desktop client and counts what the person does, and the client's own automatic updates of the companion app (it embeds the gateway, so the client's type assertions still find every method; `TestGatewayKeepsMethods` fails when a signature drifts); `Client.MCPMiddleware`, through `mcp.Server.Use`, counts tool calls, result statuses and agents. Only fixed vocabularies become counter names; anything else counts as `other`. Virtual phones (`Info.Virtual`) count under the platforms `ios_simulator` and `android_emulator` (`platformName`), so Simulators and emulators that developers start do not swell the phone counts; the worker takes any counter name its pattern allows, so it needed no change.
- Crashes: `CaptureCrashes` runs first in `runApp` and `runDaemon`. Each process writes a JSON header to `~/.automan/crashes/<process>-<start>-<pid>.run`, holds a lock on it (flock; LockFileEx on Windows) and gives it to `runtime/debug.SetCrashOutput`; `Stop` removes it on a clean exit. The next process to start turns files whose lock is free into reports (`<id>.json`, redacted) or `<id>.unclean` markers, which the client counts.
- The runtime has one crash output, and each `SetCrashOutput` replaces the last. In a packaged app, MyGo's `App.Run` gives it `crash.log` in MyGo's logs folder (`App.Path(PathLogs)`, since MyGo 0.11), which would leave every app crash as an unclean exit without a report. `runApp` registers `Crashes.Reclaim` with `mygo.App.WhenReady` before anything else, which hands the `.run` file back once MyGo is ready (`TestReclaimTakesTheCrashesBack`). A crash between `App.Run`'s start and that moment still goes to `crash.log` and counts as an unclean exit; MyGo leaves that file there, usually empty. `automan daemon` runs no MyGo.
- The runtime prints a fatal error's message before it starts copying to the crash file, so such a report's reason is the function that failed, or the `fatal error:` line of `daemon.log` for a daemon `automan mcp` started (its standard error goes there). Signals (`SIGQUIT: quit`, `SIGSEGV: …`) and panics keep their own first line.
- Feedback: `Client.Diagnostics` reads the phones, settings lines, Tailscale's lines (`tailnetDiagnostics` in `apps/desktop/ui/tailnet.go`: no tailnet or device names, since the `Redactor` takes out e-mail addresses but not a tailnet named after a domain or a GitHub account, nor a device's name) and the ends of `automan.log` and `daemon.log`, redacted (`Redactor`); `telemetry.IssueURL` builds the GitHub address, dropping the oldest log lines until it is under 7.5 KB.

## Running and testing

```sh
go test ./internal/telemetry ./apps/desktop/ui                           # crash tests re-run the test binary as a crashing child
go test -tags e2e -run TestTelemetryInTheApp ./apps/desktop/cmd/automan  # the app over MyGo automation; screen unlocked
cd services/telemetry && node --test && cf dev -- --port 8787            # then ./smoke.sh, and the Go client:
AUTOMAN_TELEMETRY_TEST_URL=http://127.0.0.1:8787 go test -run TestAgainstTheWorker ./internal/telemetry
```

Development builds (version `0.0.0-dev`) never send; set `AUTOMAN_TELEMETRY_URL` to a local Worker to try sending, or `-` to send nothing from any build. `AUTOMAN_E2E_URLS` (e2e builds only) logs the addresses the app would open in the browser.

What was checked where: everything above on macOS 27.2 (arm64), including a SIGQUIT crash of the real app sent at the next start and the deployed Worker answering `smoke.sh`. Windows and Linux build and vet; the Windows file lock and the Linux `os_version` are untested on those systems.

## Open

- No first-run note, by decision: people learn about the statistics from Settings, the README and docs/TELEMETRY.md. In the EU a random install id may count as personal data.
- Feedback links work for people outside the repository once it is public and the form is on `main`.
