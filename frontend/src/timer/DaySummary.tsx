import { formatCreditSum } from "../credit";
import { useApp } from "../model/AppModel";
import DayDots from "./DayDots";

export default function DaySummary() {
  const { state } = useApp();
  return (
    <div className="flex w-full max-w-sm flex-col items-center gap-3">
      <p data-testid="day-counter" data-completed={state.completed_today} data-total={state.day_total} className="text-center text-sub font-medium">
        Сегодня: {state.completed_today} из {state.day_total}
        {state.credit_today !== state.completed_today && ` · засчитано ${formatCreditSum(state.credit_today)}`}
        {state.day_complete && " · план дня выполнен"}
      </p>
      <DayDots blocks={state.day_blocks} completed={state.completed_today} focusActive={state.phase === "focus"} />
    </div>
  );
}
