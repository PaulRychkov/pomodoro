import { useEffect, useState } from "react";
import { api } from "./api";
import type { PlanAdvice, State } from "./types";

const ADVICE_EVERY_MS = 60000;

export function adviceKey(state: State | null): string {
  if (!state) return "";
  const topic = state.task?.external_id ?? state.label ?? "";
  return [state.phase, state.session_id ?? "", topic, state.completed_today].join("|");
}

export function usePlanAdvice(enabled: boolean, key: string): PlanAdvice | null {
  const [advice, setAdvice] = useState<PlanAdvice | null>(null);
  useEffect(() => {
    if (!enabled) return;
    let alive = true;
    const load = () =>
      Promise.resolve()
        .then(() => api.getPlanAdvice())
        .then((a) => alive && setAdvice(a ?? null))
        .catch(() => undefined);
    load();
    const id = window.setInterval(load, ADVICE_EVERY_MS);
    return () => {
      alive = false;
      window.clearInterval(id);
    };
  }, [enabled, key]);
  return enabled ? advice : null;
}

export function adviceLine(advice: PlanAdvice | null, phase: string): string {
  if (!advice) return "";
  const title = advice.title || "свободный помидор";
  if (phase === "focus" && advice.matches) {
    return advice.next ? `Совпадает с планом · дальше: ${advice.next}` : "Совпадает с планом";
  }
  if (phase === "short_break" || phase === "long_break") {
    return `После перерыва по плану: ${title}`;
  }
  return `По плану сейчас: ${title}`;
}
