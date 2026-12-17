import type { State } from "../types";

export function phaseTitleOf(state: State): string {
  switch (state.phase) {
    case "focus":
      return `Фокус · помидор ${state.pos_in_block + 1} из ${state.block_size} (блок ${state.block_index + 1})`;
    case "short_break":
      return "Короткий перерыв";
    case "long_break":
      return "Длинный перерыв";
    default:
      if (state.next_phase === "focus") {
        return state.awaits_return ? "Перерыв закончился, помидор ждёт тебя" : "Готов к фокусу";
      }
      return state.next_phase === "long_break" ? "Дальше длинный перерыв" : "Дальше короткий перерыв";
  }
}

export default function PhaseTitle({ state }: { state: State }) {
  return (
    <p data-testid="phase-title" data-phase={state.phase} className="max-w-full text-center text-sub text-muted">
      {phaseTitleOf(state)}
    </p>
  );
}
