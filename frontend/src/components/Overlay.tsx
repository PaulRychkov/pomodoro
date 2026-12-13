import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { CheckCheck, Pause, Play, SkipForward, Square } from "lucide-react";
import { api, onActivityStatus, onOverlayHover } from "../api";
import TimerPie from "./TimerPie";
import { spent, usefulParts, withLive, type UsefulBreakdown } from "../useful";
import { adviceKey, adviceLine, usePlanAdvice } from "../advice";
import type { ActivityReport, ActivityStatus, SessionActivity, Settings, State } from "../types";

interface OverlayProps {
  state: State;
  remaining: number;
  settings: Settings;
  onStart: () => void;
}

const SESSION_EVERY_MS = 15000;
const TODAY_EVERY_MS = 60000;
const TODAY_PARTS = 5;
const PANEL_GAP = 6;

function fmt(seconds: number): string {
  const m = Math.floor(seconds / 60);
  const s = seconds % 60;
  return `${m}:${String(s).padStart(2, "0")}`;
}

interface Fetched<T> {
  data: T;
  at: number;
}

function useActivityFeed(sessionId: string | null, open: boolean) {
  const [status, setStatus] = useState<ActivityStatus | null>(null);
  const [today, setToday] = useState<Fetched<ActivityReport> | null>(null);
  const [session, setSession] = useState<Fetched<SessionActivity> | null>(null);

  useEffect(() => {
    let alive = true;
    api
      .getActivityStatus()
      .then((s) => alive && setStatus(s))
      .catch(() => undefined);
    const off = onActivityStatus((s) => setStatus(s));
    return () => {
      alive = false;
      off();
    };
  }, []);

  useEffect(() => {
    let alive = true;
    const load = () =>
      api
        .getActivityReport("")
        .then((data) => alive && setToday({ data, at: Date.now() }))
        .catch(() => undefined);
    load();
    const id = window.setInterval(load, TODAY_EVERY_MS);
    return () => {
      alive = false;
      window.clearInterval(id);
    };
  }, [open]);

  const statusKey = status ? status.kind + "\u0000" + status.activity : "";
  useEffect(() => {
    if (!sessionId) return;
    let alive = true;
    const load = () =>
      api
        .getSessionActivity(sessionId)
        .then((data) => alive && setSession({ data, at: Date.now() }))
        .catch(() => undefined);
    load();
    const id = window.setInterval(load, SESSION_EVERY_MS);
    return () => {
      alive = false;
      window.clearInterval(id);
    };
  }, [sessionId, statusKey]);

  return { status, today, session: session && session.data.session_id === sessionId ? session : null };
}

let panelQueue: Promise<void> = Promise.resolve();

function requestPanel(width: number, height: number) {
  panelQueue = panelQueue.then(() => api.setOverlayPanel(width, height)).catch(() => undefined);
}

function PartList({ breakdown, dots, testid }: { breakdown: UsefulBreakdown; dots: boolean; testid: string }) {
  return (
    <ul className="mt-1 space-y-0.5">
      {breakdown.parts.map((p) => (
        <li key={p.name} data-testid={testid} className="flex h-5 items-center gap-2">
          <span className="h-2.5 w-2.5 shrink-0 rounded-full" style={{ background: dots ? p.color : "transparent" }} />
          <span className="min-w-0 flex-1 truncate">{p.name}</span>
          <span className="tabular-nums text-muted">{spent(p.seconds)}</span>
        </li>
      ))}
    </ul>
  );
}

export default function Overlay({ state, remaining, settings, onStart }: OverlayProps) {
  const o = settings.overlay;
  const active = state.phase !== "idle";
  const fraction = active ? (state.planned_seconds > 0 ? remaining / state.planned_seconds : 0) : 1;
  const idleSeconds =
    state.next_planned_seconds > 0
      ? state.next_planned_seconds
      : state.next_phase === "focus"
        ? settings.focus_duration_seconds
        : state.next_phase === "long_break"
          ? settings.long_break_seconds
          : settings.short_break_seconds;
  const isBreak = state.phase === "short_break" || state.phase === "long_break";
  const isFocus = state.phase === "focus";
  const color = isBreak ? "#5DC9E2" : "#00ADD8";
  const taskTitle = state.task ? state.task.title_snapshot || state.task.external_id : state.label;
  const [open, setOpen] = useState(false);
  const feed = useActivityFeed(isFocus ? state.session_id : null, open);
  const now = Date.now();
  const running = isFocus && !state.paused;
  const pomodoro = usefulParts(
    feed.session ? withLive(feed.session.data.activities, running ? feed.status : null, (now - feed.session.at) / 1000) : [],
  );
  const today = usefulParts(
    feed.today ? withLive(feed.today.data.activities, feed.status, (now - feed.today.at) / 1000) : [],
    TODAY_PARTS,
  );
  const nowLine = feed.status?.tracking && feed.status.kind !== "idle" ? feed.status.summary : "";
  const advice = usePlanAdvice(open, adviceKey(state));
  const planLine = adviceLine(advice, state.phase);
  const offPlan = Boolean(advice) && !(isFocus && advice?.matches);
  const panelRef = useRef<HTMLDivElement>(null);
  const expanded = useRef(false);

  useLayoutEffect(() => {
    if (open && panelRef.current) {
      requestPanel(panelRef.current.offsetWidth, panelRef.current.offsetHeight + PANEL_GAP);
      expanded.current = true;
    } else if (!open && expanded.current) {
      requestPanel(0, 0);
      expanded.current = false;
    }
  }, [open, isFocus, pomodoro.parts.length, today.parts.length, Boolean(nowLine), Boolean(planLine)]);

  useEffect(() => onOverlayHover(setOpen), []);

  useEffect(
    () => () => {
      if (expanded.current) requestPanel(0, 0);
    },
    [],
  );

  return (
    <div
      data-testid="overlay"
      className="no-drag group flex h-screen w-screen select-none flex-col items-center"
    >
      <div
        data-testid="overlay-circle"
        className="no-drag relative shrink-0 cursor-move"
        style={{ width: o.size, height: o.size }}
        onPointerDown={(e) => {
          if (e.button !== 0 || e.detail > 1 || (e.target as HTMLElement).closest("button")) return;
          void api.beginOverlayDrag(e.clientX, e.clientY);
        }}
        onDoubleClick={() => void api.exitOverlay()}
      >
        <div style={{ opacity: o.circle_opacity }}>
          <TimerPie
            size={o.size}
            fraction={fraction}
            color={color}
            spent={isFocus ? pomodoro.parts : []}
            plannedSeconds={state.planned_seconds}
          />
        </div>
        {active && taskTitle && (
          <div
            className="pointer-events-none absolute inset-x-1 flex justify-center opacity-0 transition group-hover:opacity-100"
            style={{ top: "22%" }}
          >
            <span data-testid="overlay-task" className="max-w-full truncate rounded bg-slate-800/85 px-1.5 py-0.5 text-[10px] font-medium text-white">
              {taskTitle}
            </span>
          </div>
        )}
        {o.show_time && (
          <div
            className="pointer-events-none absolute inset-0 flex items-center justify-center"
            style={{ opacity: o.digits_opacity }}
          >
            <span
              data-testid="overlay-digits"
              className="font-semibold tabular-nums"
              style={{
                fontSize: o.digits_size,
                color: "#0F172A",
                textShadow: "0 0 8px rgba(255,255,255,0.95), 0 1px 3px rgba(255,255,255,0.95)",
              }}
            >
              {active && state.paused ? "⏸ " : ""}
              {fmt(active ? remaining : idleSeconds)}
            </span>
          </div>
        )}
        {!active && (
          <div
            className="no-drag absolute inset-x-0 bottom-1 flex justify-center gap-2 opacity-0 transition group-hover:opacity-100"
            onDoubleClick={(e) => e.stopPropagation()}
          >
            <div className="flex gap-2" style={{ opacity: o.buttons_opacity }}>
              <button
                data-testid="overlay-btn-start"
                className="rounded-full bg-slate-800/80 p-1.5 text-white hover:bg-primary"
                title="Начать фокус"
                onClick={onStart}
              >
                <Play size={14} />
              </button>
            </div>
          </div>
        )}
        {active && (
          <div
            className="no-drag absolute inset-x-0 bottom-1 flex justify-center gap-2 opacity-0 transition group-hover:opacity-100"
            onDoubleClick={(e) => e.stopPropagation()}
          >
            <div className="flex gap-2" style={{ opacity: o.buttons_opacity }}>
              <button
                data-testid="overlay-btn-pause"
                className="rounded-full bg-slate-800/80 p-1.5 text-white hover:bg-primary"
                onClick={() => void (state.paused ? api.resume() : api.pause())}
              >
                {state.paused ? <Play size={14} /> : <Pause size={14} />}
              </button>
              {isBreak && (
                <button
                  data-testid="overlay-btn-skip-break"
                  className="rounded-full bg-slate-800/80 p-1.5 text-white hover:bg-primary"
                  title={state.resumes_focus ? "Закончить перерыв и продолжить прерванный помидор" : "Отменить перерыв и начать помидор той же темы"}
                  onClick={() => void api.skipBreak()}
                >
                  <SkipForward size={14} />
                </button>
              )}
              {state.phase === "focus" && (
                <button
                  data-testid="overlay-btn-complete"
                  className="rounded-full bg-slate-800/80 p-1.5 text-white hover:bg-primary"
                  title="Завершить с частичным зачётом"
                  onClick={() => void api.stop("completed")}
                >
                  <CheckCheck size={14} />
                </button>
              )}
              <button
                data-testid="overlay-btn-stop"
                className="rounded-full bg-slate-800/80 p-1.5 text-white hover:bg-danger"
                title="Стоп без зачёта"
                onClick={() => void api.stop("")}
              >
                <Square size={14} />
              </button>
            </div>
          </div>
        )}
      </div>
      {open && (
        <div
          ref={panelRef}
          data-testid="overlay-useful"
          className="no-drag w-60 shrink-0 rounded-xl bg-surface/95 px-3 py-2 text-[11px] leading-4 text-ink shadow-md ring-1 ring-slate-200/80"
          style={{ marginTop: PANEL_GAP }}
        >
          {isFocus && (
            <section data-testid="useful-pomodoro" className="mb-2">
              <div className="flex items-baseline justify-between gap-2">
                <span className="font-semibold">Этот помидор</span>
                <span data-testid="pomodoro-total" className="font-semibold tabular-nums text-primary-dark">
                  {spent(pomodoro.total)}
                </span>
              </div>
              {pomodoro.parts.length > 0 ? (
                <PartList breakdown={pomodoro} dots testid="pomodoro-item" />
              ) : (
                <p className="mt-1 text-muted">Полезной активности пока не было</p>
              )}
            </section>
          )}
          <section data-testid="useful-today" className={isFocus ? "border-t border-slate-100 pt-1.5" : ""}>
            <div className="flex items-baseline justify-between gap-2">
              <span className="font-semibold">Сегодня полезно</span>
              <span data-testid="today-total" className="font-semibold tabular-nums text-primary-dark">
                {spent(today.total)}
              </span>
            </div>
            {today.parts.length > 0 && <PartList breakdown={today} dots={false} testid="today-item" />}
          </section>
          {nowLine && (
            <p data-testid="overlay-now" className="mt-1.5 truncate border-t border-slate-100 pt-1.5 text-ink">
              Сейчас: {nowLine}
            </p>
          )}
          {planLine && (
            <p
              data-testid="overlay-plan"
              className={
                "mt-1.5 truncate border-t border-slate-100 pt-1.5 " + (offPlan ? "font-semibold text-primary-dark" : "text-muted")
              }
            >
              {planLine}
            </p>
          )}
          <p className="mt-1.5 truncate border-t border-slate-100 pt-1.5 text-[10px] text-muted">
            {isBreak ? "Перерыв" : active ? taskTitle ?? "Фокус" : "Готов к фокусу"}
          </p>
          <div className="mt-1 flex gap-2">
            <button
              data-testid="overlay-open"
              className="flex-1 rounded-xl border border-primary px-2 py-1 font-medium text-primary-dark hover:bg-primary/10"
              title="То же делают двойной клик по кругу и F9"
              onClick={() => void api.openWindow()}
            >
              Открыть
            </button>
            <button
              data-testid="overlay-off"
              className="flex-1 rounded-xl border border-danger/50 px-2 py-1 font-medium text-danger hover:bg-danger hover:text-white"
              title="Выключить помидоры или всё приложение"
              onClick={() => void api.askClose()}
            >
              Выключить
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
