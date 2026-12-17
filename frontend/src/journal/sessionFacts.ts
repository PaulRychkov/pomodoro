import type { Session } from "../types";

export function focusSeconds(s: Session): number {
  if (s.focus_seconds !== null && s.focus_seconds !== undefined) {
    return s.focus_seconds;
  }
  if (!s.ended_at) {
    return 0;
  }
  const ms = new Date(s.ended_at).getTime() - new Date(s.started_at).getTime();
  return Math.max(0, ms / 1000 - s.paused_total_seconds);
}

export function creditOf(s: Session): number {
  if (s.credit_twelfths !== null && s.credit_twelfths !== undefined) {
    return s.credit_twelfths;
  }
  return s.outcome === "completed" ? 12 : 0;
}

export function bindingText(s: Session): string {
  if (s.task_title_snapshot) {
    return s.task_title_snapshot;
  }
  if (s.task_external_id) {
    return s.task_external_id;
  }
  return s.label ?? "без привязки";
}

export function outcomeNote(outcome: Session["outcome"]): string {
  if (outcome === "abandoned") return " · брошен";
  if (outcome === "interrupted") return " · прерван";
  return "";
}
