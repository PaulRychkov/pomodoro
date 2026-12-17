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
      className="timer-sizing mx-auto flex min-h-full w-full max-w-md flex-col items-center gap-6 px-4 pb-6 pt-4 wide:px-6 wide:pt-6"
    >
      {state.elsewhere && <ElsewhereNote run={state.elsewhere} />}
      <div className="flex w-full flex-1 flex-col items-center justify-center gap-3">
        <PhaseTitle state={state} />
        <TimerRing fraction={timer.fraction} rest={timer.isBreak}>
          <span
            data-testid="timer-digits"
            className="font-semibold leading-none"
            style={{ fontSize: "min(calc(var(--digits) * var(--ts)), calc(var(--ring) * 0.26))" }}
          >
            {timer.digits}
          </span>
          {state.paused && (
            <span data-testid="paused-label" className="mt-1 text-sub text-muted">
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
