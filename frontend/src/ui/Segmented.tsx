interface SegmentedProps<T extends string> {
  label: string;
  value: T;
  options: { value: T; title: string; testId?: string }[];
  onChange: (value: T) => void;
}

export default function Segmented<T extends string>({ label, value, options, onChange }: SegmentedProps<T>) {
  return (
    <div role="tablist" aria-label={label} className="flex gap-1 rounded-ctl bg-fill p-1">
      {options.map((option) => {
        const chosen = option.value === value;
        return (
          <button
            key={option.value}
            type="button"
            role="tab"
            data-testid={option.testId}
            aria-selected={chosen}
            onClick={() => onChange(option.value)}
            className={`focus-ring min-h-11 min-w-0 flex-1 truncate rounded-[10px] px-3 text-sub transition-colors duration-100 wide:min-h-9 ${
              chosen ? "bg-surface font-semibold text-ink shadow-card" : "text-soft hover:bg-pressed active:bg-pressed"
            }`}
          >
            {option.title}
          </button>
        );
      })}
    </div>
  );
}
