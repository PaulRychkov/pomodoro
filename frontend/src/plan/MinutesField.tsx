import { useEffect, useRef, useState } from "react";

const TYPING_MS = 500;
const MAX_MINUTES = 240;

interface MinutesFieldProps {
  testId: string;
  value: number | null;
  disabled: boolean;
  label: string;
  onCommit: (minutes: number) => void;
}

export default function MinutesField({ testId, value, disabled, label, onCommit }: MinutesFieldProps) {
  const shown = value == null ? "" : String(value);
  const [text, setText] = useState(shown);
  const pending = useRef<string | null>(null);
  const timer = useRef(0);
  const commitRef = useRef(onCommit);
  commitRef.current = onCommit;

  useEffect(() => {
    setText(shown);
  }, [shown]);

  const flush = () => {
    window.clearTimeout(timer.current);
    const raw = pending.current;
    pending.current = null;
    if (raw === null) return;
    const trimmed = raw.trim();
    if (trimmed === "") {
      commitRef.current(-1);
      return;
    }
    const n = Number(trimmed);
    if (Number.isInteger(n) && n >= 1 && n <= MAX_MINUTES) {
      if (String(n) !== shown) commitRef.current(n);
      return;
    }
    setText(shown);
  };

  const flushRef = useRef(flush);
  flushRef.current = flush;
  useEffect(() => () => flushRef.current(), []);

  return (
    <input
      type="number"
      inputMode="numeric"
      data-testid={testId}
      aria-label={label}
      min={1}
      max={MAX_MINUTES}
      disabled={disabled}
      value={text}
      onChange={(e) => {
        setText(e.target.value);
        pending.current = e.target.value;
        window.clearTimeout(timer.current);
        timer.current = window.setTimeout(flush, TYPING_MS);
      }}
      onBlur={flush}
      onKeyDown={(e) => {
        if (e.key === "Enter") flush();
      }}
      className="focus-ring h-12 w-20 rounded-ctl border border-muted bg-surface px-3 text-right text-body outline-none focus:border-accent disabled:border-line disabled:bg-fill disabled:text-muted wide:h-9 wide:text-sub"
    />
  );
}
