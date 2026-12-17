import { isDesktop } from "../api";
import { SliderField, SwitchRow } from "../ui/Fields";
import Section from "../ui/Section";
import { useForm } from "./FormContext";

const SIZES = [
  ["set-overlay-size", "Размер круга", "size", 60, 600, 10],
  ["set-overlay-digits-size", "Размер цифр", "digits_size", 12, 160, 2],
  ["set-overlay-buttons-size", "Размер кнопок", "buttons_size", 16, 96, 2],
] as const;

const OPACITIES = [
  ["set-overlay-circle-opacity", "Прозрачность круга", "circle_opacity"],
  ["set-overlay-digits-opacity", "Прозрачность цифр", "digits_opacity"],
] as const;

export default function OverlaySection() {
  const { form, patchOverlay } = useForm();
  if (!isDesktop) return null;
  return (
    <Section id="overlay-section" testId="overlay-section" title="Оверлей">
      {SIZES.map(([testId, label, field, min, max, step]) => (
        <SliderField
          key={field}
          testId={testId}
          label={label}
          shown={`${form.overlay[field]} px`}
          min={min}
          max={max}
          step={step}
          value={form.overlay[field]}
          onChange={(v) => patchOverlay({ [field]: v }, true)}
        />
      ))}
      {OPACITIES.map(([testId, label, field]) => (
        <SliderField
          key={field}
          testId={testId}
          label={label}
          shown={`${Math.round(form.overlay[field] * 100)}%`}
          min={0.05}
          max={1}
          step={0.05}
          value={form.overlay[field]}
          onChange={(v) => patchOverlay({ [field]: v }, true)}
        />
      ))}
      <SwitchRow
        testId="set-overlay-show-time"
        label="Цифры остатка"
        hint="показывать время в круге"
        checked={form.overlay.show_time}
        onChange={(v) => patchOverlay({ show_time: v })}
      />
    </Section>
  );
}
