import { formatCreditSum } from "../credit";
import { useApp } from "../model/AppModel";
import DayDots from "./DayDots";

export default function DaySummary() {
  const { state } = useApp();
  const missed = state.day_total - state.day_blocks.reduce((sum, size) => sum + size, 0);
  return (
    <div className="timer-day card flex w-full max-w-sm flex-col gap-3 p-4">
      <p data-testid="day-counter" data-completed={state.completed_today} data-total={state.day_total} className="text-sub font-medium">
        Сегодня: {state.completed_today} из {state.day_total}
        {state.credit_today !== state.completed_today && ` · засчитано ${formatCreditSum(state.credit_today)}`}
        {state.day_complete && " · план дня выполнен"}
      </p>
      <DayDots blocks={missed > 0 ? [...state.day_blocks, missed] : state.day_blocks} completed={state.completed_today} focusActive={state.phase === "focus"} />
    </div>
  );
}
