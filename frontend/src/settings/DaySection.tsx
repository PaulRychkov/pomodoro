import { Plus, Trash2, TriangleAlert } from "lucide-react";
import { useState } from "react";
import Button, { IconButton } from "../ui/Button";
import { FieldRow, NumberField, TimeField } from "../ui/Fields";
import Section from "../ui/Section";
import { useForm } from "./FormContext";

const DEFAULT_DAY_START = 360;
const DEFAULT_DAY_END = 1200;
const MIN_DAY_MINUTES = 30;
const MAX_BLOCKS = 24;
const NEW_BLOCK_SIZE = 4;

function DayBounds({ start, end, onChange }: { start: number; end: number; onChange: (start: number, end: number) => void }) {
  const [draft, setDraft] = useState<{ start: number; end: number } | null>(null);
  const shown = draft ?? { start, end };
  const error = shown.end - shown.start < MIN_DAY_MINUTES;
  const edit = (next: { start: number; end: number }) => {
    if (next.end - next.start < MIN_DAY_MINUTES) {
      setDraft(next);
      return;
    }
    setDraft(null);
    onChange(next.start, next.end);
  };
  return (
    <>
      <TimeField testId="set-day-start" label="Начало дня" value={shown.start} invalid={error} onChange={(v) => edit({ ...shown, start: v })} />
      <TimeField testId="set-day-end" label="Конец дня" value={shown.end} invalid={error} onChange={(v) => edit({ ...shown, end: v })} />
      {error && (
        <li data-testid="settings-day-error" role="alert" className="flex items-start gap-2 bg-danger/5 px-4 py-3 text-sub">
          <TriangleAlert size={18} aria-hidden className="mt-0.5 shrink-0 text-danger" />
          <span>Конец дня должен быть минимум на 30 минут позже начала. Пока сохранены прежние границы.</span>
        </li>
      )}
    </>
  );
}

function Blocks() {
  const { form, change } = useForm();
  const setBlock = (i: number, v: number) => change((s) => ({ ...s, day_blocks: s.day_blocks.map((b, j) => (j === i ? v : b)) }), true);
  return (
    <Section
      id="blocks-section"
      title="Блоки дня"
      hint="Блок — сколько помидоров подряд до длинного перерыва. Число помидоров в дне задают границы дня."
      bare
    >
      <ul data-testid="set-blocks" className="card mx-4 grid grid-cols-2 gap-2 p-3 wide:mx-6 wide:grid-cols-4">
        {form.day_blocks.map((size, i) => (
          <li key={i} data-testid="set-block-item" data-index={i} className="flex flex-col gap-1 rounded-ctl bg-fill p-2">
            <span className="px-1 text-cap text-muted">Блок {i + 1}</span>
            <div className="flex items-center gap-1">
              <NumberField
                testId="set-block"
                index={i}
                label={`Помидоров в блоке ${i + 1}`}
                min={1}
                max={16}
                value={size}
                onChange={(v) => setBlock(i, v)}
                className="w-full min-w-0 flex-1"
              />
              <IconButton
                data-testid="set-block-remove"
                data-index={i}
                icon={Trash2}
                label="Удалить блок"
                quiet
                disabled={form.day_blocks.length <= 1}
                onClick={() => change((s) => ({ ...s, day_blocks: s.day_blocks.filter((_, j) => j !== i) }))}
              />
            </div>
          </li>
        ))}
        <li className="col-span-full">
          <Button
            data-testid="set-block-add"
            icon={Plus}
            disabled={form.day_blocks.length >= MAX_BLOCKS}
            onClick={() => change((s) => ({ ...s, day_blocks: [...s.day_blocks, NEW_BLOCK_SIZE] }))}
          >
            Добавить блок
          </Button>
        </li>
      </ul>
    </Section>
  );
}

export default function DaySection() {
  const { form, patch } = useForm();
  return (
    <>
      <Section
        id="day-section"
        title="День"
        hint="Помидоры раскладываются в этих границах. «Окно» — задача с фиксированным временем и помидорами, например «Работа»: остальным задачам достаётся оставшаяся доля её помидоров. События без помидоров вырезаются из дня."
      >
        <DayBounds
          start={form.day_start_minutes ?? DEFAULT_DAY_START}
          end={form.day_end_minutes ?? DEFAULT_DAY_END}
          onChange={(start, end) => patch({ day_start_minutes: start, day_end_minutes: end }, true)}
        />
        <FieldRow label="Доля задачи окна" hint="остальное — другим задачам поровну">
          <NumberField testId="set-share" label="Доля помидоров задаче окна" min={0} max={100} value={form.window_share_percent} onChange={(v) => patch({ window_share_percent: v }, true)} />
          <span className="w-8 text-sub text-muted">%</span>
        </FieldRow>
      </Section>
      <Blocks />
    </>
  );
}
