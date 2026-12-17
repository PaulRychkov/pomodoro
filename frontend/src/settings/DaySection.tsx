import { Plus, Trash2, TriangleAlert } from "lucide-react";
import { useState } from "react";
import Button, { IconButton } from "../ui/Button";
import { FieldRow, NumberField, TimeField } from "../ui/Fields";
import Row, { RowList } from "../ui/Row";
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
        <li data-testid="settings-day-error" role="alert" className="flex items-start gap-2 bg-surface px-4 py-2 text-sub wide:px-6">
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
      hint="Блок — сколько помидоров подряд до длинного перерыва. Внутри блока перерывы короткие. Число помидоров в дне задают границы дня."
      bare
    >
      <RowList data-testid="set-blocks">
        {form.day_blocks.map((size, i) => (
          <Row key={i} data-testid="set-block-item" data-index={i}>
            <span className="min-w-0 flex-1 text-body wide:text-sub">Блок {i + 1}</span>
            <NumberField testId="set-block" index={i} label={`Помидоров в блоке ${i + 1}`} min={1} max={16} value={size} onChange={(v) => setBlock(i, v)} className="w-16" />
            <IconButton
              data-testid="set-block-remove"
              data-index={i}
              icon={Trash2}
              label="Удалить блок"
              disabled={form.day_blocks.length <= 1}
              onClick={() => change((s) => ({ ...s, day_blocks: s.day_blocks.filter((_, j) => j !== i) }))}
            />
          </Row>
        ))}
        <Row>
          <Button
            data-testid="set-block-add"
            icon={Plus}
            className="-ml-4"
            disabled={form.day_blocks.length >= MAX_BLOCKS}
            onClick={() => change((s) => ({ ...s, day_blocks: [...s.day_blocks, NEW_BLOCK_SIZE] }))}
          >
            Добавить блок
          </Button>
        </Row>
      </RowList>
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
        hint="Помидоры раскладываются только внутри этих границ. Задачи с фиксированным временем и помидорами — окна (например, «Работа»): остальным задачам достаётся оставшаяся доля помидоров окна. События без помидоров вырезаются из дня."
      >
        <DayBounds
          start={form.day_start_minutes ?? DEFAULT_DAY_START}
          end={form.day_end_minutes ?? DEFAULT_DAY_END}
          onChange={(start, end) => patch({ day_start_minutes: start, day_end_minutes: end }, true)}
        />
        <FieldRow label="Доля помидоров задаче окна" hint="остальное — другим задачам, поровну">
          <NumberField testId="set-share" label="Доля помидоров задаче окна" min={0} max={100} value={form.window_share_percent} onChange={(v) => patch({ window_share_percent: v }, true)} />
          <span className="w-8 text-sub text-muted">%</span>
        </FieldRow>
      </Section>
      <Blocks />
    </>
  );
}
