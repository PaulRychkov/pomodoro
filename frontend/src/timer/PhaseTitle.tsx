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

function toneOf(state: State): { chip: string; dot: string } {
  if (state.paused) return { chip: "bg-fill text-soft", dot: "bg-muted" };
  if (state.phase === "focus") return { chip: "bg-tint text-accent", dot: "bg-bright" };
  if (state.phase === "short_break" || state.phase === "long_break") return { chip: "bg-fill text-soft", dot: "bg-light" };
  return { chip: "bg-fill text-soft", dot: "bg-mist" };
}

export default function PhaseTitle({ state }: { state: State }) {
  const tone = toneOf(state);
  return (
    <p
      data-testid="phase-title"
      data-phase={state.phase}
      className={`timer-phase inline-flex max-w-full items-center gap-2 rounded-[14px] px-3 py-1.5 text-center text-sub font-medium ${tone.chip}`}
    >
      <span aria-hidden className={`h-2 w-2 shrink-0 rounded-full ${tone.dot}`} />
      <span className="min-w-0">{phaseTitleOf(state)}</span>
    </p>
  );
}
