import { useEffect, useLayoutEffect, useRef, useState, type PointerEvent } from "react";
import { X } from "lucide-react";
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

const PILL_SHADOW = 4;

async function dragOrOpen(e: PointerEvent) {
  if (e.button !== 0) return;
  const moved = await api.beginPlaqueDrag(e.clientX, e.clientY);
  if (!moved) await api.openWindow();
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
  const pill = useRef<HTMLDivElement>(null);
  const fitted = useRef(0);

  useLayoutEffect(() => {
    const width = Math.ceil(pill.current?.offsetWidth ?? 0) + PILL_SHADOW;
    if (width === fitted.current || width <= PILL_SHADOW) return;
    fitted.current = width;
    void api.fitPlaque(width);
  });

  return (
    <div data-testid="rest-timer" className="flex h-screen w-screen select-none items-center justify-center">
      <div
        ref={pill}
        data-testid="rest-pill"
        data-kind={kind}
        className="group flex items-center rounded-full bg-surface/85 text-[11px] leading-4 shadow-sm"
      >
        <button
          data-testid="rest-open"
          className="flex min-w-0 items-center gap-1.5 rounded-l-full py-0.5 pl-2.5 pr-1 hover:text-primary-dark active:cursor-grabbing"
          title={[summary || (unplanned ? "Полезное вне плана" : "Неполезная активность"), planLine, "Нажми, чтобы открыть приложение, или перетащи в другое место"].filter(Boolean).join("\n")}
          onPointerDown={(e) => void dragOrOpen(e)}
          onClick={(e) => e.detail === 0 && void api.openWindow()}
        >
          <span data-testid="rest-name" className={"max-w-[76px] truncate font-medium " + (unplanned ? "text-primary-dark" : "text-muted")}>
            {unplanned ? activity || "Вне плана" : restName(category)}
          </span>
          <span data-testid="rest-digits" className="font-semibold tabular-nums text-ink">
            {formatElapsed(elapsed)}
          </span>
        </button>
        <button
          data-testid="rest-hide"
          className="rounded-r-full py-1 pl-1 pr-2 text-muted hover:text-danger"
          title="Больше не показывать плашку (вернуть можно в настройках)"
          onClick={() => void api.hidePlaque()}
        >
          <X size={12} />
        </button>
      </div>
    </div>
  );
}
