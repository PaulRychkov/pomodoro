import { X } from "lucide-react";
import { useState } from "react";
import { useApp } from "../model/AppModel";
import { fmtClock } from "../time";
import type { SlotPatch } from "../types";
import Button from "../ui/Button";
import { FieldRow, TextInput } from "../ui/Fields";
import Section from "../ui/Section";
import Surface from "../ui/Surface";
import MinutesField from "./MinutesField";
import type { SlotView } from "./slotView";
import TaskTree from "./TaskTree";

interface SlotEditorProps {
  view: SlotView;
  onClose: () => void;
}

function titleOf(view: SlotView): string {
  const { slot } = view;
  const range = slot.start_minutes != null && slot.end_minutes != null ? ` · ${fmtClock(slot.start_minutes)}–${fmtClock(slot.end_minutes)}` : "";
  return `Помидор ${slot.idx + 1}${range}`;
}

function LabelField({ initial, onSubmit }: { initial: string; onSubmit: (label: string) => void }) {
  const [label, setLabel] = useState(initial);
  const submit = () => {
    const text = label.trim();
    if (text) onSubmit(text);
  };
  return (
    <div className="flex items-center gap-2 p-3">
      <TextInput
        data-testid="picker-label-input"
        aria-label="Своя метка"
        placeholder="Своя метка"
        value={label}
        onChange={(e) => setLabel(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") submit();
        }}
      />
      <Button data-testid="picker-label-ok" variant="tonal" disabled={!label.trim()} onClick={submit}>
        Готово
      </Button>
    </div>
  );
}

export default function SlotEditor({ view, onClose }: SlotEditorProps) {
  const { plan } = useApp();
  const { slot } = view;
  const patch = (p: SlotPatch) => plan.patchSlot(slot.idx, p);
  const pick = (p: SlotPatch) => {
    onClose();
    void patch(p);
  };
  return (
    <Surface title={titleOf(view)} onClose={onClose}>
      <div data-testid="slot-editor" className="pb-4">
        <Section title="Длительность">
          <FieldRow label="Помидор, мин" hint={view.focusLock}>
            <MinutesField testId="slot-focus" label="Длительность помидора, мин" value={slot.focus_minutes} disabled={view.focusLock != null} onCommit={(n) => void patch({ focus_minutes: n })} />
          </FieldRow>
          <FieldRow label="Перерыв после, мин" hint={view.breakLock}>
            <MinutesField testId="slot-break" label="Перерыв после помидора, мин" value={slot.break_minutes} disabled={view.breakLock != null} onCommit={(n) => void patch({ break_minutes: n })} />
          </FieldRow>
        </Section>
        {slot.done ? (
          <Section title="Что делаем" hint="Помидор уже выполнен — задачу не изменить." bare>{null}</Section>
        ) : (
          <Section title="Что делаем" bare>
            <div data-testid="task-picker" className="card mx-4 wide:mx-6">
              <LabelField initial={slot.label ?? ""} onSubmit={(label) => pick({ label })} />
              <div className="border-b border-line px-3 pb-3">
                <Button data-testid="picker-clear" variant="danger" icon={X} onClick={() => pick({ clear_binding: true })}>
                  Очистить слот
                </Button>
              </div>
              <TaskTree tree={plan.tree} onPick={pick} />
            </div>
          </Section>
        )}
      </div>
    </Surface>
  );
}
