import { useEffect } from "react";
import { androidHost, exitCompletely, turnOffPomodoros, type CloseQuestion } from "../lifecycle";

const kept = androidHost
  ? "Синхронизация помидоров, плана и настроек продолжится в фоне"
  : "Учёт активности продолжится в фоне";

export default function CloseDialog({ question, onDone }: { question: CloseQuestion; onDone: (error?: string) => void }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onDone();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onDone]);

  const run = (p: Promise<void>) => p.then(() => onDone()).catch((e) => onDone(String(e)));

  return (
    <div
      data-testid="close-dialog"
      data-question={question}
      className="fixed inset-0 z-50 flex items-center justify-center bg-ink/40 p-4"
      onClick={() => onDone()}
    >
      <div role="dialog" aria-modal="true" className="w-full max-w-sm rounded-2xl bg-surface p-5 shadow-lg" onClick={(e) => e.stopPropagation()}>
        <h2 className="text-base font-semibold">{question === "close" ? "Выключить помидоры?" : "Выключить полностью?"}</h2>
        <p className="mt-2 text-sm text-muted">
          {question === "close"
            ? `Помидоры и плашка не появятся, пока не откроешь приложение снова. ${kept}.`
            : "Не будет ни помидоров, ни плашки, ни сбора данных, пока не откроешь приложение снова."}
        </p>
        <div className="mt-5 flex flex-col gap-2">
          {question === "close" && (
            <button
              data-testid="close-turn-off"
              className="rounded-xl bg-primary px-4 py-2.5 text-sm font-medium text-white hover:bg-primary-dark"
              onClick={() => run(turnOffPomodoros())}
            >
              Выключить помидоры
            </button>
          )}
          <button
            data-testid="close-exit"
            className="rounded-xl border border-danger px-4 py-2.5 text-sm font-medium text-danger hover:bg-danger hover:text-white"
            onClick={() => run(exitCompletely())}
          >
            Выключить полностью
          </button>
          <button
            data-testid="close-cancel"
            className="rounded-xl px-4 py-2.5 text-sm text-muted hover:bg-canvas"
            onClick={() => onDone()}
          >
            Отмена
          </button>
        </div>
      </div>
    </div>
  );
}
