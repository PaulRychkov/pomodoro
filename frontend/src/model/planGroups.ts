import { fmtClock } from "../time";
import type { PlanSlot } from "../types";

export interface PlanGroup {
  key: string;
  kind: "period" | "none" | "overflow";
  start: number | null;
  end: number | null;
  windowId: string | null;
  windowTitle: string | null;
  slots: PlanSlot[];
}

export function groupTitle(g: PlanGroup): string {
  if (g.kind === "overflow") return `Не влезли в день · ${g.slots.length}`;
  if (g.kind === "none") return "Без времени";
  const range = g.start != null && g.end != null ? `${fmtClock(g.start)}–${fmtClock(g.end)}` : "";
  const name = g.windowTitle || (g.windowId ? "окно" : "свободное время");
  return range ? `${range} · ${name}` : name;
}

export function buildGroups(plan: PlanSlot[]): PlanGroup[] {
  const groups: PlanGroup[] = [];
  const committed = plan.filter((s) => !s.overflow);
  const overflow = plan.filter((s) => s.overflow);

  let current: PlanGroup | null = null;
  let currentSig = "";
  for (const s of committed) {
    const hasPeriod = s.period_end_minutes != null;
    const sig = hasPeriod ? `p:${s.period_end_minutes}:${s.window_id ?? ""}` : "none";
    if (current && sig === currentSig) {
      current.slots.push(s);
      if (hasPeriod && s.period_start_minutes != null) {
        current.start = current.start == null ? s.period_start_minutes : Math.min(current.start, s.period_start_minutes);
      }
      continue;
    }
    current = {
      key: `g${groups.length}`,
      kind: hasPeriod ? "period" : "none",
      start: hasPeriod ? (s.period_start_minutes ?? null) : null,
      end: hasPeriod ? (s.period_end_minutes ?? null) : null,
      windowId: s.window_id ?? null,
      windowTitle: s.window_title ?? null,
      slots: [s],
    };
    currentSig = sig;
    groups.push(current);
  }
  if (overflow.length > 0) {
    groups.push({ key: "overflow", kind: "overflow", start: null, end: null, windowId: null, windowTitle: null, slots: overflow });
  }
  return groups;
}

export function isWindowSlot(s: PlanSlot, g: PlanGroup): boolean {
  if (!s.task) return false;
  if (g.windowId && s.task.external_id === g.windowId) return true;
  return Boolean(g.windowTitle) && s.task.title_snapshot === g.windowTitle;
}

export const FREE_SLOT = "Свободный помидор";

export function isFree(slot: PlanSlot): boolean {
  return !slot.task?.title_snapshot && !slot.label;
}

export function slotTitle(slot: PlanSlot): string {
  return slot.task?.title_snapshot || slot.label || FREE_SLOT;
}
