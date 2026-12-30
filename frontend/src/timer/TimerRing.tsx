import type { ReactNode } from "react";

const VIEW = 200;
const STROKE = 10;
const RADIUS = (VIEW - STROKE) / 2;
const CIRCUMFERENCE = 2 * Math.PI * RADIUS;

interface TimerRingProps {
  fraction: number;
  rest: boolean;
  paused: boolean;
  children: ReactNode;
}

function arcTone(rest: boolean, paused: boolean): string {
  if (paused) return "stroke-muted opacity-50";
  return rest ? "stroke-light" : "stroke-bright";
}

export default function TimerRing({ fraction, rest, paused, children }: TimerRingProps) {
  const clamped = Math.min(1, Math.max(0, fraction));
  return (
    <div className="timer-ring relative aspect-square w-[var(--ring-w)] shrink-0">
      <svg viewBox={`0 0 ${VIEW} ${VIEW}`} className="h-full w-full -rotate-90" aria-hidden>
        <circle cx={VIEW / 2} cy={VIEW / 2} r={RADIUS} fill="none" strokeWidth={STROKE} className="stroke-line" />
        {clamped > 0 && (
          <circle
            data-testid="ring-arc"
            cx={VIEW / 2}
            cy={VIEW / 2}
            r={RADIUS}
            fill="none"
            strokeWidth={STROKE}
            strokeLinecap="round"
            strokeDasharray={CIRCUMFERENCE}
            strokeDashoffset={CIRCUMFERENCE * (1 - clamped)}
            className={`transition-[stroke-dashoffset] duration-300 ease-linear ${arcTone(rest, paused)}`}
          />
        )}
      </svg>
      <div className="absolute inset-0 flex flex-col items-center justify-center">{children}</div>
    </div>
  );
}
