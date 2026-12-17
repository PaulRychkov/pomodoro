import { ArrowLeft, Minus, PictureInPicture2, Settings, Timer, X } from "lucide-react";
import { api, isDesktop } from "../api";
import { useWide } from "../hooks/useMedia";
import { useApp } from "../model/AppModel";
import { IconButton } from "../ui/Button";

const TITLE = "Помидор";

function Home() {
  const wide = useWide();
  const { nav } = useApp();
  if (!wide) {
    return (
      <span className="flex min-w-0 items-center gap-2 px-2 text-sub font-semibold">
        <Timer size={18} aria-hidden className="shrink-0 text-accent" />
        <span className="truncate">{TITLE}</span>
      </span>
    );
  }
  const Icon = nav.settingsOpen ? ArrowLeft : Timer;
  return (
    <button
      type="button"
      data-testid="nav-timer"
      onClick={nav.closeSettings}
      className="no-drag focus-ring press flex h-9 min-w-0 items-center gap-2 rounded-ctl px-2 text-sub font-semibold"
    >
      <Icon size={18} aria-hidden className="shrink-0 text-accent" />
      <span className="truncate">{nav.settingsOpen ? "Таймер" : TITLE}</span>
    </button>
  );
}

export default function TitleBar() {
  const { state, nav, lifecycle, act } = useApp();
  return (
    <header className="draggable relative z-40 flex h-10 shrink-0 select-none items-center gap-1 border-b border-line bg-surface pl-2 pr-1">
      <Home />
      <div className="min-w-0 flex-1 self-stretch" />
      <div className="no-drag flex shrink-0 items-center">
        <IconButton dense icon={Settings} label="Настройки" active={nav.settingsOpen} data-testid="nav-settings" onClick={() => nav.openSettings()} />
        {isDesktop && (
          <>
            <IconButton
              dense
              icon={PictureInPicture2}
              label="Свернуть в оверлей поверх всех окон"
              disabled={state.phase === "idle"}
              data-testid="btn-overlay"
              onClick={() => act(api.enterOverlay())}
            />
            <IconButton dense icon={Minus} label="Свернуть" data-testid="btn-minimise" onClick={() => void api.minimise()} />
            <IconButton
              dense
              icon={X}
              label={lifecycle.selfRestore ? "Закрыть окно: таймер и учёт активности продолжат работать" : "Закрыть"}
              data-testid="btn-close"
              onClick={lifecycle.close}
            />
          </>
        )}
      </div>
    </header>
  );
}
