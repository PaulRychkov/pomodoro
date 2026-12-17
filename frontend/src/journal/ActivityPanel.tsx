import { useEffect, useState } from "react";
import { api, onActivityStatus } from "../api";
import { clockOf, humanMinutes } from "../format";
import { useApp } from "../model/AppModel";
import type { ActivityKind, ActivityReport, ActivityStatus } from "../types";
import Button from "../ui/Button";
import Row, { RowList } from "../ui/Row";
import Section from "../ui/Section";

const REPORT_EVERY_MS = 60_000;
const LIST_LIMIT = 6;
const INACTIVE_LIMIT = 8;

const KIND_LABEL: Record<ActivityKind, string> = {
  useful: "полезное",
  unplanned: "полезное вне плана",
  remote: "удалённая работа",
  rest: "отдых",
  idle: "неактивный экран",
  unknown: "не определено",
};

const KIND_DOT: Record<ActivityKind, string> = {
  useful: "bg-success",
  unplanned: "bg-light",
  remote: "bg-bright",
  rest: "bg-danger",
  idle: "bg-mist",
  unknown: "bg-mist",
};

function agentLine(st: ActivityStatus | null): string {
  if (!st || !st.agent) return "";
  const a = st.agent;
  if (!a.enabled) return "Агент выключен — работают правила";
  if (a.last_error) return `Агент недоступен (${a.last_error}) — работают правила`;
  return `Агент ${a.model}: ${a.calls_today} из ${a.call_limit} обращений сегодня`;
}

function Dot({ kind }: { kind: ActivityKind }) {
  return <span aria-hidden className={`mt-2 h-2.5 w-2.5 shrink-0 self-start rounded-full ${KIND_DOT[kind]}`} />;
}

function useActivity() {
  const [report, setReport] = useState<ActivityReport | null>(null);
  const [status, setStatus] = useState<ActivityStatus | null>(null);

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
    const id = window.setInterval(load, REPORT_EVERY_MS);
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

  return { report, status };
}

function NowLine({ status }: { status: ActivityStatus | null }) {
  const kind = (status?.tracking && status.kind) || "";
  if (!status || !kind) return null;
  const detail = status.detail || status.summary;
  return (
    <div className="bg-surface px-4 py-3 wide:px-6">
      <p data-testid="activity-now" data-kind={kind} className="flex items-start gap-2 text-body wide:text-sub">
        <Dot kind={kind as ActivityKind} />
        <span className="min-w-0 flex-1">
          <span className="font-semibold">{KIND_LABEL[kind as ActivityKind]}</span>
          <span> · {status.activity || status.summary || status.app}</span>
        </span>
      </p>
      {detail && detail !== status.activity && (
        <p data-testid="activity-summary" className="clamp-2 pl-[18px] text-sub text-muted" title={status.topic || undefined}>
          {detail}
        </p>
      )}
    </div>
  );
}

function Totals({ report }: { report: ActivityReport }) {
  const t = report.totals;
  const rows: [string, string, number][] = [
    ["total-useful", "Полезное", t.useful_seconds],
    ["total-unplanned", "Вне плана", t.unplanned_seconds ?? 0],
    ["total-remote", "Удалённая работа", t.remote_seconds],
    ["total-rest", "Отдых", t.rest_seconds],
    ["total-idle", "Неактивный экран", t.inactive_screen_seconds],
  ];
  return (
    <Section title="Итоги дня" testId="activity-totals">
      {rows.map(([id, label, seconds]) => (
        <Row key={id}>
          <p data-testid={id} className="flex min-w-0 flex-1 items-baseline justify-between gap-3 text-body wide:text-sub">
            <span className="truncate">{label}</span> <span className="shrink-0 font-medium">{humanMinutes(seconds)}</span>
          </p>
        </Row>
      ))}
    </Section>
  );
}

function Activities({ report }: { report: ActivityReport }) {
  if (report.activities.length === 0) return null;
  return (
    <Section title="Чем занимались" bare>
      <RowList data-testid="activity-list">
        {report.activities.slice(0, LIST_LIMIT).map((a) => (
          <Row key={a.kind + a.activity}>
            <Dot kind={a.kind} />
            <span className="min-w-0 flex-1 truncate text-body wide:text-sub">{a.activity}</span>
            <span className="shrink-0 text-sub text-muted">{humanMinutes(a.seconds)}</span>
          </Row>
        ))}
      </RowList>
    </Section>
  );
}

function Inactive({ report }: { report: ActivityReport }) {
  if (report.inactive_screen.length === 0) return null;
  const paused = report.pomodoros_paused_by_inactivity;
  return (
    <Section title="Неактивный экран" hint={paused > 0 ? `Пауз помидора: ${paused}` : undefined} testId="inactive-screen">
      {report.inactive_screen.slice(-INACTIVE_LIMIT).map((i) => (
        <Row key={i.from} tall data-testid="inactive-item">
          <span className="min-w-[6.5rem] shrink-0 text-sub">
            {clockOf(i.from)}–{clockOf(i.to)}
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-body wide:text-sub">{i.activity || i.app}</span>
            {i.paused_session && <span className="block text-sub text-muted wide:text-cap">пауза помидора</span>}
          </span>
          <span className="shrink-0 text-sub text-muted">{humanMinutes(i.seconds)}</span>
        </Row>
      ))}
    </Section>
  );
}

export default function ActivityPanel() {
  const { settings, nav } = useApp();
  const { report, status } = useActivity();
  const tracking = Boolean(settings.activity?.track);

  if (!tracking && (!report || report.segments === 0)) {
    return (
      <div data-testid="activity-empty" className="px-6 py-12 text-center">
        <p className="text-body font-semibold">Слежение выключено</p>
        <p className="mx-auto max-w-xs pb-2 pt-1 text-sub text-muted">Включи его в настройках, и здесь появится, чем ты занят.</p>
        <Button variant="tonal" onClick={() => nav.openSettings("activity-section")}>
          Открыть настройки
        </Button>
      </div>
    );
  }

  return (
    <div data-testid="activity-today" className="pb-6">
      <NowLine status={status} />
      {status?.tracking && (
        <p data-testid="activity-agent" className="px-4 pt-2 text-sub text-muted wide:px-6 wide:text-cap">
          {agentLine(status)}
        </p>
      )}
      {report && <Totals report={report} />}
      {report && <Activities report={report} />}
      {report && <Inactive report={report} />}
    </div>
  );
}
