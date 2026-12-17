import { ChevronLeft } from "lucide-react";
import { useEffect, useRef, type ReactNode } from "react";
import { useBack } from "../back";
import Button, { IconButton } from "./Button";

interface SheetProps {
  title: string;
  onClose: () => void;
  onBack?: () => void;
  tall?: boolean;
  footer?: ReactNode;
  children: ReactNode;
}

export default function Sheet({ title, onClose, onBack, tall, footer, children }: SheetProps) {
  const panel = useRef<HTMLDivElement>(null);
  useBack(true, onBack ?? onClose);
  useEffect(() => panel.current?.focus(), []);
  return (
    <div className="fixed inset-x-0 bottom-0 top-chrome z-40 flex items-end justify-center wide:items-center">
      <div className="absolute inset-0 animate-fade-in bg-ink/40" onClick={onClose} aria-hidden />
      <div
        ref={panel}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className={`relative flex w-full max-w-[640px] animate-sheet-in flex-col rounded-t-sheet bg-surface shadow-float outline-none wide:rounded-sheet ${
          tall ? "max-h-tall wide:max-h-[min(640px,calc(100%-32px))]" : "max-h-sheet"
        }`}
      >
        <div className="mx-auto mt-2 h-1 w-8 shrink-0 rounded-full bg-mist wide:hidden" aria-hidden />
        <div className="flex shrink-0 items-center gap-1 pl-4 pr-2 wide:pl-6 wide:pt-2">
          {onBack && <IconButton icon={ChevronLeft} label="Назад" onClick={onBack} className="-ml-3" />}
          <h2 className="min-w-0 flex-1 truncate text-body font-semibold">{title}</h2>
          <Button onClick={onClose} data-testid="sheet-close">
            Закрыть
          </Button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain">{children}</div>
        {footer ? <div className="shrink-0 border-t border-line pb-safe">{footer}</div> : <div className="pb-safe pt-2" />}
      </div>
    </div>
  );
}
