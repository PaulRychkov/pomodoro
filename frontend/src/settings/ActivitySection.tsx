import { SwitchRow } from "../ui/Fields";
import Row from "../ui/Row";
import Section from "../ui/Section";
import type { ActivityConfig } from "../types";
import { activityOf, useForm } from "./FormContext";

function showsPlaque(a: ActivityConfig): boolean {
  return a.track && (a.plaque ?? (a.auto_focus || a.auto_break));
}

export default function ActivitySection() {
  const { form, patchActivity } = useForm();
  const activity = activityOf(form);
  const plaque = showsPlaque(activity);
  const onlyCollects = activity.track && !activity.auto_focus && !activity.auto_break && !plaque;
  return (
    <Section
      id="activity-section"
      testId="activity-section"
      title="Активность на ноутбуке"
      hint="Агент смотрит активное окно и экран, понимает, чем ты занят, и ведёт статистику. Удалённый рабочий стол считается работой и не снимается."
    >
      <SwitchRow
        testId="set-activity-track"
        label="Следить за активностью"
        checked={activity.track}
        onChange={(v) => patchActivity(() => (v ? { track: true } : { track: false, auto_focus: false, auto_break: false }))}
      />
      <SwitchRow
        testId="set-activity-autofocus"
        label="Сам запускать помидоры"
        hint="после минуты полезной работы по плану"
        checked={activity.auto_focus}
        onChange={(v) => patchActivity((a) => ({ auto_focus: v, track: v || a.track }))}
      />
      <SwitchRow
        testId="set-activity-autobreak"
        label="Сам запускать перерывы"
        hint="когда во время помидора начался отдых или нет действий"
        checked={activity.auto_break}
        onChange={(v) => patchActivity((a) => ({ auto_break: v, track: v || a.track }))}
      />
      <SwitchRow
        testId="set-activity-plaque"
        label="Плашка отдыха"
        hint="маленький счётчик поверх окон, пока идёт отдых"
        checked={plaque}
        onChange={(v) => patchActivity((a) => ({ plaque: v, track: v || a.track }))}
      />
      <SwitchRow
        testId="set-activity-browser-history"
        label="История браузера"
        hint="Google-аккаунт и YouTube"
        checked={activity.browser_history !== false}
        onChange={(v) => patchActivity(() => ({ browser_history: v }))}
      />
      {onlyCollects && (
        <Row>
          <p data-testid="only-collects" className="py-2 text-sub text-muted">
            Сейчас приложение только собирает данные: само ничего не запускает, не ставит на паузу и не показывает.
          </p>
        </Row>
      )}
    </Section>
  );
}
