import { Pause } from "lucide-react";
import { useApp } from "../model/AppModel";
import DaySummary from "../timer/DaySummary";
import ElsewhereNote from "../timer/ElsewhereNote";
import PhaseTitle from "../timer/PhaseTitle";
import SlotLine from "../timer/SlotLine";
import TimerControls from "../timer/TimerControls";
import TimerRing from "../timer/TimerRing";

export default function TimerScreen() {
  const { state, timer } = useApp();
  return (
    <div
      data-testid="timer-screen"
      className="timer-sizing mx-auto flex min-h-full w-full max-w-md flex-col items-center gap-5 px-4 pb-5 pt-2 wide:px-6 wide:pt-5"
    >
      {state.elsewhere && <ElsewhereNote run={state.elsewhere} />}
      <div className="timer-stage flex w-full flex-1 flex-col items-center justify-center gap-4">
        <PhaseTitle state={state} />
        <TimerRing fraction={timer.active ? timer.fraction : 0} rest={timer.isBreak} paused={state.paused}>
          <span
            data-testid="timer-digits"
            className={`font-semibold leading-none tracking-tight ${state.paused ? "text-soft" : "text-ink"}`}
            style={{ fontSize: "min(calc(var(--ring-w) * 0.25 * var(--ts)), calc(var(--ring-w) * 0.3))" }}
          >
            {timer.digits}
          </span>
          {state.paused && (
            <span data-testid="paused-label" className="mt-2 inline-flex items-center gap-1 rounded-full bg-fill px-3 py-1 text-sub font-medium text-soft">
              <Pause size={14} aria-hidden />
              пауза
            </span>
          )}
        </TimerRing>
        <SlotLine />
      </div>
      <TimerControls />
      <DaySummary />
    </div>
  );
}
