import { creditTwelfths } from "../credit";
import { fmtClock, fmtDigits } from "../time";
import type { PlanSlot, Settings, State } from "../types";
import { FREE_SLOT, slotTitle } from "./planGroups";

export interface TimerView {
  active: boolean;
  isBreak: boolean;
  focusing: boolean;
  fraction: number;
  earnedNow: number;
  digits: string;
  nextStart: string | null;
  nextStartMinutes: number | null;
  resumeParked: boolean;
  nowTitle: { kind: "break" | "free" | "now" | "next"; text: string };
}

function idleSeconds(state: State, settings: Settings): number {
  if (state.next_planned_seconds > 0) return state.next_planned_seconds;
  if (state.next_phase === "focus") return settings.focus_duration_seconds;
  if (state.next_phase === "long_break") return settings.long_break_seconds;
  return settings.short_break_seconds;
}

function nowTitleOf(state: State, activeSlot: PlanSlot | undefined, isBreak: boolean, focusing: boolean): TimerView["nowTitle"] {
  if (isBreak) return { kind: "break", text: "Отдыхай" };
  const bound = focusing ? (state.task ? state.task.title_snapshot || state.task.external_id : state.label) : activeSlot ? slotTitle(activeSlot) : null;
  if (!bound || bound === FREE_SLOT) return { kind: "free", text: FREE_SLOT };
  return { kind: focusing ? "now" : "next", text: bound };
}

export function buildTimerView(state: State, settings: Settings, remaining: number, activeSlot: PlanSlot | undefined): TimerView {
  const active = state.phase !== "idle";
  const isBreak = state.phase === "short_break" || state.phase === "long_break";
  const focusing = state.phase === "focus";
  const resumeParked = !active && activeSlot?.session_state === "paused";
  const nextStartMinutes = !active && activeSlot && activeSlot.start_minutes != null ? activeSlot.start_minutes : null;
  const parkedSeconds = resumeParked && activeSlot?.remaining_seconds != null ? activeSlot.remaining_seconds : idleSeconds(state, settings);
  return {
    active,
    isBreak,
    focusing,
    fraction: active && state.planned_seconds > 0 ? remaining / state.planned_seconds : 1,
    earnedNow: focusing ? creditTwelfths(state.planned_seconds - remaining, state.planned_seconds) : 0,
    digits: fmtDigits(active ? remaining : parkedSeconds),
    nextStart: nextStartMinutes != null ? fmtClock(nextStartMinutes) : null,
    nextStartMinutes,
    resumeParked,
    nowTitle: nowTitleOf(state, activeSlot, isBreak, focusing),
  };
}
