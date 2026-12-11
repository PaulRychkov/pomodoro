import { useEffect, useState } from "react";
import { api, onActivityStatus } from "../api";
import { adviceLine, usePlanAdvice } from "../advice";

const REST_NAME: Record<string, string> = {
  news: "Новости",
  games: "Игры",
  entertainment_video: "Видео",
  social: "Соцсети",
  shopping: "Покупки",
  messaging: "Переписка",
};

export function restName(category: string | undefined): string {
  return (category && REST_NAME[category]) || "Отдых";
}

export function formatElapsed(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h > 0) {
    return `${h}:${String(m).padStart(2, "0")}:${String(sec).padStart(2, "0")}`;
  }
  return `${m}:${String(sec).padStart(2, "0")}`;
}

export default function RestTimer({ since }: { since: string | null }) {
  const [now, setNow] = useState(Date.now());
  const [kind, setKind] = useState("rest");
  const [category, setCategory] = useState<string | undefined>();
  const [activity, setActivity] = useState("");
  const [summary, setSummary] = useState("");

  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 500);
    const take = (st: { kind: string; category: string; activity: string; summary: string; detail?: string }) => {
      if (st.kind === "rest" || st.kind === "unplanned") {
        setKind(st.kind);
        setCategory(st.category);
        setActivity(st.activity);
        setSummary(st.detail || st.summary);
      }
    };
    api
      .getActivityStatus()
      .then(take)
      .catch(() => undefined);
    const off = onActivityStatus(take);
    return () => {
      window.clearInterval(id);
      off();
    };
  }, []);

  const advice = usePlanAdvice(true, since ?? "");
  const planLine = adviceLine(advice, "idle");
  const start = since ? Date.parse(since) : NaN;
  const elapsed = Number.isNaN(start) ? 0 : (now - start) / 1000;
  const unplanned = kind === "unplanned";
  return (
    <div data-testid="rest-timer" className="flex h-screen w-screen select-none items-center justify-center">
      <span
        data-testid="rest-pill"
        data-kind={kind}
        className="flex items-center gap-1.5 rounded-full bg-surface/85 px-2.5 py-0.5 text-[11px] leading-4 shadow-sm"
        title={[summary || (unplanned ? "Полезное вне плана" : "Неполезная активность"), planLine].filter(Boolean).join("\n")}
      >
        <span data-testid="rest-name" className={"max-w-[76px] truncate font-medium " + (unplanned ? "text-primary-dark" : "text-muted")}>
          {unplanned ? activity || "Вне плана" : restName(category)}
        </span>
        <span data-testid="rest-digits" className="font-semibold tabular-nums text-ink">
          {formatElapsed(elapsed)}
        </span>
      </span>
    </div>
  );
}
