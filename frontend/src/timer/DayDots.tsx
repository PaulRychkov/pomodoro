interface DayDotsProps {
  blocks: number[];
  completed: number;
  focusActive: boolean;
}

function dotLook(state: "done" | "current" | "pending"): string {
  if (state === "done") return "bg-bright";
  if (state === "current") return "border-2 border-bright bg-tint";
  return "bg-line";
}

export default function DayDots({ blocks, completed, focusActive }: DayDotsProps) {
  let offset = 0;
  return (
    <div data-testid="day-progress" className="flex w-full items-center gap-2">
      {(blocks ?? []).map((size, blockIdx) => {
        const start = offset;
        offset += size;
        return (
          <div key={blockIdx} data-testid="day-block" data-size={size} className="flex items-center gap-[3px]" style={{ flex: `${size} 1 0` }}>
            {Array.from({ length: size }, (_, i) => {
              const idx = start + i;
              const dotState = idx < completed ? "done" : focusActive && idx === completed ? "current" : "pending";
              return (
                <span
                  key={i}
                  data-testid="day-dot"
                  data-idx={idx}
                  data-state={dotState}
                  className={`h-2 min-w-[3px] flex-1 rounded-full ${dotLook(dotState)}`}
                />
              );
            })}
          </div>
        );
      })}
    </div>
  );
}
