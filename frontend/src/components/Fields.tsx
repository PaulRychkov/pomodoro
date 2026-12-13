import { useEffect, useState, type ReactNode } from "react";
import { fmtClock, parseClock } from "../time";

export function Toggle({
  checked,
  onChange,
  label,
  hint,
  testid,
}: {
  checked: boolean;
  onChange: (v: boolean) => void;
  label: string;
  hint?: string;
  testid: string;
}) {
  return (
    <label className="flex cursor-pointer items-center justify-between gap-4 py-1">
      <span className="min-w-0">
        <span className="block text-sm">{label}</span>
        {hint && <span className="block text-xs text-muted">{hint}</span>}
      </span>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        data-testid={testid}
        data-checked={checked}
        onClick={() => onChange(!checked)}
        className={"relative h-6 w-11 shrink-0 rounded-full transition " + (checked ? "bg-primary" : "bg-slate-300")}
      >
        <span
          className={
            "absolute top-0.5 h-5 w-5 rounded-full bg-white shadow transition-all " + (checked ? "left-[22px]" : "left-0.5")
          }
        />
      </button>
    </label>
  );
}

export function NumberInput({
  value,
  min,
  max,
  onChange,
  testid,
  index,
  className,
}: {
  value: number;
  min: number;
  max: number;
  onChange: (v: number) => void;
  testid: string;
  index?: number;
  className: string;
}) {
  const [text, setText] = useState(String(value));
  const parse = (t: string) => {
    const n = Number(t);
    return t.trim() !== "" && Number.isInteger(n) && n >= min && n <= max ? n : null;
  };
  const invalid = parse(text) == null;

  useEffect(() => {
    setText((t) => (Number(t) === value && t.trim() !== "" ? t : String(value)));
  }, [value]);

  return (
    <input
      type="number"
      data-testid={testid}
      data-index={index}
      aria-invalid={invalid ? true : undefined}
      title={invalid ? `Число от ${min} до ${max}` : undefined}
      min={min}
      max={max}
      className={className + (invalid ? " text-danger" : "")}
      value={text}
      onChange={(e) => {
        setText(e.target.value);
        const n = parse(e.target.value);
        if (n != null && n !== value) onChange(n);
      }}
      onBlur={() => invalid && setText(String(value))}
    />
  );
}

export function NumberRow({
  label,
  hint,
  unit,
  children,
}: {
  label: string;
  hint?: string;
  unit: string;
  children: ReactNode;
}) {
  return (
    <label className="flex items-center justify-between gap-4 py-1">
      <span className="min-w-0">
        <span className="block text-sm">{label}</span>
        {hint && <span className="block text-xs text-muted">{hint}</span>}
      </span>
      <div className="flex shrink-0 items-center gap-2">
        {children}
        <span className="w-8 text-xs text-muted">{unit}</span>
      </div>
    </label>
  );
}

export function TimeInput({
  value,
  onChange,
  label,
  testid,
  invalid,
}: {
  value: number;
  onChange: (minutes: number) => void;
  label: string;
  testid: string;
  invalid?: boolean;
}) {
  const shown = fmtClock(Math.min(value, 1439));
  const [text, setText] = useState(shown);

  useEffect(() => {
    setText((t) => (parseClock(t) === Math.min(value, 1439) ? t : shown));
  }, [value, shown]);

  return (
    <label className="flex items-center justify-between gap-4 py-1">
      <span className="text-sm">{label}</span>
      <input
        type="time"
        data-testid={testid}
        aria-invalid={invalid ? true : undefined}
        className={
          "w-36 rounded-xl border px-2.5 py-1.5 text-right text-sm outline-none focus:border-primary " +
          (invalid ? "border-danger" : "border-slate-200")
        }
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          const m = parseClock(e.target.value);
          if (m != null) onChange(m);
        }}
      />
    </label>
  );
}

export function SliderRow({
  label,
  shown,
  value,
  min,
  max,
  step,
  onChange,
  testid,
}: {
  label: string;
  shown: string;
  value: number;
  min: number;
  max: number;
  step: number;
  onChange: (v: number) => void;
  testid: string;
}) {
  return (
    <label className="block py-1">
      <div className="mb-1 flex justify-between text-sm">
        <span>{label}</span>
        <span className="text-muted">{shown}</span>
      </div>
      <input
        type="range"
        min={min}
        max={max}
        step={step}
        className="w-full accent-primary"
        data-testid={testid}
        value={value}
        onChange={(e) => onChange(Number(e.target.value))}
      />
    </label>
  );
}
