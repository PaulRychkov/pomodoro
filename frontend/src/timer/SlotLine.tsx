import { useApp } from "../model/AppModel";
import { adviceKey, adviceLine, usePlanAdvice } from "../advice";

export default function SlotLine() {
  const { state, settings, timer, sessionsVersion } = useApp();
  const tracking = Boolean(settings.activity?.track);
  const advice = usePlanAdvice(tracking, `${sessionsVersion}|${adviceKey(state)}`);
  const adviceText = adviceLine(advice, state.phase);
  const { nowTitle, nextStart } = timer;
  const dim = nowTitle.kind === "break" || nowTitle.kind === "free";
  const repeatsTitle = !timer.active && advice != null && advice.title === nowTitle.text;
  const offPlan = advice != null && (state.phase === "focus" ? !advice.matches : advice.title !== nowTitle.text);
  return (
    <div className="timer-slot flex w-full max-w-sm flex-col items-center gap-1 text-center">
      <p
        data-testid="now-title"
        data-kind={nowTitle.kind}
        className={`timer-now clamp-2 max-w-full break-words text-title font-semibold ${dim ? "text-muted" : "text-ink"}`}
      >
        {nowTitle.text}
      </p>
      {nextStart && (
        <p data-testid="next-start" data-start={timer.nextStartMinutes ?? ""} className="text-sub text-muted">
          {state.next_phase === "focus" ? `по плану в ${nextStart}` : `следующий помидор по плану в ${nextStart}`}
        </p>
      )}
      {adviceText && (
        <p
          data-testid="activity-plan"
          className={
            repeatsTitle
              ? "sr-only"
              : `timer-advice clamp-2 mt-1 max-w-full rounded-ctl px-3 py-1 text-sub ${offPlan ? "bg-tint font-medium text-accent" : "text-muted"}`
          }
        >
          {adviceText}
        </p>
      )}
    </div>
  );
}
