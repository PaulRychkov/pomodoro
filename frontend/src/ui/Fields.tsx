import { ChevronDown } from "lucide-react";
import { useEffect, useState, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes } from "react";
import { fmtClock, parseClock } from "../time";
import Row from "./Row";

const control =
  "focus-ring rounded-ctl border border-muted bg-surface px-3 text-body text-ink outline-none focus:border-accent aria-[invalid=true]:border-danger wide:text-sub";

export function TextInput({ className = "", ...rest }: InputHTMLAttributes<HTMLInputElement>) {
  return <input type="text" className={`${control} h-12 w-full wide:h-10 ${className}`} {...rest} />;
}

interface FieldRowProps {
  label: string;
  hint?: ReactNode;
  children: ReactNode;
  testId?: string;
}

export function FieldRow({ label, hint, children, testId }: FieldRowProps) {
  return (
    <Row tall data-testid={testId}>
      <label className="flex min-w-0 flex-1 items-center gap-3">
        <span className="min-w-0 flex-1">
          <span className="block text-body wide:text-sub">{label}</span>
          {hint && <span className="block text-sub text-muted wide:text-cap">{hint}</span>}
        </span>
        <span className="flex shrink-0 items-center gap-2">{children}</span>
      </label>
    </Row>
  );
}

interface SwitchRowProps {
  label: string;
  hint?: ReactNode;
  checked: boolean;
  onChange: (value: boolean) => void;
  testId: string;
}

export function SwitchRow({ label, hint, checked, onChange, testId }: SwitchRowProps) {
  return (
    <Row tall>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        data-testid={testId}
        data-checked={checked}
        onClick={() => onChange(!checked)}
        className="focus-ring press -ml-4 -mr-4 flex min-h-12 flex-1 items-center gap-4 py-1 pl-4 pr-4 text-left wide:-ml-6 wide:-mr-6 wide:pl-6 wide:pr-6"
      >
        <span className="min-w-0 flex-1">
          <span className="block text-body wide:text-sub">{label}</span>
          {hint && <span className="block text-sub text-muted wide:text-cap">{hint}</span>}
        </span>
        <span aria-hidden className={`relative h-6 w-11 shrink-0 rounded-full transition-colors duration-150 ${checked ? "bg-accent" : "bg-mist"}`}>
          <span
            className={`absolute top-0.5 h-5 w-5 rounded-full bg-white shadow-float transition-all duration-150 ${checked ? "left-[22px]" : "left-0.5"}`}
          />
        </span>
      </button>
    </Row>
  );
}

interface NumberFieldProps {
  value: number;
  min: number;
  max: number;
  onChange: (value: number) => void;
  testId: string;
  index?: number;
  label?: string;
  className?: string;
}

export function NumberField({ value, min, max, onChange, testId, index, label, className = "w-20" }: NumberFieldProps) {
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
      inputMode="numeric"
      data-testid={testId}
      data-index={index}
      aria-label={label}
      aria-invalid={invalid ? true : undefined}
      title={invalid ? `Число от ${min} до ${max}` : undefined}
      min={min}
      max={max}
      className={`${control} h-12 text-right wide:h-9 ${className}`}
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

interface TimeFieldProps {
  value: number;
  onChange: (minutes: number) => void;
  label: string;
  testId: string;
  invalid?: boolean;
}

export function TimeField({ value, onChange, label, testId, invalid }: TimeFieldProps) {
  const clamped = Math.min(value, 1439);
  const shown = fmtClock(clamped);
  const [text, setText] = useState(shown);

  useEffect(() => {
    setText((t) => (parseClock(t) === clamped ? t : shown));
  }, [clamped, shown]);

  return (
    <FieldRow label={label}>
      <input
        type="time"
        data-testid={testId}
        aria-invalid={invalid ? true : undefined}
        className={`${control} h-12 w-32 text-right wide:h-9`}
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          const m = parseClock(e.target.value);
          if (m != null) onChange(m);
        }}
      />
    </FieldRow>
  );
}

interface SliderFieldProps {
  label: string;
  shown: string;
  value: number;
  min: number;
  max: number;
  step: number;
  onChange: (value: number) => void;
  testId: string;
}

export function SliderField({ label, shown, value, min, max, step, onChange, testId }: SliderFieldProps) {
  return (
    <Row tall>
      <label className="block min-w-0 flex-1 py-1">
        <span className="flex justify-between text-body wide:text-sub">
          <span>{label}</span>
          <span className="text-muted">{shown}</span>
        </span>
        <input
          type="range"
          min={min}
          max={max}
          step={step}
          className="focus-ring mt-2 h-6 w-full accent-accent"
          data-testid={testId}
          value={value}
          onChange={(e) => onChange(Number(e.target.value))}
        />
      </label>
    </Row>
  );
}

interface SelectFieldProps extends SelectHTMLAttributes<HTMLSelectElement> {
  label: string;
  testId: string;
  weekday?: number;
}

export function SelectField({ label, testId, weekday, children, className = "", ...rest }: SelectFieldProps) {
  return (
    <FieldRow label={label}>
      <span className="relative block">
        <select
          data-testid={testId}
          data-weekday={weekday}
          className={`${control} h-12 w-44 appearance-none truncate pr-9 wide:h-9 ${className}`}
          {...rest}
        >
          {children}
        </select>
        <ChevronDown size={18} aria-hidden className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-muted" />
      </span>
    </FieldRow>
  );
}
