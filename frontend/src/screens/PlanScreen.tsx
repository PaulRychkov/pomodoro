import { ListRestart, TriangleAlert } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useWide } from "../hooks/useMedia";
import { useApp } from "../model/AppModel";
import { buildGroups } from "../model/planGroups";
import PlanGroupView from "../plan/PlanGroupView";
import SlotEditor from "../plan/SlotEditor";
import { buildSlotView } from "../plan/slotView";
import { countOf } from "../format";
import Button, { IconButton } from "../ui/Button";
import Notice from "../ui/Notice";

function revealCurrent(root: HTMLElement | null): boolean {
  const row = root?.querySelector<HTMLElement>('[data-active="true"]');
  const pane = row?.closest<HTMLElement>(".overflow-y-auto");
  if (!row || !pane) return false;
  const rowBox = row.getBoundingClientRect();
  const paneBox = pane.getBoundingClientRect();
  pane.scrollTop += rowBox.top - paneBox.top - (pane.clientHeight - rowBox.height) / 2;
  return true;
}

export default function PlanScreen() {
  const { state, remaining, plan, nav } = useApp();
  const wide = useWide();
  const [editing, setEditing] = useState<number | null>(null);
  const root = useRef<HTMLDivElement>(null);
  const revealed = useRef(false);
  const visible = wide ? nav.tab !== "journal" : nav.tab === "plan";

  useEffect(() => {
    if (!visible) {
      revealed.current = false;
      return;
    }
    if (plan.loaded && !revealed.current) revealed.current = revealCurrent(root.current);
  }, [visible, plan.loaded, plan.plan.length]);

  const groups = buildGroups(plan.plan);
  const viewOf = (idx: number) => {
    const slot = plan.plan.find((s) => s.idx === idx);
    return slot ? buildSlotView(slot, { state, remaining }) : null;
  };
  const editingView = editing == null ? null : viewOf(editing);
  const fitting = plan.plan.filter((s) => !s.overflow);
  const total = Math.max(state.day_total, fitting.length);
  const doneCount = plan.plan.filter((s) => s.done).length;
  const leftOut = plan.plan.filter((s) => s.overflow && !s.done).length;
  const share = total === 0 ? 0 : Math.min(100, Math.round((doneCount / total) * 100));
  return (
    <div ref={root} data-testid="plan" className="pb-6">
      <div className="card mx-4 mt-3 grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 py-2 pl-4 pr-2 wide:mx-6">
        <p data-testid="plan-summary" className="col-start-1 row-start-1 text-sub text-soft">
          {countOf(total, "помидор", "помидора", "помидоров")} · сделано {doneCount}
          {leftOut > 0 && ` · не влезли ${leftOut}`}
        </p>
        <div
          data-testid="plan-progress"
          className="col-start-1 row-start-2 h-1.5 overflow-hidden rounded-full bg-line wide:col-span-2 wide:mb-2 wide:mr-2"
          role="progressbar"
          aria-label="Сделано за день"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={share}
        >
          <div className="h-full rounded-full bg-bright transition-[width] duration-300" style={{ width: `${share}%` }} />
        </div>
        <IconButton
          data-testid="plan-refresh"
          icon={ListRestart}
          label="Пересчитать: перераспределить свободные слоты по задачам"
          disabled={plan.busy}
          onClick={plan.refresh}
          className="col-start-2 row-start-2 wide:row-start-1"
        />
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
