# pomodoro — pomodoro timer of the activization ecosystem

Desktop app for Windows 10/11 built with Wails v2: one Go process with a React UI, an embedded REST/MCP API and events published to Kafka. The same engine, plan and frontend also run on Android. It is the main source of work facts for the motivation bot: pomodoros running means work is happening.

## Features

- Timer state machine `idle → focus → short_break / long_break`. The day structure comes from the plan: a block ends with a long break or at a period boundary, and `day_blocks` only sets the rhythm of long breaks (after every `day_blocks[0]` pomodoros inside a period). In `idle` the dial shows the length of the next planned session (`state.next_planned_seconds`) with "planned at HH:MM" under it; the break after a pomodoro is the break of its slot; "pomodoro X of Y (block N)", `day_total` and `day_blocks` in `state` are counted from the plan blocks.
- Pause and resume with accumulated `paused_total_seconds`.
- Early finish with partial credit: "Finish" (also in the overlay) ends the focus now and credits the share of the pomodoro by actual focus time without pauses, rounded to the nearest of 0, ¼, ⅓, ½, ⅔, ¾, 1. While a focus runs, the UI shows what would be credited right now. The share is stored in `sessions.credit_twelfths` (0, 3, 4, 6, 8, 9, 12), the exact focus time in `sessions.focus_seconds`. A zero share is recorded as an abandoned pomodoro and does not advance the plan, but the time is kept. "Stop" abandons without credit. Task progress (`POST /occurrences/{id}/progress`) receives the actual focus minutes, only after a focus.
- Starting any planned pomodoro from the list. Every unfinished slot has its own start/pause button. Starting another slot parks the running focus (it is paused and its session stays open) and the chosen slot moves to the current position; the parked pomodoro goes right after it and keeps its elapsed time. Resuming a parked slot continues its session instead of starting a new one. Slots that have ever run show the elapsed focus time (running, paused or done); slots that never started show no time. When the current slot is parked, the main button resumes it.
- Parked focus sessions from today survive a restart of the app. Hanging sessions from earlier days, and running ones after a crash or sleep, are closed as `interrupted` on the next start or at the day change.
- Binding "what I was doing": a text label or a task from an external source (tasks REST, URL is configurable); finished sessions of the day can be rebound.
- Day plan anchored to the time of day. The active day (`day_start_minutes` / `day_end_minutes`, 06:00–20:00 by default) is cut into periods: free time between events and windows, which are tasks with a fixed time and pomodoros (for example "Work" 10:00–19:00). Events without pomodoros (`requires_pomodoro=false`) are cut out of the day, everything outside the active day is ignored. Every slot has a planned start, and no slot crosses its period boundary or the end of the day. The number of pomodoros is the capacity of the day, not the sum of `day_blocks`. Flexible tasks (`effort_minutes`) get the remaining slots by effort and priority weight; what does not fit goes to "Did not fit today" at the end of the plan, without times. Every slot can be edited (task or label, its own focus and break lengths, `-1` returns the plan value), and edits survive rebuilds.
- Window share: `window_share_percent` (67 by default) of all window pomodoros of the day, including done ones, go to the window task; the rest go to other tasks spread evenly through the window (with a share of 50% or more two foreign pomodoros never go in a row). 100% gives the window only to its task, 0% leaves the window free for other tasks.
- Lengths fitted to periods: every period is filled exactly (`FitPeriod`). Focus shrinks to no less than 2/3 of the setting, breaks are never shorter than set, and a long break follows every block of `day_blocks[0]` pomodoros inside a period. If the next period starts right after, a short break is reserved at the end of the current one so the next starts on time. A per-slot edit and a day preset override the automatic lengths.
- Recount from facts: the forecast start of a slot is the later of the chain from now (running pomodoro, pending break, pause) and its planned time. Done slots show their real start and the running one keeps its own. If an unfinished slot no longer fits its period, the plan is rebuilt from now with done and running slots frozen.
- Plan UI: slots grouped by periods with headers like "10:00–14:00 · Work" and a counter "Work 5 of 8 · others 3". The plan rereads every minute and on every state change. In browser and Android mode the reasons of a change (`started`, `completed`, `stopped`, `paused`, `resumed`, `settings`, `day_rolled`) are derived from state snapshots, so the plan, the session list and the end signal update the same way as on desktop.
- Day presets: the current plan (slot count and lengths) is saved under a name and assigned to weekdays; on such a day pomodoros are laid out from the preset in order.
- Day progress: dots by blocks, long breaks are separated by wider gaps.
- Overlay: a small frameless, always-on-top, translucent window with a shrinking circular timer. When a focus starts, the main window collapses into the overlay automatically and the overlay is placed at the top center of the screen with the top 20% of the circle off-screen. It can be dragged, size, opacity and digits are adjustable on the fly, a double click on the circle or Esc returns the main window, and it returns by itself when the timer stops.
- Background startup: the window opens at once even when the database is not reachable yet (for example before the SSH tunnel is up) and keeps connecting with a backoff from 2 to 15 seconds.
- End sound: a built-in chime (go:embed) or a custom file (wav, mp3, ogg), played by the frontend through HTML Audio.
- Persistence: PostgreSQL 16 (GORM and golang-migrate), outbox to Kafka `pomodoro.events` (CloudEvents 1.0, focus events only). Kafka being down does not affect work: events wait in the outbox.

## Structure

```
pomodoro/
├── main.go               Wails entry point, sound asset handler
├── app.go                App: frontend bindings, background core startup, overlay
├── plan.go               day plan and preset bindings
├── overlay_windows.go    Win32 placement of the overlay (top center, no activation)
├── wails.json            Wails CLI config and version info
├── docker-compose.yml    PostgreSQL 16 on port 5434
├── frontend/             React 18, TypeScript, Vite, Tailwind
│   └── src/
│       ├── App.tsx       main screen, main and overlay modes
│       ├── api.ts        Wails bindings or REST adapter
│       └── components/   TimerRing, TimerPie, DayProgress, BindingPicker,
│                         PlanToday, SessionsToday, SettingsView, Overlay
├── mobile/               gomobile package: engine, plan and REST on SQLite
├── android/              Kotlin wrapper (WebView and settings)
├── cmd/
│   ├── sync-server/      server side of the phone sync
│   └── uitest-server/    test server for the Playwright suite
├── uitest/               Playwright UI tests
└── internal/
    ├── config/           viper: POMO_* over .env
    ├── engine/           timer state machine, parked sessions
    ├── plan/             day plan: periods, slots, effort split, presets, starting a slot
    ├── handler/          Gin REST /api/v1, MCP /mcp, sync endpoints
    ├── relay/            outbox relay to Kafka (sarama)
    ├── syncer/           two-way sync of the phone and the PC
    ├── tasksclient/      client of the external task source
    ├── store/            repository interfaces, GORM implementation, memstore for tests
    ├── models/           sessions, settings, plan_slots, presets, preset_schedule, events_outbox
    ├── migrate/          golang-migrate, embedded SQL migrations for PostgreSQL and SQLite
    ├── sqlitemigrate/    migration runner for SQLite
    ├── sound/            built-in chime ding.wav
    └── logger/           zap
```

## Getting started

1. PostgreSQL in the project directory (Docker in WSL):

```powershell
wsl -d Ubuntu-22.04 -- docker compose up -d
```

2. Kafka (optional) from `infra/` of the ecosystem meta repository.

3. Build and run:

```powershell
wails build
.\build\bin\pomodoro.exe
```

The frontend is built automatically (`-s` skips it). Development mode: `wails dev`.

4. Install as a Windows app with `infra/windows/install-desktop-apps.ps1` from the meta repository: it copies the exe and `.env` to `%LOCALAPPDATA%\Programs\Activization\pomodoro`, adds a Start menu shortcut, an entry in Installed apps and a startup entry. Rerun it after every build to update; `-Uninstall` removes everything.

## Configuration

`.env` in the project directory or next to the executable (see `.env.example`); environment variables with the `POMO_` prefix take precedence.

| Variable | Default | Meaning |
|---|---|---|
| POMO_HTTP_PORT | 8082 | port of the embedded API and MCP |
| POMO_DB_DRIVER | postgres | `postgres` or `sqlite` |
| POMO_DB_HOST / POMO_DB_PORT | localhost / 5434 | PostgreSQL |
| POMO_DB_USER / POMO_DB_PASSWORD / POMO_DB_NAME | pomodoro | database access |
| POMO_DB_SSLMODE | disable | sslmode |
| POMO_DB_PATH | pomodoro.db | SQLite file |
| POMO_KAFKA_BROKERS | localhost:9094 | comma-separated brokers |
| POMO_KAFKA_TOPIC | pomodoro.events | event topic |
| POMO_TASKS_URL | http://localhost:8081 | external task source |
| POMO_TASKS_SOURCE | tasks | `source` value of a binding |
| POMO_SYNC_URL / POMO_SYNC_TOKEN / POMO_SYNC_INTERVAL_SECONDS | empty / empty / 60 | two-way sync of sessions, settings, presets and schedule |
| POMO_LOG_LEVEL | info | debug, info, warn, error |

User settings of the timer (lengths, day blocks, autostarts, sound, overlay, plan layout) live in the `settings` table and are edited in the UI and through MCP. Plan layout: `day_start_minutes` / `day_end_minutes` (360 / 1200 by default), `window_share_percent` (67) and `day_blocks` (rhythm of long breaks).

Migrations run at desktop startup. The latest are PostgreSQL `0010_parked_sessions` and SQLite `0005_parked_sessions`: only one running session is allowed instead of one open session, so a paused focus can stay open while another runs, and `plan_slots.session_id` links a slot to its session.

## Android

The same engine, plan and frontend on a phone, without duplication.

- `mobile/` — gomobile package: engine, plan and REST/RPC on SQLite (`ncruces/go-sqlite3`, no raw syscalls, otherwise Android seccomp kills the process) on `127.0.0.1:18082`, serving the built frontend.
- `android/` — Kotlin wrapper: WebView and settings (tasks URL, sync URL and token).
- `frontend/src/api.ts` talks to Wails bindings and events on desktop and to `/api/v1/rpc` with state polling on the phone and in a browser.

Build: `deploy\build-android.ps1` (frontend → `mobile/webdist` → `gomobile bind` → gradle APK).

## API (localhost:8082, prefix /api/v1)

- `GET /healthz` — status.
- `GET /api/v1/state` — state machine snapshot (phase, remaining time, day blocks).
- `GET /api/v1/sessions?from&to` — sessions of a period (RFC3339 or YYYY-MM-DD, today by default).
- `GET /api/v1/sessions/active` — the running or paused session (`session: null` if none).
- `POST /api/v1/sessions` — start: `{kind: focus|break|next, label?, task?{source, external_id, title_snapshot}}`.
- `POST /api/v1/sessions/{id}/stop` — `{outcome: completed|abandoned}` (abandoned by default). `completed` before the timer ends is an early finish with partial credit; `state.credit_today` is the credited sum of the day.
- `POST /api/v1/sessions/{id}/pause`, `POST /api/v1/sessions/{id}/resume` — pause and resume.
- `PATCH /api/v1/sessions/{id}` — rebind `{label}` or `{task}`.
- `GET /api/v1/settings`, `PUT /api/v1/settings` — settings.
- `POST /api/v1/rpc/start-slot` — `{idx}`: start or resume the pomodoro of a plan slot, parking the running focus; returns the state snapshot. The other `/api/v1/rpc/*` calls serve the frontend in browser and Android mode.

Errors: `{"error":{"code":"...","message":"..."}}` with codes `session_active`, `no_active_session`, `already_paused`, `not_paused`, `not_active`, `not_found`, `invalid_input`, `invalid_json`, `not_focus`, `slot_not_found`, `slot_done`.

The API is meant for one local user: no authentication and open CORS (`*`), so MCP clients and local tools work without setup. Any website in the browser can call `localhost:8082`, so do not expose the port.

## MCP (localhost:8082/mcp, streamable HTTP)

Tools: `get_active_session`, `start_focus`, `stop_session`, `get_today_stats`, `get_day_plan`, `set_plan_slot` (task or label of a slot and its own `focus_minutes` / `break_minutes`, -1 returns the plan value), `refresh_day_plan`, `update_plan_settings` (`day_start_minutes`, `day_end_minutes`, `window_share_percent`, `day_blocks`; an empty call returns the current values, the plan rebuilds after a change).

## Events (Kafka `pomodoro.events`, CloudEvents 1.0)

Focus sessions only: `pomodoro.started`, `pomodoro.completed`, `pomodoro.abandoned`, `pomodoro.interrupted`, `pomodoro.relabeled`. `subject` is the session id, the payload carries `task {source, external_id, title_snapshot} | null`, `label` and durations. Final events also carry `focus_seconds` (exact focus without pauses), `credit` ("3/4") and `credit_value` (0.75). The partition key is the aggregate id.

## Tests

```powershell
go test ./...
```

- `internal/engine` — state machine: pause and resume, day blocks and long breaks, autostarts, interrupted sessions at startup, parked sessions (kept across a restart, switched and resumed, interrupted at the day change), day rollover, rebinding, settings validation, `next_planned_seconds`.
- `internal/plan` — periods of the day, fitting lengths to periods, invariants over a matrix of settings and rebuild moments, window share and even spreading, recount from facts, manual slot edits, "did not fit today", presets, a realistic weekday plan, starting a slot (parking, moving content, linking outside starts).
- `internal/handler` — httptest: the full REST contract and error codes.
- `internal/store` — SQLite constraints, including parked sessions next to one running session.
- `internal/relay` — CloudEvents envelope, publish order, Kafka being down.
- `internal/tasksclient` — task search and filters, source errors.

### UI tests

The Playwright suite in `uitest/` drives every timer feature in a real browser at desktop (1280) and phone (390) widths against `cmd/uitest-server` (controlled clock, fake tasks API). Build the frontend (`npm --prefix frontend ci && npm --prefix frontend run build`), then `cd uitest && npm ci && npx playwright test`. Details are in [uitest/README.md](uitest/README.md).

## License

MIT, see [LICENSE](LICENSE).
