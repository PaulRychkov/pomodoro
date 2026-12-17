import type { Phase, PlanSlot, State } from "../types";

export interface SlotView {
  slot: PlanSlot;
  isActive: boolean;
  here: boolean;
  running: boolean;
  sessionState: string;
  elapsed: number | null;
  focusLock: string | null;
  breakLock: string | null;
}

interface SlotContext {
  state: State;
  remaining: number;
}

function focusLockOf(slot: PlanSlot, phase: Phase, completedToday: number): string | null {
  if (slot.done) return "Помидор уже выполнен — длительность не изменить";
  if (phase === "focus" && slot.idx === completedToday) return "Помидор идёт — длительность не изменить";
  return null;
}

function breakLockOf(slot: PlanSlot, phase: Phase, completedToday: number): string | null {
  if (!slot.done) return null;
  if (phase === "idle" && slot.idx === completedToday - 1) return null;
  return "Помидор уже выполнен — перерыв после него не изменить";
}

export function buildSlotView(slot: PlanSlot, { state, remaining }: SlotContext): SlotView {
  const focusing = state.phase === "focus";
  const here = focusing && slot.idx === state.completed_today;
  const liveElapsed = focusing ? Math.max(0, state.planned_seconds - remaining) : null;
  return {
    slot,
    isActive: slot.idx === state.completed_today,
    here,
    running: here && !state.paused,
    sessionState: here ? (state.paused ? "paused" : "running") : slot.session_state,
    elapsed: here && liveElapsed != null ? liveElapsed : slot.elapsed_seconds,
    focusLock: focusLockOf(slot, state.phase, state.completed_today),
    breakLock: breakLockOf(slot, state.phase, state.completed_today),
  };
}

export function controlTitle(view: SlotView, phase: Phase): string {
  if (view.running) return "Поставить этот помидор на паузу";
  if (view.here) return "Продолжить этот помидор";
  const aside = phase === "focus" ? ", текущий встанет на паузу" : phase === "idle" ? "" : ", перерыв закончится";
  return (view.slot.session_state === "paused" ? "Продолжить этот помидор" : "Начать этот помидор") + aside;
}
