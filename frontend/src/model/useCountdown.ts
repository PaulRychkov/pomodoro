import { useEffect, useRef, useState } from "react";
import type { State } from "../types";

const TICK_MS = 250;

export function useCountdown(state: State | null): number {
  const [remaining, setRemaining] = useState(0);
  const anchor = useRef<{ at: number; value: number }>({ at: 0, value: 0 });

  useEffect(() => {
    if (!state) {
      return;
    }
    anchor.current = { at: Date.now(), value: state.remaining_seconds };
    setRemaining(state.remaining_seconds);
    if (state.phase === "idle" || state.paused) {
      return;
    }
    const id = window.setInterval(() => {
      const elapsed = (Date.now() - anchor.current.at) / 1000;
      setRemaining(Math.max(0, Math.round(anchor.current.value - elapsed)));
    }, TICK_MS);
    return () => window.clearInterval(id);
  }, [state]);

  return remaining;
}
