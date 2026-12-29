import { groupTitle, isWindowSlot, slotTitle, type PlanGroup } from "../model/planGroups";
import { RowList } from "../ui/Row";
import PlanRow from "./PlanRow";
import type { SlotView } from "./slotView";

function repeatsAbove(view: SlotView, above: SlotView | undefined): boolean {
  const current = view.isActive && !view.slot.done;
  return !current && above !== undefined && slotTitle(above.slot) === slotTitle(view.slot);
}

interface PlanGroupViewProps {
  group: PlanGroup;
  views: SlotView[];
  onOpen: (idx: number) => void;
}

export default function PlanGroupView({ group, views, onOpen }: PlanGroupViewProps) {
  const total = group.slots.length;
  const hasWindow = Boolean(group.windowTitle || group.windowId);
  const windowCount = hasWindow ? group.slots.filter((s) => isWindowSlot(s, group)).length : 0;
  const showCounter = group.kind === "period" && hasWindow;
  return (
    <div
      data-testid="plan-group"
      data-kind={group.kind}
      data-window-id={group.windowId ?? ""}
      data-period-start={group.start ?? ""}
      data-period-end={group.end ?? ""}
      data-count={total}
      className="pt-5 first:pt-3"
    >
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 px-5 pb-2 wide:px-7">
        <p data-testid="plan-group-title" className={`text-sub font-semibold ${group.kind === "overflow" ? "text-muted" : "text-ink"}`}>
          {groupTitle(group)}
        </p>
        {showCounter && (
          <p data-testid="plan-window-counter" data-window-count={windowCount} data-other-count={total - windowCount} className="text-cap text-muted">
            {group.windowTitle || "Окно"} {windowCount} из {total} · другие {total - windowCount}
          </p>
        )}
      </div>
      <RowList>
        {views.map((view, at) => (
          <PlanRow key={view.slot.idx} view={view} repeated={repeatsAbove(view, views[at - 1])} onOpen={() => onOpen(view.slot.idx)} />
        ))}
      </RowList>
    </div>
  );
}
