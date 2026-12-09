import { spentSectors, type UsefulPart } from "../useful";

interface TimerPieProps {
  size: number;
  fraction: number;
  color: string;
  spent?: UsefulPart[];
  plannedSeconds?: number;
}

export default function TimerPie({ size, fraction, color, spent = [], plannedSeconds = 0 }: TimerPieProps) {
  const clamped = Math.min(1, Math.max(0, fraction));
  const c = size / 2;
  const r = c - 2;
  const at = (turn: number) => [c + r * Math.sin(turn * 2 * Math.PI), c - r * Math.cos(turn * 2 * Math.PI)];
  const [endX, endY] = at(clamped);
  const largeArc = clamped > 0.5 ? 1 : 0;
  const sectors = spentSectors(spent, plannedSeconds, clamped);
  return (
    <svg width={size} height={size}>
      <circle cx={c} cy={c} r={r} fill={color} opacity={0.16} />
      {sectors.length > 0 && (
        <g data-testid="spent-sectors">
          {sectors.map(({ part, from, to }) => {
            const [x1, y1] = at(from);
            const [x2, y2] = at(to);
            const d =
              to - from >= 0.999
                ? `M ${c} ${c - r} A ${r} ${r} 0 1 1 ${c - 0.01} ${c - r} Z`
                : `M ${c} ${c} L ${x1} ${y1} A ${r} ${r} 0 ${to - from > 0.5 ? 1 : 0} 1 ${x2} ${y2} Z`;
            return (
              <path
                key={part.name}
                data-span={(to - from).toFixed(4)}
                d={d}
                fill={part.color}
                stroke="#FFFFFF"
                strokeWidth={1}
                strokeLinejoin="round"
              />
            );
          })}
        </g>
      )}
      {clamped >= 0.999 ? (
        <circle cx={c} cy={c} r={r} fill={color} />
      ) : clamped > 0.001 ? (
        <path d={`M ${c} ${c} L ${c} ${c - r} A ${r} ${r} 0 ${largeArc} 1 ${endX} ${endY} Z`} fill={color} />
      ) : null}
    </svg>
  );
}
