import { Minus, Power, Timer, X } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { api, isDesktop } from "../api";
import type { LifecycleControl } from "../lifecycle";
import Button, { IconButton } from "../ui/Button";
import Spinner from "../ui/Spinner";

const SPINNER_DELAY_MS = 600;

interface LoadingScreenProps {
  startupError: string | null;
  lifecycle: LifecycleControl;
  dialog: ReactNode;
}

export default function LoadingScreen({ startupError, lifecycle, dialog }: LoadingScreenProps) {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const id = window.setTimeout(() => setSlow(true), SPINNER_DELAY_MS);
    return () => window.clearTimeout(id);
  }, []);
  const failing = startupError !== null;
  const reply = /fetch|network|load failed/i.test(startupError ?? "") ? "нет ответа" : startupError;
  return (
    <div data-testid="app-loading" className="draggable relative flex h-full flex-col items-center justify-center gap-5 px-6 text-center">
      {dialog}
      {isDesktop && (
        <div className="no-drag absolute right-1 top-1 flex">
          <IconButton dense icon={Minus} label="Свернуть" onClick={() => void api.minimise()} />
          <IconButton dense icon={X} label="Закрыть" data-testid="loading-close" onClick={lifecycle.close} />
        </div>
      )}
      {(failing || slow) && (
        <span className="flex h-16 w-16 items-center justify-center rounded-pop bg-tint">
          <Timer size={32} aria-hidden className="text-accent" />
        </span>
      )}
      {failing ? (
        <div className="flex max-w-sm flex-col items-center gap-3">
          <p className="text-title font-semibold">Ядро приложения запускается</p>
          <Spinner label="Подключаюсь, это займёт несколько секунд" />
          {reply && <p className="break-words text-cap text-muted">Ответ ядра: {reply}</p>}
        </div>
      ) : (
        slow && <Spinner label="Загрузка…" />
      )}
      {isDesktop && (
        <Button data-testid="loading-exit" variant="danger" icon={Power} className="no-drag" onClick={() => lifecycle.ask("exit")}>
          Выключить полностью
        </Button>
      )}
    </div>
  );
}
