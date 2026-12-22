import { TriangleAlert } from "lucide-react";
import { useApp } from "../model/AppModel";

export default function ActionError() {
  const { actionError, dismissActionError } = useApp();
  if (!actionError) return null;
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-[calc(theme(spacing.nav)+env(safe-area-inset-bottom,0px)+12px)] z-50 flex justify-center px-4 wide:bottom-6">
      <div
        data-testid="app-error"
        role="alert"
        className="pointer-events-auto flex w-full max-w-md animate-toast-in items-center gap-3 rounded-pop bg-ink py-2 pl-4 pr-2 text-white shadow-float"
      >
        <TriangleAlert size={20} aria-hidden className="shrink-0 text-danger" />
        <p className="min-w-0 flex-1 break-words py-1 text-sub">{actionError}</p>
        <button type="button" onClick={dismissActionError} className="focus-ring min-h-11 shrink-0 rounded-ctl px-3 text-sub font-medium text-light">
          Скрыть
        </button>
      </div>
    </div>
  );
}
