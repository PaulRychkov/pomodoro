import { useEffect, useRef, useState } from "react";
import { Laptop, Smartphone } from "lucide-react";
import type { State } from "../types";

function clock(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  return `${String(Math.floor(s / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;
}

export default function ElsewhereNow({ run }: { run: NonNullable<State["elsewhere"]> }) {
  const anchor = useRef({ at: Date.now(), left: run.remaining_seconds });
  const [left, setLeft] = useState(run.remaining_seconds);

  useEffect(() => {
    anchor.current = { at: Date.now(), left: run.remaining_seconds };
    const tick = () => setLeft(anchor.current.left - (Date.now() - anchor.current.at) / 1000);
    tick();
    const id = window.setInterval(tick, 500);
    return () => window.clearInterval(id);
  }, [run]);

  if (left <= 0) return null;
  const phone = run.device === "phone";
  const title = run.task?.title_snapshot || run.label;
  return (
    <p
      data-testid="elsewhere"
      data-device={run.device}
      className="flex max-w-full items-center gap-2 rounded-xl bg-primary/10 px-3 py-1.5 text-sm text-primary-dark"
    >
      {phone ? <Smartphone size={16} className="shrink-0" /> : <Laptop size={16} className="shrink-0" />}
      <span className="truncate">
        {phone ? "На телефоне: " : "На ноутбуке: "}
        {run.kind === "break" ? "перерыв" : title || "помидор"}
      </span>
      <span className="shrink-0 tabular-nums">{clock(left)}</span>
    </p>
  );
}
