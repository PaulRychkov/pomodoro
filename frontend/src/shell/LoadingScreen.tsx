import { Minus, Power, X } from "lucide-react";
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
  return (
    <div data-testid="app-loading" className="draggable relative flex h-full flex-col items-center justify-center gap-4 px-6 text-center">
      {dialog}
      {isDesktop && (
        <div className="no-drag absolute right-1 top-1 flex">
          <IconButton dense icon={Minus} label="Свернуть" onClick={() => void api.minimise()} />
          <IconButton dense icon={X} label="Закрыть" data-testid="loading-close" onClick={lifecycle.close} />
        </div>
      )}
      {startupError !== null ? (
        <div className="max-w-sm">
          <p className="text-body">Ядро приложения запускается...</p>
          {startupError && <p className="mt-2 break-words text-sub text-muted">{startupError}</p>}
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
