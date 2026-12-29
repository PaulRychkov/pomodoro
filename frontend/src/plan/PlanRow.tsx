import { Check, Pause } from "lucide-react";
import { humanMinutes } from "../format";
import { fmtClock, fmtElapsed } from "../time";
import { isFree, slotTitle } from "../model/planGroups";
import SlotControl from "./SlotControl";
import type { SlotView } from "./slotView";

interface PlanRowProps {
  view: SlotView;
  repeated: boolean;
  onOpen: () => void;
}

function durations(view: SlotView): string {
  const { focus_minutes: focus, break_minutes: rest } = view.slot;
  if (focus == null) return "";
  return rest == null ? `${focus} мин` : `${focus} мин · перерыв ${rest}`;
}

function spent(seconds: number | null, sessionState: string): string {
  if (seconds == null) return "";
  return sessionState === "running" ? fmtElapsed(seconds) : humanMinutes(seconds);
}

function Marker({ done, current, paused }: { done: boolean; current: boolean; paused: boolean }) {
  if (done) {
    return (
      <span aria-hidden className="relative z-10 grid h-5 w-5 shrink-0 place-items-center rounded-full bg-bright text-white">
        <Check size={12} strokeWidth={3} />
      </span>
    );
  }
  if (current) {
    return (
      <span aria-hidden className={`relative z-10 grid h-5 w-5 shrink-0 place-items-center rounded-full border-2 bg-surface ${paused ? "border-muted" : "border-accent"}`}>
        <span className={`h-2 w-2 rounded-full ${paused ? "bg-muted" : "bg-accent"}`} />
      </span>
    );
  }
  return <span aria-hidden className="relative z-10 h-5 w-5 shrink-0 rounded-full border-2 border-mist bg-surface" />;
}

export default function PlanRow({ view, repeated, onOpen }: PlanRowProps) {
  const { slot, isActive, sessionState, elapsed } = view;
  const timeless = slot.start_minutes == null;
  const current = isActive && !slot.done;
  const rail = timeless
    ? ""
    : `before:absolute before:bottom-0 before:left-[89px] before:top-0 before:w-0.5 first:before:top-1/2 last:before:bottom-1/2 ${
        slot.done ? "before:bg-bright" : "before:bg-line"
      }`;
  return (
    <li
      data-testid="plan-slot"
      data-idx={slot.idx}
      data-done={slot.done}
      data-overflow={slot.overflow}
      data-active={isActive}
      data-start={slot.start_minutes ?? ""}
      data-end={slot.end_minutes ?? ""}
      data-window-id={slot.window_id ?? ""}
      data-session-state={sessionState}
      data-elapsed={elapsed ?? ""}
      data-focus={slot.focus_minutes ?? ""}
      data-break={slot.break_minutes ?? ""}
      className={`group relative border-b border-line last:border-b-0 ${current ? "bg-tint" : "bg-surface"} ${rail}`}
    >
      <div className="flex items-stretch">
        <button
          type="button"
          onClick={onOpen}
          className={`focus-ring flex min-w-0 flex-1 items-center gap-3 pl-4 text-left ${slot.done ? "min-h-11 py-1" : "min-h-14 py-2"}`}
          aria-label={`Помидор ${slot.idx + 1}: ${slotTitle(slot)}. Изменить`}
        >
          <span
            data-testid="slot-start"
            className={`${timeless ? "hidden" : "block"} w-[3.25rem] shrink-0 text-sub font-medium ${current ? "text-ink" : "text-muted"}`}
          >
            {timeless ? "" : fmtClock(slot.start_minutes as number)}
          </span>
          {!timeless && <Marker done={slot.done} current={current} paused={sessionState === "paused"} />}
          <span className="min-w-0 flex-1">
            <span className="flex items-baseline gap-2">
              <span
                data-testid="slot-task"
                className={
                  repeated
                    ? "sr-only"
                    : `clamp-2 min-w-0 flex-1 break-words text-body wide:text-sub ${current ? "font-semibold" : ""} ${slot.done || isFree(slot) ? "text-muted" : ""}`
                }
              >
                {slotTitle(slot)}
              </span>
              {repeated && <span className="min-w-0 flex-1 truncate text-sub text-muted">{slot.done ? "" : durations(view)}</span>}
              <span
                data-testid="slot-elapsed"
                title={elapsed == null ? undefined : "Прошло фокуса"}
                className={`${elapsed == null ? "hidden " : "flex "}shrink-0 items-center gap-1 text-sub ${
                  sessionState === "running" ? "font-semibold text-accent" : "text-muted"
                }`}
              >
                {sessionState === "paused" && <Pause size={14} aria-label="на паузе" />}
                {spent(elapsed, sessionState)}
              </span>
            </span>
            {!slot.done && !repeated && <span className="block truncate text-sub text-muted wide:text-cap">{durations(view)}</span>}
          </span>
        </button>
        <SlotControl view={view} />
      </div>
    </li>
  );
}
