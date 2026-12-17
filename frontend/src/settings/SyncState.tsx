import { useEffect, useState } from "react";
import { api, isDesktop } from "../api";
import type { SyncStatus } from "../types";
import Row from "../ui/Row";

const SYNC_POLL_MS = 5000;
const FIRST_VALID_YEAR = 2000;

function describe(status: SyncStatus): string {
  const at = new Date(status.last_ok);
  const last =
    at.getFullYear() > FIRST_VALID_YEAR
      ? at.toLocaleString("ru-RU", { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" })
      : "";
  if (status.last_error) {
    return `Нет связи с сервером${last && `, последний обмен ${last}`}. Всё работает и сохраняется на ноутбуке, отправится само.`;
  }
  return last ? `Обмен с сервером: ${last}` : "Первый обмен с сервером ещё не закончился";
}

export default function SyncState() {
  const [status, setStatus] = useState<SyncStatus | null>(null);
  useEffect(() => {
    if (!isDesktop) return;
    const read = () => void api.getSyncStatus().then(setStatus).catch(() => undefined);
    read();
    const id = window.setInterval(read, SYNC_POLL_MS);
    return () => window.clearInterval(id);
  }, []);
  if (!status) return null;
  return (
    <Row tall>
      <p data-testid="sync-state" data-ok={!status.last_error} title={status.last_error || status.url} className="py-1 text-sub text-muted">
        {describe(status)}
      </p>
    </Row>
  );
}
