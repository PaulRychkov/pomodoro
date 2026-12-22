import { Save, Trash2, TriangleAlert } from "lucide-react";
import { useEffect, useState } from "react";
import { api } from "../api";
import ConfirmDialog from "../dialogs/ConfirmDialog";
import { countOf, errorText } from "../format";
import type { Preset, ScheduleEntry } from "../types";
import Button, { IconButton } from "../ui/Button";
import { SelectField, TextInput } from "../ui/Fields";
import Notice from "../ui/Notice";
import Row from "../ui/Row";
import Section from "../ui/Section";

const WEEKDAYS = ["Понедельник", "Вторник", "Среда", "Четверг", "Пятница", "Суббота", "Воскресенье"];
const SHOWN_SLOTS = 6;

function describe(preset: Preset): string {
  const lengths = preset.slots.slice(0, SHOWN_SLOTS).map((s) => `${s.focus_minutes}+${s.break_minutes}`);
  const more = preset.slots.length > SHOWN_SLOTS ? "…" : "";
  return `${countOf(preset.slots.length, "помидор", "помидора", "помидоров")} · ${lengths.join(", ")}${more}`;
}

export default function PresetsSection() {
  const [presets, setPresets] = useState<Preset[]>([]);
  const [schedule, setSchedule] = useState<ScheduleEntry[]>([]);
  const [newName, setNewName] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<string | null>(null);

  useEffect(() => {
    api.listPresets().then(setPresets).catch(() => undefined);
    api.getPresetSchedule().then(setSchedule).catch(() => undefined);
  }, []);

  const run = (action: Promise<unknown>) => action.then(() => setError(null)).catch((e) => setError(errorText(e)));

  const save = () => {
    const name = newName.trim();
    if (!name) return;
    run(
      api.savePreset(name).then((list) => {
        setPresets(list);
        setNewName("");
      }),
    );
  };

  const remove = (name: string) =>
    run(
      api.deletePreset(name).then((list) => {
        setPresets(list);
        return api.getPresetSchedule().then(setSchedule);
      }),
    );

  const assign = (weekday: number, presetName: string) => run(api.assignPreset(weekday, presetName).then(setSchedule));
  const assigned = (weekday: number) => schedule.find((s) => s.weekday === weekday)?.preset_name ?? "";

  return (
    <>
      <Section
        id="presets-section"
        testId="presets-section"
        title="Пресеты дня"
        hint="Пресет запоминает, сколько в дне помидоров и какой они длины. Закрепи пресет за днём недели, и план этого дня соберётся по нему."
      >
        <Row tall>
          <TextInput
            data-testid="preset-name"
            aria-label="Название пресета"
            placeholder="Название пресета"
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && save()}
          />
          <Button data-testid="preset-save" variant="tonal" icon={Save} disabled={!newName.trim()} onClick={save}>
            Сохранить
          </Button>
        </Row>
        {presets.map((p) => (
          <Row key={p.id} tall data-testid="preset-row" data-name={p.name}>
            <div className="min-w-0 flex-1">
              <span data-testid="preset-title" className="block truncate text-body wide:text-sub">
                {p.name}
              </span>
              <span className="block truncate text-sub text-muted wide:text-cap">{describe(p)}</span>
            </div>
            <IconButton data-testid="preset-delete" data-name={p.name} icon={Trash2} label="Удалить пресет" onClick={() => setDeleting(p.name)} />
          </Row>
        ))}
        {WEEKDAYS.map((label, i) => (
          <SelectField
            key={label}
            testId="preset-weekday"
            weekday={i + 1}
            label={label}
            value={assigned(i + 1)}
            onChange={(e) => assign(i + 1, e.target.value)}
          >
            <option value="">стандартный</option>
            {presets.map((p) => (
              <option key={p.id} value={p.name}>
                {p.name}
              </option>
            ))}
          </SelectField>
        ))}
        {error && (
          <li data-testid="preset-error" className="contents">
            <Notice icon={TriangleAlert} tone="danger">
              {error}
            </Notice>
          </li>
        )}
      </Section>
      {deleting !== null && (
        <ConfirmDialog
          title="Удалить пресет?"
          text={`Пресет «${deleting}» исчезнет, а дни недели, закреплённые за ним, вернутся к стандартному плану.`}
          confirmLabel="Удалить"
          onConfirm={() => remove(deleting)}
          onClose={() => setDeleting(null)}
        />
      )}
    </>
  );
}
