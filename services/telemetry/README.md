# Automan's telemetry Worker

A Cloudflare Worker that takes the usage reports and crash reports Automan sends ([docs/TELEMETRY.md](../../docs/TELEMETRY.md), [internal/telemetry](../../internal/telemetry)) and keeps them in a D1 database. Feedback does not come here: it goes to GitHub issues.

- `POST /v1/usage` and `POST /v1/crash`: JSON, checked by [src/validate.js](src/validate.js) (shape, counter names, sizes: 64 KB for usage, 1 MB for a crash); 204 when stored, 400 when refused, 413 when too large, 429 after 30 reports a minute from one address.
- A usage report with the install id `00000000000000000000000000000000`, or a crash report whose id starts with `test-`, is checked but not stored.
- Usage reports are one row per install and period: a report sent again after a failure replaces the first. Crash reports are stored once each.
- A cron at 03:23 UTC deletes usage reports older than 400 days and crash reports older than 180.
- No IP address, request header or Workers Logs are kept.

Deployed with [`cf`](https://developers.cloudflare.com/cf/) in Automan's Cloudflare account ([cloudflare.config.ts](cloudflare.config.ts) names it) as `automan-telemetry` at https://telemetry.automan.run (and https://automan-telemetry.telanflow.workers.dev, where 0.0.2 sends), with the D1 database `automan-telemetry` (APAC). The app's address is `telemetry.Endpoint` in [internal/telemetry/telemetry.go](../../internal/telemetry/telemetry.go).

`cf` builds it with the Cloudflare Vite plugin ([vite.config.ts](vite.config.ts)). Install the tools once (`npm install`; `cf auth login` before the first remote command), then, from this folder:

```sh
node --test                                        # the validator's tests
cf d1 migrations apply <database id> --local
cf dev -- --port 8787 --host 127.0.0.1            # with a local database
./smoke.sh                                         # what it takes and refuses (test reports only)
AUTOMAN_TELEMETRY_TEST_URL=http://127.0.0.1:8787 go test -run TestAgainstTheWorker ../internal/telemetry   # real reports from the Go client
```

The database id is the one in cloudflare.config.ts. Deploying:

```sh
cf d1 migrations apply <database id>   # new files in migrations/ first
cf deploy
./smoke.sh https://telemetry.automan.run
```

Reading what came in (`--local` reads the local database):

```sh
./report.sh            # the last 7 days: installs, versions, systems, counters, crashes
./report.sh 30         # the last 30 days
./report.sh crashes    # the latest crash reports
./report.sh crash <id> # one crash with its stack
./report.sh sql "SELECT …"
```
