interface TabStripProps<T extends string> {
  label: string;
  value: T;
  options: { value: T; title: string; testId?: string }[];
  onChange: (value: T) => void;
}

export default function TabStrip<T extends string>({ label, value, options, onChange }: TabStripProps<T>) {
  return (
    <div role="tablist" aria-label={label} className="flex shrink-0 gap-2 border-b border-line bg-surface px-4 wide:px-6">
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
            className={`focus-ring press -mb-px min-h-11 border-b-2 px-3 text-sub ${
              chosen ? "border-accent font-semibold text-ink" : "border-transparent text-soft"
            }`}
          >
            {option.title}
          </button>
        );
      })}
    </div>
  );
}
