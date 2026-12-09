import type { ActivityStatus, ActivityTotal } from "./types";

export const USEFUL_SHADES = ["#007D9C", "#5DC9E2", "#005B73", "#A8E0EF", "#0096BD", "#7FD0E5"];
export const OTHER_SHADE = "#DCF2F8";
export const MAX_USEFUL_PARTS = 6;
export const MAX_LIVE_SECONDS = 60;

export interface UsefulPart {
  name: string;
  seconds: number;
  color: string;
}

export interface UsefulBreakdown {
  total: number;
  parts: UsefulPart[];
}

const USEFUL_KINDS = new Set(["useful", "remote"]);

export function isUsefulNow(st: ActivityStatus | null): st is ActivityStatus {
  return Boolean(st && st.tracking && USEFUL_KINDS.has(st.kind) && st.activity);
}

export function withLive(list: ActivityTotal[], live: ActivityStatus | null, extraSeconds: number): ActivityTotal[] {
  const extra = Math.min(MAX_LIVE_SECONDS, Math.max(0, Math.round(extraSeconds)));
  if (!isUsefulNow(live) || extra === 0) return list;
  let found = false;
  const out = list.map((a) => {
    if (a.activity !== live.activity || !USEFUL_KINDS.has(a.kind)) return a;
    found = true;
    return { ...a, seconds: a.seconds + extra };
  });
  if (!found) out.push({ activity: live.activity, kind: live.kind as ActivityTotal["kind"], category: live.category, seconds: extra });
  return out;
}

export function usefulParts(list: ActivityTotal[], limit = MAX_USEFUL_PARTS): UsefulBreakdown {
  const byName = new Map<string, number>();
  for (const a of list) {
    if (!USEFUL_KINDS.has(a.kind) || a.seconds <= 0) continue;
    const name = a.activity || "Полезное";
    byName.set(name, (byName.get(name) ?? 0) + a.seconds);
  }
  const sorted = [...byName.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
  const total = sorted.reduce((sum, [, s]) => sum + s, 0);
  const named = sorted.length > limit ? sorted.slice(0, limit - 1) : sorted;
  const parts: UsefulPart[] = named.map(([name, seconds], i) => ({ name, seconds, color: USEFUL_SHADES[i % USEFUL_SHADES.length] }));
  if (named.length < sorted.length) {
    const rest = sorted.slice(named.length).reduce((sum, [, s]) => sum + s, 0);
    parts.push({ name: `Другое (${sorted.length - named.length})`, seconds: rest, color: OTHER_SHADE });
  }
  return { total, parts };
}

export interface Sector {
  part: UsefulPart;
  from: number;
  to: number;
}

export function spentSectors(parts: UsefulPart[], plannedSeconds: number, remainingFraction: number): Sector[] {
  if (plannedSeconds <= 0) return [];
  const grey = 1 - Math.min(1, Math.max(0, remainingFraction));
  const want = parts.reduce((sum, p) => sum + p.seconds, 0) / plannedSeconds;
  if (grey <= 0 || want <= 0) return [];
  const k = want > grey ? grey / want : 1;
  let pos = 1;
  const out: Sector[] = [];
  for (const part of parts) {
    const span = (part.seconds / plannedSeconds) * k;
    out.push({ part, from: pos - span, to: pos });
    pos -= span;
  }
  return out.filter((s) => s.to - s.from > 0.002);
}

export function spent(seconds: number): string {
  if (seconds <= 0) return "0 мин";
  if (seconds < 60) return "<1 мин";
  const m = Math.round(seconds / 60);
  if (m < 60) return `${m} мин`;
  const h = Math.floor(m / 60);
  const rest = m % 60;
  return rest ? `${h} ч ${rest} мин` : `${h} ч`;
}
