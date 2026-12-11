import { useEffect, useState } from "react";
import { Activity, Bot, CalendarClock, MonitorOff } from "lucide-react";
import { api, onActivityStatus } from "../api";
import { adviceLine, usePlanAdvice } from "../advice";
import type { ActivityKind, ActivityReport, ActivityStatus } from "../types";

const KIND_LABEL: Record<ActivityKind, string> = {
  useful: "полезное",
  unplanned: "полезное вне плана",
  remote: "удалённая работа",
  rest: "отдых",
  idle: "неактивный экран",
  unknown: "не определено",
};

const KIND_COLOR: Record<ActivityKind, string> = {
  useful: "bg-success/15 text-success",
  unplanned: "bg-primary-light/20 text-primary-dark",
  remote: "bg-primary/15 text-primary-dark",
  rest: "bg-danger/10 text-danger",
  idle: "bg-slate-100 text-muted",
  unknown: "bg-slate-100 text-muted",
};

export function humanMinutes(seconds: number): string {
  const m = Math.round(seconds / 60);
  if (m < 60) return `${m} мин`;
  const h = Math.floor(m / 60);
  const rest = m % 60;
  return rest ? `${h} ч ${rest} мин` : `${h} ч`;
}

function clock(iso: string): string {
  return new Date(iso).toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" });
}

function agentLine(st: ActivityStatus | null): string {
  if (!st || !st.agent) return "";
  const a = st.agent;
  if (!a.enabled) return "агент выключен — работают правила";
  if (a.last_error) return `агент недоступен (${a.last_error}) — работают правила`;
  return `агент ${a.model}: ${a.calls_today} из ${a.call_limit} обращений сегодня`;
}

interface ActivityTodayProps {
  tracking: boolean;
  phase: string;
  adviceKey: string;
}

export default function ActivityToday({ tracking, phase, adviceKey }: ActivityTodayProps) {
  const [report, setReport] = useState<ActivityReport | null>(null);
  const [status, setStatus] = useState<ActivityStatus | null>(null);
  const advice = usePlanAdvice(tracking, adviceKey);
  const planLine = adviceLine(advice, phase);
  const offPlan = Boolean(advice) && !(phase === "focus" && advice?.matches);

  useEffect(() => {
    let alive = true;
    const load = () =>
      api
        .getActivityReport("")
        .then((r) => alive && setReport(r))
        .catch(() => undefined);
    load();
    api
      .getActivityStatus()
      .then((s) => alive && setStatus(s))
      .catch(() => undefined);
    const id = window.setInterval(load, 60000);
    const off = onActivityStatus((s) => setStatus(s));
    return () => {
      alive = false;
      window.clearInterval(id);
      off();
    };
  }, []);

  const lastKind = status?.kind ?? "";
  useEffect(() => {
    if (!lastKind) return;
    api
      .getActivityReport("")
      .then(setReport)
      .catch(() => undefined);
  }, [lastKind]);

  if (!tracking && (!report || report.segments === 0)) {
    return null;
  }
  const t = report?.totals;
  const kind = (status?.tracking && status.kind) || "";
  return (
    <div data-testid="activity-today" className="rounded-2xl bg-surface p-3 shadow-sm sm:p-5">
      <h2 className="mb-3 flex items-center gap-1.5 text-sm font-semibold uppercase tracking-wide text-muted">
        <Activity size={14} /> Активность сегодня
      </h2>
      {kind && (
        <p data-testid="activity-now" data-kind={kind} className="mb-2 flex flex-wrap items-center gap-1.5 text-sm">
          <span className={"rounded-md px-1.5 py-0.5 text-xs font-semibold " + KIND_COLOR[kind as ActivityKind]}>
            {KIND_LABEL[kind as ActivityKind]}
          </span>
          <span className="min-w-0 truncate">{status?.activity || status?.summary || status?.app}</span>
        </p>
      )}
      {kind && (status?.detail || status?.summary) && (status?.detail || status?.summary) !== status?.activity && (
        <p data-testid="activity-summary" className="-mt-1 mb-2 truncate text-xs text-muted" title={status?.topic || undefined}>
          {status?.detail || status?.summary}
        </p>
      )}
      {planLine && (
        <p
          data-testid="activity-plan"
          className={"mb-2 flex items-center gap-1 text-xs " + (offPlan ? "font-semibold text-primary-dark" : "text-muted")}
        >
          <CalendarClock size={12} className="shrink-0" /> <span className="min-w-0 truncate">{planLine}</span>
        </p>
      )}
      {status?.tracking && (
        <p data-testid="activity-agent" className="mb-3 flex items-center gap-1 text-[11px] text-muted">
          <Bot size={12} className="shrink-0" /> <span className="min-w-0 truncate">{agentLine(status)}</span>
        </p>
      )}
      {t && (
        <div data-testid="activity-totals" className="mb-3 grid grid-cols-2 gap-1.5 text-xs">
          <span data-testid="total-useful">Полезное: {humanMinutes(t.useful_seconds)}</span>
          <span data-testid="total-unplanned">Вне плана: {humanMinutes(t.unplanned_seconds ?? 0)}</span>
          <span data-testid="total-remote">Удалённая работа: {humanMinutes(t.remote_seconds)}</span>
          <span data-testid="total-rest">Отдых: {humanMinutes(t.rest_seconds)}</span>
          <span data-testid="total-idle">Неактивный экран: {humanMinutes(t.inactive_screen_seconds)}</span>
        </div>
      )}
      {report && report.activities.length > 0 && (
        <ul data-testid="activity-list" className="mb-3 space-y-1 text-xs">
          {report.activities.slice(0, 6).map((a) => (
            <li key={a.kind + a.activity} className="flex items-center gap-2">
              <span className={"h-2 w-2 shrink-0 rounded-full " + (a.kind === "rest" ? "bg-danger" : a.kind === "unknown" ? "bg-slate-300" : a.kind === "remote" ? "bg-primary" : a.kind === "unplanned" ? "bg-primary-light" : "bg-success")} />
              <span className="min-w-0 flex-1 truncate">{a.activity}</span>
              <span className="tabular-nums text-muted">{humanMinutes(a.seconds)}</span>
            </li>
          ))}
        </ul>
      )}
      {report && report.inactive_screen.length > 0 && (
        <div data-testid="inactive-screen" className="border-t border-slate-100 pt-2">
          <p className="mb-1 flex items-center gap-1 text-xs font-semibold text-muted">
            <MonitorOff size={12} /> Неактивный экран
            {report.pomodoros_paused_by_inactivity > 0 && ` · пауз помидора: ${report.pomodoros_paused_by_inactivity}`}
          </p>
          <ul className="space-y-0.5 text-xs">
            {report.inactive_screen.slice(-8).map((i) => (
              <li key={i.from} data-testid="inactive-item" className="flex gap-2">
                <span className="tabular-nums">
                  {clock(i.from)}–{clock(i.to)}
                </span>
                <span className="min-w-0 flex-1 truncate text-muted">{i.activity || i.app}</span>
                <span className="tabular-nums text-muted">{humanMinutes(i.seconds)}</span>
                {i.paused_session && <span className="text-primary-dark">пауза помидора</span>}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
