import { RefreshCw, Settings } from "lucide-react";
import { androidHost } from "../lifecycle";
import { IconButton } from "../ui/Button";

interface AppBarProps {
  title: string;
  onSettings: () => void;
}

export default function AppBar({ title, onSettings }: AppBarProps) {
  return (
    <header className="shrink-0 bg-canvas pt-safe">
      <div className="flex min-h-bar items-center gap-1 pl-5 pr-2">
        <h1 className="min-w-0 flex-1 truncate text-title font-semibold">{title}</h1>
        {androidHost && (
          <IconButton icon={RefreshCw} label="Синхронизация" quiet data-testid="btn-sync" onClick={() => androidHost?.openSync()} />
        )}
        <IconButton icon={Settings} label="Настройки" quiet data-testid="nav-settings" onClick={onSettings} />
      </div>
    </header>
  );
}
