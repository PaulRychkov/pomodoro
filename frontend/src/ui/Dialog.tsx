import { useEffect, useRef, type ReactNode } from "react";
import { useBack } from "../back";

interface DialogProps {
  title: string;
  onClose: () => void;
  testId?: string;
  question?: string;
  children: ReactNode;
}

export default function Dialog({ title, onClose, testId, question, children }: DialogProps) {
  const panel = useRef<HTMLDivElement>(null);
  useBack(true, onClose);
  useEffect(() => panel.current?.focus(), []);
  return (
    <div className="fixed inset-x-0 bottom-0 top-chrome z-50 flex items-center justify-center p-4" data-testid={testId} data-question={question}>
      <div className="absolute inset-0 animate-fade-in bg-ink/40" onClick={onClose} aria-hidden />
      <div
        ref={panel}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className="relative w-full max-w-sm animate-fade-in rounded-pop bg-surface p-6 shadow-float outline-none"
      >
        <h2 className="text-title font-semibold">{title}</h2>
        {children}
      </div>
    </div>
  );
}
