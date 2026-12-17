import { Power, X } from "lucide-react";
import { androidHost, hasLifecycle, type LifecycleControl } from "../lifecycle";
import Button from "../ui/Button";
import { SwitchRow } from "../ui/Fields";
import Row from "../ui/Row";
import Section from "../ui/Section";
import SyncState from "./SyncState";

export default function AppSection({ lifecycle }: { lifecycle: LifecycleControl }) {
  if (!hasLifecycle) return null;
  const { selfRestore, change, ask, close } = lifecycle;
  const closing = androidHost ? "смахнуть или закрыть приложение" : "нажать крестик";
  return (
    <Section id="app-section" testId="app-section" title="Приложение">
      <SwitchRow
        testId="no-self-restore"
        label="Не самовосстанавливать помидоры"
        hint={
          selfRestore
            ? `Сейчас приложение работает всегда: если ${closing}, таймер и плашка останутся, а если его выгрузить, оно включится само.`
            : `Если ${closing}, появится вопрос. После подтверждения помидоров и плашки не будет, а данные продолжат собираться.`
        }
        checked={!selfRestore}
        onChange={(v) => change(!v)}
      />
      <Row tall>
        <div className="-ml-4 flex flex-wrap gap-1 wide:-ml-6">
          {androidHost && (
            <Button data-testid="app-close" icon={X} onClick={close}>
              Закрыть
            </Button>
          )}
          <Button data-testid="app-exit" variant="danger" icon={Power} onClick={() => ask("exit")}>
            Выключить полностью
          </Button>
        </div>
      </Row>
      <SyncState />
    </Section>
  );
}
