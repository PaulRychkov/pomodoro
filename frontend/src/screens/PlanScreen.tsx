import { RefreshCw, TriangleAlert } from "lucide-react";
import { useState } from "react";
import { useApp } from "../model/AppModel";
import { buildGroups } from "../model/planGroups";
import PlanGroupView from "../plan/PlanGroupView";
import SlotEditor from "../plan/SlotEditor";
import { buildSlotView } from "../plan/slotView";
import { countOf } from "../format";
import Button from "../ui/Button";
import Notice from "../ui/Notice";

export default function PlanScreen() {
  const { state, remaining, plan } = useApp();
  const [editing, setEditing] = useState<number | null>(null);
  const groups = buildGroups(plan.plan);
  const viewOf = (idx: number) => {
    const slot = plan.plan.find((s) => s.idx === idx);
    return slot ? buildSlotView(slot, { state, remaining }) : null;
  };
  const editingView = editing == null ? null : viewOf(editing);
  const fitting = plan.plan.filter((s) => !s.overflow);
  const doneCount = fitting.filter((s) => s.done).length;
  const leftOut = plan.plan.length - fitting.length;
  return (
    <div data-testid="plan" className="pb-6">
      <div className="flex min-h-12 items-center justify-between gap-3 pl-4 pr-1 wide:pl-6 wide:pr-3">
        <p data-testid="plan-summary" className="text-sub text-muted">
          {countOf(fitting.length, "помидор", "помидора", "помидоров")} · сделано {doneCount}
          {leftOut > 0 && ` · не влезли ${leftOut}`}
        </p>
        <Button
          data-testid="plan-refresh"
          variant="text"
          icon={RefreshCw}
          disabled={plan.busy}
          title="Перераспределить свободные слоты по задачам"
          onClick={plan.refresh}
        >
          Пересчитать
        </Button>
      </div>
      {plan.error && (
        <Notice
          icon={TriangleAlert}
          tone="danger"
          testId="plan-error"
          action={
            <Button onClick={plan.dismissError}>
              Закрыть
            </Button>
          }
        >
          {plan.error}
        </Notice>
      )}
      {plan.loaded && plan.plan.length === 0 && (
        <div data-testid="plan-empty" className="px-6 py-12 text-center">
          <p className="text-body font-semibold">План на сегодня пуст</p>
          <p className="mx-auto max-w-xs pt-1 text-sub text-muted">Помидоры появятся, когда в планировщике будут задачи на сегодня.</p>
        </div>
      )}
      {groups.map((group) => (
        <PlanGroupView
          key={group.key}
          group={group}
          views={group.slots.map((s) => buildSlotView(s, { state, remaining }))}
          onOpen={setEditing}
        />
      ))}
      {editingView && <SlotEditor view={editingView} onClose={() => setEditing(null)} />}
    </div>
  );
}
