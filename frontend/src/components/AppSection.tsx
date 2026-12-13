import { AlertTriangle, CheckCircle2, HelpCircle, XCircle } from "lucide-react";
import { androidHost, hasLifecycle, useChecks, type LifecycleControl, type PhoneCheck } from "../lifecycle";

const card = "rounded-2xl bg-surface p-4 shadow-sm sm:p-5 lg:col-span-2";
const heading = "mb-3 text-sm font-semibold uppercase tracking-wide text-muted";

function CheckIcon({ state }: { state: PhoneCheck["state"] }) {
  if (state === "ok") return <CheckCircle2 size={18} className="mt-0.5 shrink-0 text-success" />;
  if (state === "missing") return <XCircle size={18} className="mt-0.5 shrink-0 text-danger" />;
  if (state === "warn") return <AlertTriangle size={18} className="mt-0.5 shrink-0 text-primary-dark" />;
  return <HelpCircle size={18} className="mt-0.5 shrink-0 text-muted" />;
}

function PhoneChecks() {
  const { checks, fix } = useChecks();
  if (checks.length === 0) return null;
  return (
    <section data-testid="checks-section" className={card}>
      <h2 className={heading}>Чтобы телефон не выключал приложение</h2>
      <div className="divide-y divide-slate-100">
        {checks.map((c) => (
          <div key={c.id} data-testid={"check-" + c.id} data-state={c.state} className="flex items-center justify-between gap-3 py-2.5">
            <div className="flex min-w-0 items-start gap-2.5">
              <CheckIcon state={c.state} />
              <div className="min-w-0">
                <div className="text-sm">{c.title}</div>
                <div className={"text-xs " + (c.state === "missing" ? "text-danger" : "text-muted")}>{c.detail}</div>
              </div>
            </div>
            {c.state !== "ok" && c.action && (
              <button
                className="shrink-0 rounded-xl border border-primary px-3 py-1.5 text-sm text-primary-dark hover:bg-primary/10"
                onClick={() => fix(c.id)}
              >
                {c.action}
              </button>
            )}
          </div>
        ))}
      </div>
    </section>
  );
}

export default function AppSection({ lifecycle }: { lifecycle: LifecycleControl }) {
  if (!hasLifecycle) return null;
  const { selfRestore, change, ask, close } = lifecycle;
  const closing = androidHost ? "смахнуть или закрыть приложение" : "нажать крестик";
  return (
    <>
      <PhoneChecks />
      <section data-testid="app-section" className={card}>
        <h2 className={heading}>Приложение</h2>
        <label className="flex cursor-pointer items-start gap-3">
          <input
            type="checkbox"
            data-testid="no-self-restore"
            className="mt-0.5 h-5 w-5 shrink-0 accent-primary"
            checked={!selfRestore}
            onChange={(e) => change(!e.target.checked)}
          />
          <span>
            <span className="block text-sm">Не самовосстанавливать помидоры</span>
            <span className="block text-xs text-muted">
              {selfRestore
                ? `Сейчас приложение работает всегда: если ${closing}, таймер и плашка останутся, а если его выгрузить, оно включится само.`
                : `Если ${closing}, появится вопрос. После подтверждения помидоров и плашки не будет, а данные продолжат собираться.`}
            </span>
          </span>
        </label>
        <div className="mt-4 flex flex-wrap gap-2">
          {androidHost && (
            <button
              data-testid="app-close"
              className="rounded-xl border border-slate-300 px-4 py-2 text-sm hover:border-primary hover:text-primary-dark"
              onClick={close}
            >
              Закрыть
            </button>
          )}
          <button
            data-testid="app-exit"
            className="rounded-xl border border-danger px-4 py-2 text-sm font-medium text-danger hover:bg-danger hover:text-white"
            onClick={() => ask("exit")}
          >
            Выключить полностью
          </button>
        </div>
      </section>
    </>
  );
}
