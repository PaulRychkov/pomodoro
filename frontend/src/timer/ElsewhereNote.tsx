import { Laptop, Smartphone } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { fmtDigits } from "../time";
import type { State } from "../types";

const TICK_MS = 500;

export default function ElsewhereNote({ run }: { run: NonNullable<State["elsewhere"]> }) {
  const anchor = useRef({ at: Date.now(), left: run.remaining_seconds });
  const [left, setLeft] = useState(run.remaining_seconds);

  useEffect(() => {
    anchor.current = { at: Date.now(), left: run.remaining_seconds };
    const tick = () => setLeft(anchor.current.left - (Date.now() - anchor.current.at) / 1000);
    tick();
    const id = window.setInterval(tick, TICK_MS);
    return () => window.clearInterval(id);
  }, [run]);

  if (left <= 0) return null;
  const phone = run.device === "phone";
  const Icon = phone ? Smartphone : Laptop;
  const title = run.task?.title_snapshot || run.label;
  return (
    <p
      data-testid="elsewhere"
      data-device={run.device}
      className="timer-elsewhere flex min-h-11 w-full max-w-sm items-center gap-2 rounded-pop bg-tint px-4 py-2 text-sub text-ink"
    >
      <Icon size={18} aria-hidden className="shrink-0 text-accent" />
      <span className="min-w-0 flex-1 truncate">
        {phone ? "На телефоне: " : "На ноутбуке: "}
        {run.kind === "break" ? "перерыв" : title || "помидор"}
      </span>
      <span className="shrink-0 font-medium">{fmtDigits(left)}</span>
    </p>
  );
}
