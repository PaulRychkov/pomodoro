# UI e2e tests (Playwright)

Browser tests of the timer and the day plan. They run against the real backend: the test server `cmd/uitest-server` brings up SQLite, engine, plan, handler and the built frontend. It repeats the wiring of `mobile.Start`, with a controlled clock and a fake task planner on the same port.

## Running

```bash
# 1. build the frontend (once and after every change in frontend/src)
npm --prefix frontend ci
npm --prefix frontend run build

# 2. install Playwright (no browser download: Chromium comes from PLAYWRIGHT_BROWSERS_PATH)
cd uitest
npm ci

# 3. run
npx playwright test                      # both projects: desktop 1280x900 and mobile 390x844
npx playwright test --project=desktop
npx playwright test tests/timer.spec.ts -g "пауза"
npx playwright test --ui                 # interactive mode
```

Playwright starts `go run ../cmd/uitest-server -web ../frontend/dist` itself and waits for `/__test/clock` (the first Go build takes up to a couple of minutes). A server that is already running is reused outside CI.

Environment variables:

- `UITEST_PORT` — server port, 18090 by default, so two runs do not share one server.
- `UITEST_WEB` — directory of the built frontend, `../frontend/dist` by default.
- `UITEST_CHROMIUM` — path to a specific Chromium binary.

`@playwright/test` is pinned to 1.56.1, which matches Chromium revision 1194 in `/opt/pw-browsers`. After a version change check `node_modules/playwright-core/browsers.json`: the revision must match the installed one (`ls /opt/pw-browsers`), otherwise set `UITEST_CHROMIUM`. `playwright install` is not needed.

Tests run in one worker because the server has one shared state. Every test starts with `reset()`.

## Test server

`go run ./cmd/uitest-server [-addr 127.0.0.1:18090] [-web frontend/dist] [-tz Asia/Qyzylorda] [-data DIR]`

SQLite files live in `$TMPDIR/uitest-server-<port>` by default; the directory is cleaned at start and removed on a normal shutdown.

`-tz` sets `time.Local`, so the day plan does not depend on the time zone of the machine (the browser in `playwright.config.ts` uses the same zone).

### Clock

The fake clock is real time plus an offset: timers tick by themselves and a test can jump forward. The engine and `plan.Service.Now` share it. The browser lives in real time: the dial counts down locally and picks up the server offset at the next state poll, once a second.

Limitation: `rpc/sessions-today` and `GET /sessions` take day bounds from `time.Now()`, not from the engine clock. So the date of the fake clock must match the real date: `now: "05:50"` (time only) always means today and is safe. The "Today's pomodoros" list does not survive a jump over midnight.

### Control API (`/__test/*`)

- `POST /__test/reset` — body `{"now", "tasks", "settings"}`, all optional; answers `{now, offset_ms, state}`.
- `POST /__test/clock` — `{"now": "..."}` or `{"advance_seconds": N}`; runs `engine.Tick` right after the jump and answers like reset.
- `GET /__test/clock` — `{now, offset_ms}`.
- `GET /__test/tasks-log` — planner calls `[{at, kind: progress|complete, occurrence_id, task_id, date, minutes}]`.
- `DELETE /__test/tasks-log` — clear the log.
- `GET` and `PUT /__test/tasks` — read or replace the fixture (the log and completed occurrences are kept).
- `POST /__test/take-break` — `{"idle_seconds": N}`; what the tracker does after an absence: a break starting N seconds ago, the running pomodoro parked at that moment. Answers the state.
- `POST /__test/activity-segments` — insert activity segments (JSON array of `models.ActivitySegment`; `id` and `source` are filled in when missing). The tracker itself does not run in the test server, so the activity report is fed through this endpoint.

`reset` recreates everything: a new temporary database (the same migrations as `mobile.go`), new engine, plan and handler. The active handler is swapped atomically and the old stack is shut down. Without `tasks` the fixture is a realistic weekday.

- `now` — RFC3339, `2026-10-05T05:50:00` (in the server zone) or `05:50` (that time today). `helpers.reset` uses `05:50` by default and turns `auto_start_break` off unless the test sets it, so scenarios drive breaks by hand; the product default is on.
- `tasks` — `{"tasks": [...], "topics": [...]}` or just an array of tasks; a missing part stays default, `{"tasks": []}` is a day without tasks (handy for pure timer tests, `NO_TASKS`).
- `settings` — partial JSON over `models.DefaultSettings()` (`overlay` is merged by field): `{"focus_duration_seconds": 600, "auto_start_break": true, "day_blocks": [1, 2]}`.

Default fixture: events without pomodoros (`requires_pomodoro=false`) at 400 min for 20, 420 for 40, 460 for 20 and 840 for 60; the window "Работа" at 600 for 540 (`requires_pomodoro=true`, priority 3); flexible tasks of 120 (p3), 75, 60 and 40 minutes (p2); three topics.

### Fake task planner (`/__tasks/api/v1/...`)

The API that `tasksclient` reads: `GET /topics`, `GET /tasks`, `GET /occurrences?from&to&status` (every task has one occurrence per day of the range, with the nested `task`), `POST /occurrences/{id}/progress` (`{"minutes": N}`) and `POST /occurrences/{id}/complete`. An occurrence id is `occ_<yyyy-mm-dd>_<task id>`. A completed occurrence disappears from `status=pending`.

Every stack gets its own URL `http://<addr>/__tasks/g<N>` (N grows with every `reset`): a late call from a goroutine of the previous test gets 410 and does not reach the log of the next one. The path without `g<N>` (`/__tasks/api/v1/...`) always serves the current state; tests and `curl` use it.

## Selectors

The only way is `data-testid` (see `PomodoroPage` in `tests/helpers.ts`). Buttons of plan slots (`slot-control`) carry their own labels so they never collide with the main buttons.

Layout depends on the width: below 700 px the app is the phone one (bottom bar Таймер | План | Журнал, one screen at a time, settings and the slot editor as full-screen pages), from 700 px it is two columns (timer on the left, tabs План | Журнал on the right). The helpers `showTimer`, `showPlan`, `showJournal`, `openSlot`, `closeSlot`, `commitMinutes` in `tests/helpers.ts` hide the difference, so a spec never branches on the project. Every screen stays in the DOM and only the active one is visible, so reading attributes (`readPlan`, `data-elapsed`, `data-state`) needs no navigation, while clicks and visibility checks do.

Slot durations are edited in the slot editor (`openSlot`); a number commits on Enter, on blur or 500 ms after the last key, so specs press Enter through `commitMinutes` before reloading.

In browser mode there are no push events: the UI learns about state changes by polling `/api/v1/rpc/state` once a second. After an action wait with `expect(...)` instead of reading at once.

## Files

- `tests/helpers.ts` — `reset`, `setClock`, `advance`, `getClock`, `tasksLog`, `putTasks`, `getState`, `getSettings`, `PomodoroPage` and the navigation helpers.
- `tests/timer.spec.ts` — focus, pause, early finish with partial credit, stop, finishing by the clock, breaks, autostart (a break after an early finish, "New pomodoro" skipping it into the same topic, "To pomodoro" continuing the pomodoro interrupted by an inactivity break), today's sessions, settings.
- `tests/harness.spec.ts` — checks of the server itself: clock, reset, fake planner.
- `tests/plan.spec.ts` and `tests/plan-helpers.ts` — day plan: periods and their bounds, window share and alternation, the idle dial from the plan, being late and the recount, a running pomodoro and pause, finishing, the end of the day and "did not fit today", slot edits (task, label, lengths, picker), refresh, the settings grid.
- `tests/switch.spec.ts` — starting another pomodoro from the plan: the running one is parked with its elapsed time, the chosen one runs, never-started slots show no time, a parked pomodoro resumes from its slot and from the main button.
- `tests/settings.spec.ts` — day bounds and their validation, window share 0 and 100, lengths and blocks, autostart, weekday presets, end sound.
- `tests/navigation.spec.ts` — phone bottom bar, the Журнал switch, the system back (`app-back`) closing layers in order, settings as a full-screen page, the two-column desktop layout, settings anchors, every settings group reachable, empty states.
- `tests/layout.spec.ts` — long messy Russian names, 200 tasks, widths 360 and 412 and a 720 px window, text scale x1.3: nothing leaves the screen, touch targets on the phone are at least 44 px, desktop 980x700 shows the buttons, the day dots and the plan without scrolling.
- `tests/ux.spec.ts` — the look and behaviour of the redesigned screens: the empty ring in idle (`ring-arc` appears with a running pomodoro), the break button leading after a finished pomodoro, the paused label inside the ring, the day as one row of block segments, the plan advice kept only for screen readers when it repeats the title, the error toast without a service prefix that does not shift the layout, the one-line plan summary with `plan-progress`, the plan opening on the current slot, the sessions summary line, the share bar `activity-share`.
- `tests/sessions.spec.ts` — today's sessions: rebinding to a label and to a task, partial credit, an abandoned pomodoro.
- `tests/activity.spec.ts` — activity tracking settings (turning tracking off clears both auto-starts), the day report card with useful, remote, rest and inactive time and the pomodoro paused by inactivity, the spent part of the overlay circle painted by the activities of the running pomodoro (sectors proportional to time, other pomodoros and rest left out) and the card shown on the hover event with this pomodoro and the whole day ordered by volume, the "Сейчас" line with what the agent sees once a status event arrives and the plan advice under it, the main screen telling what the plan expects now, the window asked to grow and shrink back, with the Wails bridge emulated, no card without tracking or data.
