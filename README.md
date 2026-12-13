# pomodoro — pomodoro timer of the activization ecosystem

Desktop app for Windows 10/11 built with Wails v2: one Go process with a React UI, an embedded REST/MCP API and events published to Kafka. The same engine, plan and frontend also run on Android. It is the main source of work facts for the motivation bot: pomodoros running means work is happening.

## Features

- Timer state machine `idle → focus → short_break / long_break`. The day structure comes from the plan: a block ends with a long break or at a period boundary, and `day_blocks` only sets the rhythm of long breaks (after every `day_blocks[0]` pomodoros inside a period). In `idle` the dial shows the length of the next planned session (`state.next_planned_seconds`) with "planned at HH:MM" under it; the break after a pomodoro is the break of its slot; "pomodoro X of Y (block N)", `day_total` and `day_blocks` in `state` are counted from the plan blocks.
- Pause and resume with accumulated `paused_total_seconds`.
- Early finish with partial credit: "Finish" (also in the overlay) ends the focus now and credits the share of the pomodoro by actual focus time without pauses, rounded to the nearest of 0, ¼, ⅓, ½, ⅔, ¾, 1. While a focus runs, the UI shows what would be credited right now. The share is stored in `sessions.credit_twelfths` (0, 3, 4, 6, 8, 9, 12), the exact focus time in `sessions.focus_seconds`. A zero share is recorded as an abandoned pomodoro and does not advance the plan, but the time is kept. "Stop" abandons without credit. The break starts by itself after a focus, also after "Finish" with a share (`auto_start_break`, on by default); during a break "New pomodoro" (also in the overlay) cancels the break and starts a pomodoro of the topic just finished, taking its slot from the plan when there is one. When the break was taken because the user left in the middle of a pomodoro, the button reads "To pomodoro" and continues that pomodoro instead (`state.resumes_focus`). Task progress (`POST /occurrences/{id}/progress`) receives the actual focus minutes, only after a focus.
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
- Plan advice: the main screen, the overlay card and the rest timer say what the plan expects right now (the first slot that is not done). When the running pomodoro already holds that topic, the line confirms it and names the next slot; during a break it names the topic after the break. The line stands out when the current work is off plan and refreshes every minute and with every timer change.
- Overlay: a small frameless, always-on-top, translucent window with a shrinking circular timer. When a focus starts, the main window collapses into the overlay automatically and the overlay is placed at the top center of the screen with the top 20% of the circle off-screen, or where the user last dragged it: the position is kept in `%APPDATA%\pomodoro\window.json` and survives restarts. Size, opacity and digits are adjustable on the fly, and a double click on the circle, Esc or F9 returns the main window. When a focus or a break ends, or the timer is stopped, only the overlay stays: the circle turns into an idle ring with the length of the next focus and a start button on hover, and the main window never pops up by itself. The grey, already spent part of a focus is painted in shades of blue by the useful activities of this pomodoro (useful work and remote desktop), one sector per activity sized by its share of the pomodoro, largest first from 12 o'clock; time on pause and non-useful time stay grey, and the current activity grows live between updates. Hovering the circle opens a card under it with the useful time of this pomodoro and of the whole day, each with activities ordered by volume and the time spent on them. Hover is taken from the real cursor position (polled every 200 ms while the overlay is shown, the card opens after 0.4 s over the circle), so stale WebView mouse events never open it, and it closes after two polls with the cursor outside, so a cursor resting on the edge does not flicker it. The overlay window keeps one fixed frame (the circle and room for the card below it) and only its window region changes: the card is revealed under the circle without moving or resizing the window, so the circle never shifts while WebView2 lays out the page, the rest of the frame lets clicks through to the windows below, and the overlay never takes focus.
- Activity tracking on the laptop (Settings → "Laptop activity", off by default). Every 2 seconds the tracker reads the foreground window, its process and the time since the last input; nothing is injected and no other window receives a message. A new window gets the rule verdict at once, and the agent is asked only after the window has stayed in front for 5 seconds; while the agent is still thinking, a window the rules cannot place keeps the current useful activity for up to 35 seconds instead of dropping to "unknown". Every window is judged on its own (two VS Code windows of different projects get separate verdicts), a verdict is reused when the window comes back, and the agent looks again when the content of the window has changed and two minutes have passed, or after ten minutes in any case, only while the user is active. Unread counters such as "(3)" or "(3 172)" anywhere in a title and spinner glyphs at its start are ignored, so a chat or an agent that keeps retitling its window stays the same window. The status line of the main screen and the hover card of the overlay show what the agent sees right now ("Now: …"). A vision agent (any OpenAI-compatible chat API, Vercel AI Gateway with `meta/muse-ember` by default) gets a 1024 px JPEG of the visible part of the foreground window plus the activity tree and answers whether the screen shows useful work, which tree node it belongs to, whether the user is reading or watching, the topic and subtopic of the content (`Sports medicine / Shoulder rehab`) and what exactly is going on (`Watching a useful YouTube video: <title>`). Without a key or after an API error, a rule classifier (app names and window titles) takes over, so tracking never stops, and the rules also fill the detail from the cleaned window title. Activity falls into three classes. Planned useful work has a node in the task tree and gets pomodoros. Useful work outside the plan (`unplanned`: mail, chats and Telegram channels, calls, popular science, any useful work without a close node) is neither rest nor lost time: it gets no pomodoro, no break and no rest nagging, only a pill with its time. Rest is the obvious rest only: entertainment video and shorts, games, social networks for fun, news, shopping. Every segment keeps its kind, subtype (category), tree activity, topic and detail, and each new segment is written to the app log with all of them.
- Auto-start (two separate switches): after 10 seconds of continuous useful activity a focus starts on the matching plan slot or tree node; after 10 seconds of rest a due break starts. One pomodoro counts all useful work: switching between useful activities (for example from an AI chat to remote desktop work) keeps the same countdown, and its time is split between the activities in the circle. The pomodoro is named after the activity that holds most of its time: another activity takes the name only once it is ahead by 20 seconds, and when a pomodoro completes in a plan slot of another topic, the slot takes the topic actually done, so progress goes to the right task and the rest of the plan is rebuilt. A focus paused by hand is never resumed by the tracker. Auto-start first continues the pomodoro interrupted by an inactivity break, then a pomodoro left parked today (one of the current activity if there is one), and only then starts a new one. A manual stop blocks auto-start for 15 minutes unless the activity changes. Starting, resuming and rest breaks need real input within the last 2 minutes: an agent working on screen never starts a pomodoro while nobody touches the laptop, so the overlay never pops up and takes the focus in an empty room. When an activity fits no node, it stays outside the plan under a short name of its kind ("Mail", "Chat", "Call", "Popular science") and nothing is added to the task tree. A node chosen by the agent must fit the category of its verdict (AI work never lands on the typing-practice node); otherwise the node of that category is used.
- Rest timer: for rest and for useful work outside the plan, and only while no planned work is going on, a small pill at the top center (or at the place of the dragged circle) shows the name of the activity and how long it lasts: grey rest names (news, games, video, social, shopping) for rest, the activity name in primary blue for unplanned work, with its detail in the tooltip. After 10 seconds either of them pauses a running planned pomodoro, backdated to its start, and planned work resumes it; only rest can start a due break. The pill uses the ecosystem palette, never takes focus and stays above all windows. Useful activities always get the standard pomodoro circle. System utilities (Explorer, Settings, Task Manager, power and hardware tools) continue the current activity instead of counting as rest.
- Calls: a call is presence, not inactivity. A background thread polls the WASAPI audio sessions of every active render and capture endpoint every 40 ms (COM through raw vtables, no cgo). An open microphone of any other process (a headset or a built-in one; audio routers like Voicemeeter are ignored) is a call, held for 15 seconds after it closes. Sound of a call app (Windows App / Remote Desktop, Teams and its VDI media host `MsTeamsVdi`, Zoom, Telegram, Discord, Slack and others) is a call only when it sounds like speech: over the last 6 seconds at least three pauses of 200 ms or more between sounds, 10–85% quiet frames below a fifth of the 90th percentile level and at least 20% loud ones; music keeps a steady level and never passes. Speech holds the call for 90 seconds of silence. During a call the idle limit never fires; after it, the break is backdated to the last moment of the call. With remote desktop in front the call stays remote work with the subtype `call` ("Call on the remote desktop"); with the call app itself in front (or a browser tab titled Meet, Zoom, Teams, Telemost, Jitsi) it is unplanned work named "Call" unless a tree node matches; any other window keeps its own verdict. Call start and end go to the app log.
- Inactivity breaks: 30 seconds without keyboard or mouse input start a break, backdated to the last input, whatever is on screen: interactive work, reading, an AI agent printing, remote desktop. The only longer limit is a video that is actually playing (the agent sees a video and the screen keeps changing, never on remote desktop): 10 minutes. The running pomodoro waits, paused at the last input, and loses nothing. Input during the break, after 6 seconds of useful activity, pauses the break and continues the same pomodoro; the next absence continues the same break where it stopped instead of starting another one. When the pomodoro completes, the break begun inside it goes on with what is left of it, and a break left over from an earlier pomodoro is closed. A break that runs out while the user is still away ends as usual, and the interrupted pomodoro continues when the user comes back (at once with `auto_start_focus`). With `auto_break` off the pomodoro is only paused. A break that begins while useful work is still going on (the work started before the break did and never stopped) never happened: the tracker undoes it within its first two minutes, the break session is deleted (a sync tombstone removes it on the server too), and the next or continued pomodoro is credited from the moment the break began, so those seconds count as work. Output of an AI agent or a playing video never counts as input, and neither does a window that takes the focus by itself (an app launched by an agent, a remote session that drops). Screen changes are measured on a 128×72 grey thumbnail of the foreground window every 6 seconds (a change of 0.3% of it counts, a blinking caret does not), and a window switch is never a change. A moment without a foreground window (a window switch) is not inactivity; a locked screen or another secure desktop is, after 10 seconds. Idle time is logged as "inactive screen" together with the pomodoro it interrupted.
- Remote desktop: when Windows App / Remote Desktop (msrdc, mstsc) is in front, the time counts as remote work bound to the plan slot named by `POMO_ACTIVITY_REMOTE_WORK`, and the pomodoro circle stays visible above the remote desktop window. The tracker never captures remote, streaming or control windows (Moonlight, RustDesk, AnyDesk, TeamViewer, Hyper-V), only reads their title. Input that goes into the remote session is still seen by Windows; the periodic keep-alive input the RDP client generates by itself is learned from its period and ignored.
- Activity report: per-day totals of planned useful, unplanned useful, remote, rest and inactive time, top activities, topics and apps, inactive intervals and the pomodoros they paused, and the browser history of the day; shown on the main screen and available through REST and MCP.
- Browser history of the Google account (Settings → "collect browser history (Google account, YouTube)", on by default, a local switch like the other activity switches). Chrome and Edge keep the visits of every profile (`Default`, `Profile N`) in its `History` database, and Chrome sync brings in the visits of the phone and other computers there, marked with the `originator_cache_guid` of the device they came from. At startup and every 5 minutes the app copies `History` (with `History-journal` / `History-wal`) to a temporary folder, so the database Chrome holds open is never touched, opens the copy with `ncruces/go-sqlite3` and reads new rows of `visits JOIN urls` by a cursor per computer, browser and profile on `visit_time` and `visits.id` (the id catches visits that sync in late with an older time); the first run takes the last 14 days. A profile whose files did not change is skipped, but reread every 30 minutes anyway. Only http(s) pages are kept: no `chrome://`, `edge://`, `about:`, `file://`, extension pages or subframes. Visits go to `browser_visits` with the collecting computer (`device_id`, the hostname), browser, profile, UTC time, URL, title, domain, duration, transition and `origin` `local | synced` with the GUID of the source device (device names are not resolved). The key `(visited_at, url_hash)` keeps one row for a synced visit even when several computers see it. With the switch off nothing is read.
- Background startup: the window opens at once even when the database is not reachable yet (for example before the SSH tunnel is up) and keeps connecting with a backoff from 2 to 15 seconds.
- Tracking without the database: activity segments never depend on the connection. A segment the database does not take goes to `%APPDATA%\pomodoro\activity-spool.json`, and a background worker delivers the file every 15 seconds in order, the latest version of each segment; reports show waiting segments together with stored ones, and only a segment that a reachable database refuses twice is dropped, with an error in the log. While the app starts without a database, a standby tracker already writes segments there with the last known tracking switch and task tree (`activity-memory.json`); it only watches and starts no pomodoros or breaks. An unreachable task service does not empty the tree either.
- Running in the background, in one of three modes kept in `%APPDATA%\pomodoro\lifecycle.json` on desktop and in the app preferences on Android. By default the app restores itself: the close button only hides the window, the timer, the overlay and the tracking go on, and starting the app again shows the same window (one instance per HTTP port). With "Do not restore pomodoros" switched on (Settings → App), closing asks for confirmation; after it the running pomodoro is stopped and no pomodoro, overlay or rest timer appears until the app is opened again, while the activity tracking (the sync on Android) goes on. "Turn off completely", or `pomodoro.exe --exit`, ends the process. `pomodoro.exe --keep-alive`, meant for a scheduled task, starts the app hidden and without taking the focus when it is not running, does nothing when it is, and respects a full exit until the user opens the app again; `--login` is the startup entry and respects it too.
- Phone and laptop side by side: every session belongs to the device that started it (`sessions.device`, empty for the laptop), each device runs and closes only its own sessions, and `state.elsewhere` shows what runs on the other one.
- Window safety: every move and resize of the window goes through one worker as an asynchronous Win32 call (`SWP_ASYNCWINDOWPOS`, `ShowWindowAsync`), so no goroutine waits for the UI thread while it holds the app lock. The geometry of the main window is taken from its normal placement and checked: it never comes back with the size of a taskbar icon or of the overlay, and it returns without taking the focus. The main window reopens where the user left it, also after a restart; a saved place that is no longer on any monitor falls back to the center. After a watchdog restart the app hands the focus back to the window the user was working in if Windows gives it to the new process.
- Diagnostics and self-healing: a JSON log in `logs/pomodoro-YYYYMMDD.log` next to the executable (14 days kept) with state changes, window mode changes, WebView2 process failures and frontend errors; fatal Go crashes go to `logs/crash.log`. A watchdog asks the UI thread every 3 seconds (`SendMessageTimeout`): after 15 seconds without an answer it writes all goroutine stacks and a minidump of the process (`logs/hang-*`, written by a helper copy of the executable), after 60 seconds it starts a fresh copy of the app and exits. The new copy waits for the old process and its port and returns to the overlay when a focus is running. The page answers a ping every 15 seconds: after 75 seconds of silence it is reloaded, after another 75 seconds the app restarts. A render error in the frontend reloads the page (at most three times in ten minutes); at most three restarts in a row within an hour.
- End sound: a built-in chime (go:embed) or a custom file (wav, mp3, ogg), played by the frontend through HTML Audio.
- Persistence: PostgreSQL 16 (GORM and golang-migrate), outbox to Kafka `pomodoro.events` (CloudEvents 1.0, focus events only). Kafka being down does not affect work: events wait in the outbox.

## Structure

```
pomodoro/
├── main.go               Wails entry point, sound asset handler
├── app.go                App: frontend bindings, background core startup, overlay
├── plan.go               day plan and preset bindings
├── activity.go           activity tracker wiring and the rest timer window
├── lifecycle.go          modes of the app: self-restore, data only, full exit
├── overlay_layout.go     fixed overlay frame, circle and card rectangles, hover zone
├── overlay_windows.go    asynchronous Win32 placement and window region of the overlay, rest timer and main window
├── window_geom.go        size checks of the main window
├── windowprefs.go        saved overlay and main window positions, focus guard after a restart
├── health.go             window worker, UI and page watchdog, hang snapshots, restart
├── hangwatch.go          watchdog decisions, restart limit, launch arguments
├── hangwatch_windows.go  relaunch, waiting for the old process, minidump helper
├── wails.json            Wails CLI config and version info
├── docker-compose.yml    PostgreSQL 16 on port 5434
├── frontend/             React 18, TypeScript, Vite, Tailwind
│   └── src/
│       ├── App.tsx       main screen, main and overlay modes
│       ├── api.ts        Wails bindings or REST adapter
│       ├── health.ts     ping answers and error reports to the core
│       ├── ErrorBoundary.tsx  render errors: report and limited reload
│       ├── useful.ts     useful time by activity and the painted sectors of the overlay
│       └── components/   TimerRing, TimerPie, DayProgress, BindingPicker,
│                         PlanToday, SessionsToday, SettingsView, Overlay,
│                         RestTimer, ActivityToday
├── e2e/                  real-display bench: desk agent, fake windows, suite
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
    ├── activity/         foreground sampler, call detection (WASAPI), vision agent, rule classifier, idle limits, tracker, report
    ├── browserhistory/   browser visits: normalization, YouTube, the browser section of the report, storage
    │   └── chromium/     Chrome and Edge profiles, History snapshots, incremental reading, collector
    ├── handler/          Gin REST /api/v1, MCP /mcp, sync endpoints
    ├── relay/            outbox relay to Kafka (sarama)
    ├── syncer/           two-way sync of the phone and the PC
    ├── tasksclient/      client of the external task source
    ├── store/            repository interfaces, GORM implementation, memstore for tests
    ├── models/           sessions, settings, plan_slots, presets, preset_schedule, events_outbox, browser_visits
    ├── migrate/          golang-migrate, embedded SQL migrations for PostgreSQL and SQLite
    ├── sqlitemigrate/    migration runner for SQLite
    ├── sound/            built-in chime ding.wav
    └── logger/           zap, daily log files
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
| POMO_LOG_DIR | `logs` next to the executable | daily JSON logs, `crash.log` and hang snapshots |
| POMO_AGENT_URL | https://ai-gateway.vercel.sh/v1 | OpenAI-compatible chat API of the activity agent (Vercel AI Gateway, OpenRouter or another compatible gateway) |
| POMO_AGENT_KEY | `OPENROUTER_API_KEY` | API key; empty means the rule classifier only |
| POMO_AGENT_MODEL | meta/muse-ember | vision model, in the id format of the gateway |
| POMO_AGENT_MAX_CALLS | 1000 | agent calls per day (at most one per 3 s, only for a window that stayed for 5 s; a window is asked again after 2 min if its content changed, after 10 min otherwise) |
| POMO_AGENT_SCREENSHOTS | true | send a screenshot of the foreground window; `false` sends only app and title |
| POMO_ACTIVITY_REMOTE_WORK | Работа | plan slot, tree node or label for remote desktop time |
| POMO_BROWSER_HISTORY_INTERVAL_SECONDS | 300 | how often Chrome and Edge history is read |
| POMO_BROWSER_HISTORY_BACKFILL_DAYS | 14 | how far back the first read of a profile goes |

User settings of the timer (lengths, day blocks, autostarts, sound, overlay, plan layout, `activity {track, auto_focus, auto_break, browser_history}`; `browser_history` is true when missing) live in the `settings` table and are edited in the UI and through MCP. Plan layout: `day_start_minutes` / `day_end_minutes` (360 / 1200 by default), `window_share_percent` (67) and `day_blocks` (rhythm of long breaks).

Migrations run at desktop startup. The latest are PostgreSQL `0014_session_device` and SQLite `0009_session_device`: `sessions.device` and one running session per device instead of one in the whole database. Before them PostgreSQL `0013_activity_details` and SQLite `0008_activity_details`: `activity_segments` gets `topic` and `detail` and the kind `unplanned` (SQLite rebuilds the table to change its check). Before them PostgreSQL `0012_browser_visits` and SQLite `0007_browser_visits`: the `browser_visits` table (primary key `(visited_at, url_hash)`, `device_id`, `browser`, `profile`, `url`, `title`, `domain`, `duration_seconds`, `transition`, `origin`, `origin_device`) and `browser_history_cursors` (last `visit_time` and `visits.id` read per computer, browser and profile). Before them PostgreSQL `0011_activity` and SQLite `0006_activity` added `settings.activity` and the `activity_segments` table (kind `useful | rest | idle | remote | unknown`, category, activity, app, title, detector, `session_id` of the focus that was running or that the segment paused, `paused_session`). Segments older than 180 days are pruned.

## Android

The same engine, plan and frontend on a phone, without duplication.

- `mobile/` — gomobile package: engine, plan and REST/RPC on SQLite (`ncruces/go-sqlite3`, no raw syscalls, otherwise Android seccomp kills the process) on `127.0.0.1:18082`, serving the built frontend. It syncs with the server every minute and right after each change; a device connected for the first time reads the server before it sends its own rows, so it never replaces the settings there.
- `android/` — Kotlin wrapper: WebView, foreground timer service, settings. The service is brought back by an exact alarm every 10 minutes, a periodic system job every 15 minutes, a boot and update receiver and a wake-up right after the app is swiped away. Settings → App lists the permissions the background work depends on, with a button that opens the right system page for each.
- `frontend/src/api.ts` talks to Wails bindings and events on desktop and to `/api/v1/rpc` with state polling on the phone and in a browser.

Build: `deploy\build-android.ps1` (frontend → `mobile/webdist` → `gomobile bind` → gradle APK). The address and the token of the sync server are taken from `android/sync.properties` (`url=`, `token=`, not in git) and can be changed in the app.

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
- `GET /api/v1/activity/report?date=YYYY-MM-DD&tz=Area/City` — activity report of a day (today by default): totals, activities, apps, inactive intervals, pomodoros paused by inactivity, segments, `timeline` and `browser`. `timeline` places the laptop activity on the clock: one entry per activity segment of the day, clipped to the day, sorted by start, neighbours of the same activity and kind less than 60 s apart merged into one: `[{"start","end","kind":"useful|unplanned|remote|rest|inactive_screen|unknown","category","activity","topics","details","app","title","session_id"}]` (RFC3339 in the day zone; kinds and activity names as in the totals and the activity list; neighbours merge only with the same subtype `category`; `topics` and `details` list up to six distinct topics and details of the merged pieces in order, omitted when empty; app, title and pomodoro of the longest merged piece, empty when unknown). Totals carry `unplanned_seconds`, and `topics` sums seconds by kind, category and topic. The day runs from midnight to midnight in `tz` (an IANA zone, 400 `invalid_tz` otherwise), in the local zone of the process without it. `source=laptop` leaves out the segments other services sent (400 `invalid_source` for any other value), for a caller that counts them itself. `browser` holds the visits of all computers and synced devices of that day: `{"visits":[{"time","url","title","domain","origin":"local|synced","origin_device","duration_seconds","browser","device_id"}],"youtube":[{"time","title","url","origin","origin_device"}],"by_domain":[{"domain","visits","seconds"}]}`. Times are RFC3339 in the day zone; `youtube` lists `youtube.com/watch`, `/shorts/`, `m.youtube.com` and `youtu.be` videos with " - YouTube" and unread counters cut from titles, a repeat of the same video within 10 minutes counted once; `by_domain` is ordered by seconds.
- `GET /api/v1/activity/status` — what the tracker sees now and the agent state: `{"tracking","kind","activity","category","app","title","summary","topic","detail","call","detector","since","rest_since","idle_seconds","idle_limit_seconds","agent"}`; `rest_since` is when the current rest or unplanned stretch began, `call` is the app of the call going on, empty without one.
- `GET /api/v1/activity/sessions/{id}` (RPC: `GET /api/v1/rpc/session-activity?id=`) — useful time of one pomodoro by activity: only segments recorded while that focus was running, pauses excluded.
- `POST /api/v1/rpc/start-slot` — `{idx}`: start or resume the pomodoro of a plan slot, parking the running focus; returns the state snapshot.
- `POST /api/v1/rpc/skip-break` — cancel the running break and continue the pomodoro it interrupted, or start a pomodoro of the topic just finished (its plan slot when there is one); 409 `no_break` without a break.
- `GET /api/v1/rpc/plan-advice` — what the plan expects now: `{idx, title, start_minutes, matches, next}`, `null` when nothing is left in the plan. The other `/api/v1/rpc/*` calls serve the frontend in browser and Android mode.

Errors: `{"error":{"code":"...","message":"..."}}` with codes `session_active`, `no_active_session`, `already_paused`, `not_paused`, `not_active`, `not_found`, `invalid_input`, `invalid_json`, `not_focus`, `slot_not_found`, `slot_done`.

`cmd/sync-server` (port `POMO_SYNC_PORT`, 8086 by default) serves the same `GET /api/v1/activity/report?date&tz` and `GET /api/v1/activity/status` read-only from the shared PostgreSQL behind the sync token (`Authorization: Bearer <POMO_SYNC_TOKEN>`), so a day can be read while the laptop is off. Its status is derived from the stored segments: the latest one counts as live when it was written within the last 3 minutes, `rest_since` is the start of the run of rest segments ending at most 2 minutes apart, and a silent laptop gives `{"tracking":false}`. Its container has no zone of its own, so pass `tz`.

`PUT /api/v1/activity/offline` on the sync-server takes time spent away from the laptop from another service, such as a workout from the band and the road to the gym sent by the bot: `{"source","from","to","segments":[{"started_at","ended_at","kind","category","activity","topic","detail","app","title","task_external_id"}]}`. It replaces every segment of that `source` starting inside `[from, to)` (at most 48 hours, at most 200 segments, kinds `useful`, `unplanned` or `rest`, `laptop` is not a valid source), so a provisional segment can be corrected by sending the window again. In every report such a segment takes the place of the inactive screen it overlaps, while real laptop activity keeps priority over it; the live status ignores it, and it is not counted as an app.

The API is meant for one local user: no authentication and open CORS (`*`), so MCP clients and local tools work without setup. Any website in the browser can call `localhost:8082`, so do not expose the port.

## MCP (localhost:8082/mcp, streamable HTTP)

Tools: `get_active_session`, `start_focus`, `stop_session`, `get_today_stats`, `get_day_plan`, `set_plan_slot` (task or label of a slot and its own `focus_minutes` / `break_minutes`, -1 returns the plan value), `refresh_day_plan`, `update_plan_settings` (`day_start_minutes`, `day_end_minutes`, `window_share_percent`, `day_blocks`; an empty call returns the current values, the plan rebuilds after a change), `get_activity_report` (`date?`; the day report and the current tracker status).

## Events (Kafka `pomodoro.events`, CloudEvents 1.0)

Focus sessions only: `pomodoro.started`, `pomodoro.completed`, `pomodoro.abandoned`, `pomodoro.interrupted`, `pomodoro.relabeled`. `subject` is the session id, the payload carries `task {source, external_id, title_snapshot} | null`, `label` and durations. Final events also carry `focus_seconds` (exact focus without pauses), `credit` ("3/4") and `credit_value` (0.75). The partition key is the aggregate id.

## Tests

```powershell
go test ./...
```

- `internal/activity` — the day timeline (clipping to the day in its zone, merging neighbours under 60 s, kinds and names as in the totals, its JSON); tracker scenarios with fake sampler, agent and engine control (auto-start within 10 seconds, one pomodoro across useful activities, its name taken by the dominant activity, an agent node that must fit its category, a break after 30 seconds without input backdated to the last input, work during the break continuing the same pomodoro and the next absence continuing the same break, only a playing video keeping the longer limit, a pause instead of a break with auto breaks off, a pomodoro resumed while nobody is there going on a break, rest pause and break, unplanned work with its pill and pause and without a pomodoro, a break or a new node, messengers outside rest, calls on remote desktop and in a call app as presence with the break backdated to the end of the call, remote desktop, manual stop respected, titles with counters and spinners kept as one window, segments tied to the running pomodoro without its pauses, a moment without a foreground window and a locked screen, focus taken without input, every window asked separately and again when its content changes, the current work kept while the agent thinks, agent output without input treated as absence), input filter against RDP keep-alive, idle limits, rule classifier with mail and messengers, details from cleaned titles, planned only with a node, agent protocol with topic and detail, backoff and a second question with a larger budget after an answer cut short, the segment spool (an outage, a restart, a refused segment, a corrupt file), the standby tracker and the remembered task tree, speech told from music, silence, hiss and a ringtone, an open microphone as a call (own, idle and router sessions ignored), speech of a browser tab not a call, call presence, segments with topic, detail and the unplanned kind on SQLite, the day report with unplanned totals and topics, the timeline with subtypes, topics and details.
- `internal/browserhistory` — YouTube links and titles, the web-only filter, domains, the browser section and its exact JSON shape, one row for a synced visit stored by two computers, cursors on SQLite; `chromium/` — WebKit time conversion, transitions, incremental reading of a fixture `History` (a late synced visit with an older time, a cleared history, the schema without `originator_cache_guid`), Chrome and Edge profiles, the collector skipping unchanged files and reading nothing while switched off.
- `internal/engine` — state machine: pause and resume, backdated pause, day blocks and long breaks, autostarts (a break also after an early finish with a share), interrupted sessions at startup, parked sessions (kept across a restart, switched and resumed, interrupted at the day change), inactivity breaks (started at the last input, the pomodoro parked and continued, the same break continued on the next absence, kept after the pomodoro of its cycle and closed after a later one, the interrupted pomodoro continued after a break that ran out, a waiting break dropped, a fresh break undone with its time credited to the next or the resumed pomodoro, an old or paused break kept), day rollover, rebinding, settings validation, `next_planned_seconds`.
- `internal/plan` — periods of the day, fitting lengths to periods, invariants over a matrix of settings and rebuild moments, window share and even spreading, recount from facts, manual slot edits, "did not fit today", presets, a realistic weekday plan, starting a slot (parking, moving content, linking outside starts), skipping a break into the topic just finished or back into the pomodoro it interrupted, plan advice, a done slot taking the topic actually worked on.
- `internal/handler` — httptest: the full REST contract and error codes, including activity of a pomodoro.
- `internal/syncer`, `mobile` — the first contact of a fresh phone, sessions of two devices side by side, a pomodoro that survives a killed process, a single sync without the app running.
- `internal/store` — SQLite constraints, including parked sessions next to one running session.
- `internal/relay` — CloudEvents envelope, publish order, Kafka being down.
- `internal/tasksclient` — task search and filters, source errors.
- `internal/logger` — daily log files: one file per day, the newest kept, JSON lines.
- root package — the fixed overlay frame, the circle and card regions and the hover zone, choice of a parked pomodoro before a new one, the main window never restored to an icon or overlay size, watchdog decisions (a stalled window reported once and restarted after a minute, a silent page reloaded and then restarted), the restart limit and the relaunch arguments.

### Real-display tests

`e2e/` drives the real desktop build on a spare Windows machine, on a desktop of its own, so nothing of the person at the machine is touched:

- `e2e/deskagent` — a local agent that runs as SYSTEM in the console session, switches to its own desktop and serves real input (mouse moves, clicks, drags, keys), window lists with z-order and topmost flags, screen captures, synchronous frame and window-rect sampling (`/observe`, about 60 frames per second), process start under the user token and thread suspension for hang tests. Every request needs the token from `<root>\agent.token`.
- `e2e/fakewin` — a plain Win32 window with a chosen title, class, size, topmost flag, animation and retitling; copies named `code.exe`, `chrome.exe`, `mstsc.exe`, `steam.exe`, `explorer.exe`, `telegram.exe`, `outlook.exe`, `notepad.exe` stand in for real apps in activity tests.
- `e2e/realdisplay` — the suite: about 60 business cases (timer, overlay and hover stability, activity tracking with auto-start and inactivity breaks, rest timer, a closed window, full exit and keep-alive, tracking without the database, plan, sessions, settings, restore after a crash, watchdog). Each case starts the app with its own SQLite file, a fake tasks service and an unreachable agent URL, acts through real input and checks both the state (REST, and the page through the Chrome DevTools protocol) and the screen (window rects, topmost, foreground, pixels of the circle and the card at 125% scale).

The app under test is built with a `go-webview2` copy that appends `POMO_TEST_WEBVIEW_ARGS` to the WebView2 browser arguments (`go mod edit -replace github.com/wailsapp/go-webview2=../go-webview2`, then `wails build -s -o pomodoro-real.exe`), so the suite can open the DevTools port. Layout of the bench root (`C:\Users\<user>\pomotest\real` by default): `app\pomodoro-real.exe`, `bin\deskagent.exe`, `bin\realdisplay.exe`, `bin\fake\*.exe`.

```powershell
go build -o bin\deskagent.exe ./e2e/deskagent
go build -ldflags "-H windowsgui" -o bin\fakewin.exe ./e2e/fakewin
go build -o bin\realdisplay.exe ./e2e/realdisplay
bin\realdisplay.exe -list
bin\realdisplay.exe -passes 3 -out nightly
bin\realdisplay.exe -only '^hover\.' -out hover
```

The agent is started as SYSTEM (for example from a one-shot scheduled task) with `-own-desktop pomotest -token <token> -root <root>`; `POST /quit` returns the console to the Winlogon desktop. Results go to `<root>\out\<name>\results.json` with a status, failures, notes and metrics per case and pass; failed cases keep screenshots, the app log and, for hover cases, the sampled frames.

### UI tests

The Playwright suite in `uitest/` drives every timer feature in a real browser at desktop (1280) and phone (390) widths against `cmd/uitest-server` (controlled clock, fake tasks API). Build the frontend (`npm --prefix frontend ci && npm --prefix frontend run build`), then `cd uitest && npm ci && npx playwright test`. Details are in [uitest/README.md](uitest/README.md).

## License

MIT, see [LICENSE](LICENSE).
