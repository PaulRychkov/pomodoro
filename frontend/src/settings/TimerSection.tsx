import { NumberField, FieldRow, SwitchRow } from "../ui/Fields";
import Section from "../ui/Section";
import { useForm } from "./FormContext";

const LENGTHS = [
  ["set-focus", "Фокус", "focus_duration_seconds"],
  ["set-short", "Короткий перерыв", "short_break_seconds"],
  ["set-long", "Длинный перерыв", "long_break_seconds"],
] as const;

export default function TimerSection() {
  const { form, patch } = useForm();
  return (
    <Section id="timer-section" title="Таймер">
      {LENGTHS.map(([testId, label, field]) => (
        <FieldRow key={field} label={label}>
          <NumberField
            testId={testId}
            label={label}
            min={1}
            max={180}
            value={Math.round(form[field] / 60)}
            onChange={(v) => patch({ [field]: v * 60 }, true)}
          />
          <span className="w-8 text-sub text-muted">мин</span>
        </FieldRow>
      ))}
      <SwitchRow
        testId="set-autostart-break"
        label="Перерыв стартует сам"
        hint="после каждого завершённого помидора"
        checked={form.auto_start_break}
        onChange={(v) => patch({ auto_start_break: v })}
      />
      <SwitchRow
        testId="set-autostart-focus"
        label="Фокус стартует сам"
        hint="сразу после перерыва"
        checked={form.auto_start_focus}
        onChange={(v) => patch({ auto_start_focus: v })}
      />
    </Section>
  );
}
