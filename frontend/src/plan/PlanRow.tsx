import { Pause } from "lucide-react";
import { fmtClock, fmtElapsed } from "../time";
import { slotTitle } from "../model/planGroups";
import Row from "../ui/Row";
import SlotControl from "./SlotControl";
import type { SlotView } from "./slotView";

interface PlanRowProps {
  view: SlotView;
  onOpen: () => void;
}

function durations(view: SlotView): string {
  const { focus_minutes: focus, break_minutes: rest } = view.slot;
  if (focus == null) return "";
  return rest == null ? `${focus} мин` : `${focus} мин · перерыв ${rest}`;
}

export default function PlanRow({ view, onOpen }: PlanRowProps) {
  const { slot, isActive, sessionState, elapsed } = view;
  const timeText = slot.start_minutes == null ? "" : fmtClock(slot.start_minutes);
  const muted = slot.done ? "text-muted" : "";
  const secondary = isActive ? "text-soft" : "text-muted";
  return (
    <Row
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
      selected={isActive}
      leading={<SlotControl view={view} />}
    >
      <button
        type="button"
        onClick={onOpen}
        className="focus-ring flex min-h-12 min-w-0 flex-1 items-center gap-3 rounded-ctl text-left"
        aria-label={`Помидор ${slot.idx + 1}: ${slotTitle(slot)}. Изменить`}
      >
        <span data-testid="slot-start" className={`min-w-[2.75rem] shrink-0 text-sub ${slot.done ? "text-muted" : isActive ? "text-soft" : "text-muted"}`}>
          {timeText}
        </span>
        <span className="min-w-0 flex-1 py-1">
          <span data-testid="slot-task" className={`block truncate text-body wide:text-sub ${isActive ? "font-semibold" : ""} ${muted}`}>
            {slotTitle(slot)}
          </span>
          <span className={`block truncate text-sub wide:text-cap ${secondary}`}>{durations(view)}</span>
        </span>
        <span
          data-testid="slot-elapsed"
          title={elapsed == null ? undefined : "Прошло фокуса"}
          className={`${elapsed == null ? "hidden " : "flex "}shrink-0 items-center gap-1 text-sub ${
            sessionState === "running" ? "font-semibold text-ink" : secondary
          }`}
        >
          {sessionState === "paused" && <Pause size={14} aria-label="на паузе" />}
          {elapsed == null ? "" : fmtElapsed(elapsed)}
        </span>
      </button>
    </Row>
  );
}
