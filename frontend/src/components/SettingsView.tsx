import { useEffect, useState } from "react";
import { Music, Play, Plus, RotateCcw, Save, Trash2 } from "lucide-react";
import { api, isDesktop, playChime } from "../api";
import { androidHost, type LifecycleControl } from "../lifecycle";
import { useSettingsForm, type SaveState } from "../settingsForm";
import AppSection from "./AppSection";
import { NumberInput, NumberRow, SliderRow, TimeInput, Toggle } from "./Fields";
import type { ActivityConfig, OverlayConfig, Preset, ScheduleEntry, Settings } from "../types";

const DEFAULT_DAY_START = 360;
const DEFAULT_DAY_END = 1200;
const MIN_DAY_MINUTES = 30;

const WEEKDAYS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

function PresetsSection() {
  const [presets, setPresets] = useState<Preset[]>([]);
  const [schedule, setSchedule] = useState<ScheduleEntry[]>([]);
  const [newName, setNewName] = useState("");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api.listPresets().then(setPresets).catch(() => undefined);
    api.getPresetSchedule().then(setSchedule).catch(() => undefined);
  }, []);

  const run = (p: Promise<unknown>) =>
    p.then(() => setError(null)).catch((e) => setError(String(e)));

  const save = () => {
    if (!newName.trim()) return;
    run(
      api.savePreset(newName.trim()).then((list) => {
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

  const assign = (weekday: number, presetName: string) =>
    run(api.assignPreset(weekday, presetName).then(setSchedule));

  const assigned = (weekday: number) => schedule.find((s) => s.weekday === weekday)?.preset_name ?? "";

  return (
    <section data-testid="presets-section" className="rounded-2xl bg-surface p-4 shadow-sm sm:p-6 lg:col-span-2">
      <h2 className="mb-4 text-sm font-semibold uppercase tracking-wide text-muted">Пресеты помидорного дня</h2>
      <div className="mb-4 flex flex-wrap items-end gap-2">
        <div className="min-w-[200px] flex-1">
          <span className="mb-1 block text-xs text-muted">
            Сохранить текущий план дня (число слотов и длительности) как пресет
          </span>
          <input
            data-testid="preset-name"
            className="w-full rounded-xl border border-slate-200 px-3 py-1.5 text-sm outline-none focus:border-primary"
            placeholder="Название пресета, например «Интенсив»"
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
          />
        </div>
        <button
          data-testid="preset-save"
          className="flex items-center gap-1.5 rounded-xl bg-primary px-4 py-2 text-sm font-medium text-white hover:bg-primary-dark disabled:opacity-40"
          onClick={save}
          disabled={!newName.trim()}
        >
          <Save size={14} /> Сохранить
        </button>
      </div>
      {presets.length > 0 && (
        <div className="mb-4 flex flex-col gap-1">
          {presets.map((p) => (
            <div key={p.id} data-testid="preset-row" data-name={p.name} className="flex min-w-0 items-center gap-2 text-sm">
              <span data-testid="preset-title" className="shrink-0 font-medium">
                {p.name}
              </span>
              <span className="min-w-0 truncate text-xs text-muted">
                {p.slots.length} 🍅 · {p.slots.map((s) => `${s.focus_minutes}+${s.break_minutes}`).slice(0, 6).join(", ")}
                {p.slots.length > 6 ? "…" : ""}
              </span>
              <button
                data-testid="preset-delete"
                data-name={p.name}
                className="ml-auto rounded-lg p-1 text-muted hover:text-danger"
                title="Удалить пресет"
                onClick={() => remove(p.name)}
              >
                <Trash2 size={14} />
              </button>
            </div>
          ))}
        </div>
      )}
      <div className="grid grid-cols-2 gap-x-6 gap-y-1.5 sm:grid-cols-3 lg:grid-cols-4">
        {WEEKDAYS.map((label, i) => (
          <label key={label} className="flex items-center justify-between gap-2 text-sm">
            <span className="w-7 text-muted">{label}</span>
            <select
              data-testid="preset-weekday"
              data-weekday={i + 1}
              className="min-w-0 flex-1 rounded-lg border border-slate-200 bg-transparent px-2 py-1 text-xs outline-none focus:border-primary"
              value={assigned(i + 1)}
              onChange={(e) => assign(i + 1, e.target.value)}
            >
              <option value="">стандарт</option>
              {presets.map((p) => (
                <option key={p.id} value={p.name}>
                  {p.name}
                </option>
              ))}
            </select>
          </label>
        ))}
      </div>
      {error && (
        <div data-testid="preset-error" className="mt-3 text-sm text-danger">
          {error}
        </div>
      )}
    </section>
  );
}

interface SettingsViewProps {
  settings: Settings;
  lifecycle: LifecycleControl;
  onSaved: (s: Settings) => void;
}

const card = "rounded-2xl bg-surface p-4 shadow-sm sm:p-5";
const heading = "text-sm font-semibold uppercase tracking-wide text-muted";
const numberBox =
  "w-20 rounded-xl border border-slate-200 px-3 py-1.5 text-right text-sm outline-none focus:border-primary aria-[invalid]:border-danger";

function activityOf(s: Settings): ActivityConfig {
  return s.activity ?? { track: false, auto_focus: false, auto_break: false, browser_history: true };
}

function showsPlaque(a: ActivityConfig): boolean {
  return a.track && (a.plaque ?? (a.auto_focus || a.auto_break));
}

function SaveStatus({ save }: { save: SaveState }) {
  if (save.kind === "failed") {
    return (
      <p data-testid="settings-error" role="alert" className="text-sm text-danger lg:col-span-2" title={save.error}>
        Не сохранилось: {save.error}
      </p>
    );
  }
  const text = { idle: "Изменения применяются сразу", saving: "Сохраняю…", saved: "Сохранено" }[save.kind];
  return (
    <p data-testid="settings-status" data-state={save.kind} className={"text-sm lg:col-span-2 " + (save.kind === "saved" ? "text-success" : "text-muted")}>
      {text}
    </p>
  );
}

function DayBounds({ start, end, onChange }: { start: number; end: number; onChange: (start: number, end: number) => void }) {
  const [draft, setDraft] = useState<{ start: number; end: number } | null>(null);
  const shown = draft ?? { start, end };
  const error = shown.end - shown.start < MIN_DAY_MINUTES ? "Конец дня должен быть минимум на 30 минут позже начала" : null;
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
      <TimeInput testid="set-day-start" label="Начало дня" value={shown.start} invalid={error != null} onChange={(v) => edit({ ...shown, start: v })} />
      <TimeInput testid="set-day-end" label="Конец дня" value={shown.end} invalid={error != null} onChange={(v) => edit({ ...shown, end: v })} />
      {error && (
        <p data-testid="settings-day-error" role="alert" className="mt-1 text-xs text-danger">
          {error}. Пока сохранены прежние границы.
        </p>
      )}
    </>
  );
}

export default function SettingsView({ settings, lifecycle, onSaved }: SettingsViewProps) {
  const { form, change, save } = useSettingsForm(settings, onSaved);

  const patch = (p: Partial<Settings>, typing = false) => change((s) => ({ ...s, ...p }), typing);
  const patchActivity = (edit: (a: ActivityConfig) => Partial<ActivityConfig>) =>
    change((s) => ({ ...s, activity: { ...activityOf(s), ...edit(activityOf(s)) } }));
  const patchOverlay = (p: Partial<OverlayConfig>, typing = false) =>
    change((s) => ({ ...s, overlay: { ...s.overlay, ...p } }), typing);
  const setBlock = (i: number, v: number) =>
    change((s) => ({ ...s, day_blocks: s.day_blocks.map((b, j) => (j === i ? v : b)) }), true);

  const activity = activityOf(form);
  const plaque = showsPlaque(activity);
  const onlyCollects = activity.track && !activity.auto_focus && !activity.auto_break && !plaque;

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <SaveStatus save={save} />
      {androidHost && <AppSection lifecycle={lifecycle} />}
      <section className={card}>
        <h2 className={"mb-3 " + heading}>Длительности</h2>
        {(
          [
            ["set-focus", "Фокус", "focus_duration_seconds"],
            ["set-short", "Короткий перерыв", "short_break_seconds"],
            ["set-long", "Длинный перерыв", "long_break_seconds"],
          ] as const
        ).map(([testid, label, field]) => (
          <NumberRow key={field} label={label} unit="мин">
            <NumberInput
              testid={testid}
              className={numberBox}
              min={1}
              max={180}
              value={Math.round(form[field] / 60)}
              onChange={(v) => patch({ [field]: v * 60 }, true)}
            />
          </NumberRow>
        ))}
        <div className="mt-3 border-t border-slate-100 pt-3">
          <Toggle
            testid="set-autostart-break"
            label="Автостарт перерыва"
            hint="после завершённого помидора"
            checked={form.auto_start_break}
            onChange={(v) => patch({ auto_start_break: v })}
          />
          <Toggle
            testid="set-autostart-focus"
            label="Автостарт фокуса"
            hint="сразу после перерыва"
            checked={form.auto_start_focus}
            onChange={(v) => patch({ auto_start_focus: v })}
          />
        </div>
      </section>

      <section data-testid="activity-section" className={card}>
        <h2 className={"mb-1 " + heading}>Активность на ноутбуке</h2>
        <p className="mb-2 text-xs text-muted">
          Агент смотрит активное окно и экран, понимает, чем вы заняты, и ведёт статистику. Удалённый рабочий стол считается
          работой и не снимается.
        </p>
        <Toggle
          testid="set-activity-track"
          label="Следить за активностью"
          checked={activity.track}
          onChange={(v) => patchActivity(() => (v ? { track: true } : { track: false, auto_focus: false, auto_break: false }))}
        />
        <Toggle
          testid="set-activity-autofocus"
          label="Автостарт помидоров по активности"
          hint="после минуты полезной работы по плану"
          checked={activity.auto_focus}
          onChange={(v) => patchActivity((a) => ({ auto_focus: v, track: v || a.track }))}
        />
        <Toggle
          testid="set-activity-autobreak"
          label="Автостарт перерывов по активности"
          hint="когда во время помидора начался отдых или нет действий"
          checked={activity.auto_break}
          onChange={(v) => patchActivity((a) => ({ auto_break: v, track: v || a.track }))}
        />
        <Toggle
          testid="set-activity-plaque"
          label="Показывать плашку отдыха"
          hint="маленький счётчик поверх окон, когда идёт отдых"
          checked={plaque}
          onChange={(v) => patchActivity((a) => ({ plaque: v, track: v || a.track }))}
        />
        <Toggle
          testid="set-activity-browser-history"
          label="Собирать историю браузера"
          hint="Google-аккаунт и YouTube"
          checked={activity.browser_history !== false}
          onChange={(v) => patchActivity(() => ({ browser_history: v }))}
        />
        {onlyCollects && (
          <p data-testid="only-collects" className="mt-2 rounded-xl bg-canvas px-3 py-2 text-xs text-muted">
            Сейчас приложение только собирает данные: само ничего не запускает, не ставит на паузу и не показывает.
          </p>
        )}
      </section>

      <section className={card}>
        <h2 className={"mb-1 " + heading}>Блоки дня</h2>
        <p className="mb-3 text-xs text-muted">
          Блоки задают ритм длинных перерывов: внутри блока — короткие перерывы, после каждого блока — длинный. Сколько
          помидоров будет в дне, определяют границы дня (раздел «План дня»), а не блоки.
        </p>
        <div data-testid="set-blocks" className="flex flex-wrap items-center gap-2">
          {form.day_blocks.map((b, i) => (
            <div
              key={i}
              data-testid="set-block-item"
              data-index={i}
              className="flex items-center gap-1 rounded-xl border border-slate-200 px-2 py-1"
            >
              <NumberInput
                testid="set-block"
                index={i}
                className="w-12 text-center text-sm outline-none"
                min={1}
                max={16}
                value={b}
                onChange={(v) => setBlock(i, v)}
              />
              <button
                data-testid="set-block-remove"
                data-index={i}
                className="text-muted hover:text-danger disabled:opacity-30"
                title="Удалить блок"
                disabled={form.day_blocks.length <= 1}
                onClick={() => change((s) => ({ ...s, day_blocks: s.day_blocks.filter((_, j) => j !== i) }))}
              >
                <Trash2 size={14} />
              </button>
            </div>
          ))}
          <button
            data-testid="set-block-add"
            className="flex items-center gap-1 rounded-xl border border-dashed border-slate-300 px-3 py-1.5 text-sm text-muted hover:border-primary hover:text-primary-dark disabled:opacity-30"
            disabled={form.day_blocks.length >= 24}
            onClick={() => change((s) => ({ ...s, day_blocks: [...s.day_blocks, 4] }))}
          >
            <Plus size={14} /> блок
          </button>
        </div>
      </section>

      <section className={card}>
        <h2 className={"mb-1 " + heading}>План дня</h2>
        <p className="mb-3 text-xs text-muted">
          Активный день: все помидоры плана раскладываются только внутри этих границ, и сами помидоры запускаются только в них.
          Задачи с фиксированным временем и помидорами — окна (например, «Работа»); другие задачи могут занять лишь оставшуюся
          долю помидоров окна, равномерно. События без помидоров (обед, спортзал) вырезаются из дня.
        </p>
        <DayBounds
          start={form.day_start_minutes ?? DEFAULT_DAY_START}
          end={form.day_end_minutes ?? DEFAULT_DAY_END}
          onChange={(start, end) => patch({ day_start_minutes: start, day_end_minutes: end }, true)}
        />
        <NumberRow label="Доля помидоров задаче окна" hint="остальное — другим задачам, равномерно" unit="%">
          <NumberInput
            testid="set-share"
            className={numberBox}
            min={0}
            max={100}
            value={form.window_share_percent}
            onChange={(v) => patch({ window_share_percent: v }, true)}
          />
        </NumberRow>
      </section>

      <section className={card}>
        <h2 className={"mb-3 " + heading}>Звук</h2>
        <Toggle testid="set-sound" label="Звук окончания" checked={form.sound_enabled} onChange={(v) => patch({ sound_enabled: v })} />
        <div className="mt-2 flex items-center gap-2 text-sm">
          <Music size={15} className="text-muted" />
          <span data-testid="set-sound-file" className="flex-1 truncate text-muted">
            {form.sound_file ? form.sound_file : "встроенный сигнал"}
          </span>
        </div>
        <div className="mt-3 flex flex-wrap gap-2">
          <button
            data-testid="set-sound-pick"
            className="rounded-xl border border-slate-200 px-3 py-1.5 text-sm hover:border-primary"
            onClick={() => {
              if (androidHost) {
                androidHost.pickSound();
                return;
              }
              api
                .chooseSoundFile()
                .then((path) => {
                  if (path) patch({ sound_file: path });
                })
                .catch(() => undefined);
            }}
          >
            Выбрать файл...
          </button>
          <button
            data-testid="set-sound-reset"
            className="flex items-center gap-1 rounded-xl border border-slate-200 px-3 py-1.5 text-sm hover:border-primary disabled:opacity-30"
            disabled={!form.sound_file}
            onClick={() => patch({ sound_file: null })}
          >
            <RotateCcw size={14} /> Встроенный
          </button>
          <button
            data-testid="set-sound-test"
            className="flex items-center gap-1 rounded-xl border border-slate-200 px-3 py-1.5 text-sm hover:border-primary"
            onClick={() => playChime(form.sound_file)}
          >
            <Play size={14} /> Проверить
          </button>
        </div>
      </section>

      <section data-testid="overlay-section" className={card + (isDesktop ? "" : " hidden")}>
        <h2 className={"mb-3 " + heading}>Оверлей</h2>
        <SliderRow
          testid="set-overlay-size"
          label="Размер круга"
          shown={`${form.overlay.size}px`}
          min={60}
          max={600}
          step={10}
          value={form.overlay.size}
          onChange={(v) => patchOverlay({ size: v }, true)}
        />
        <SliderRow
          testid="set-overlay-digits-size"
          label="Размер цифр"
          shown={`${form.overlay.digits_size}px`}
          min={12}
          max={160}
          step={2}
          value={form.overlay.digits_size}
          onChange={(v) => patchOverlay({ digits_size: v }, true)}
        />
        <SliderRow
          testid="set-overlay-buttons-size"
          label="Размер кнопок"
          shown={`${form.overlay.buttons_size}px`}
          min={16}
          max={96}
          step={2}
          value={form.overlay.buttons_size}
          onChange={(v) => patchOverlay({ buttons_size: v }, true)}
        />
        {(
          [
            ["set-overlay-circle-opacity", "Прозрачность круга", "circle_opacity"],
            ["set-overlay-digits-opacity", "Прозрачность цифр", "digits_opacity"],
            ["set-overlay-buttons-opacity", "Прозрачность кнопок", "buttons_opacity"],
          ] as const
        ).map(([testid, label, field]) => (
          <SliderRow
            key={field}
            testid={testid}
            label={label}
            shown={`${Math.round(form.overlay[field] * 100)}%`}
            min={0.05}
            max={1}
            step={0.05}
            value={form.overlay[field]}
            onChange={(v) => patchOverlay({ [field]: v }, true)}
          />
        ))}
        <Toggle
          testid="set-overlay-show-time"
          label="Показывать цифры остатка"
          checked={form.overlay.show_time}
          onChange={(v) => patchOverlay({ show_time: v })}
        />
      </section>

      <PresetsSection />

      {!androidHost && <AppSection lifecycle={lifecycle} />}
    </div>
  );
}
