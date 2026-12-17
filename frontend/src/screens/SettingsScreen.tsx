import { useEffect } from "react";
import { isDesktop } from "../api";
import { androidHost } from "../lifecycle";
import { useWide } from "../hooks/useMedia";
import { useApp } from "../model/AppModel";
import ActivitySection from "../settings/ActivitySection";
import AppSection from "../settings/AppSection";
import DaySection from "../settings/DaySection";
import { SettingsFormProvider } from "../settings/FormContext";
import OverlaySection from "../settings/OverlaySection";
import PhoneChecks from "../settings/PhoneChecks";
import PresetsSection from "../settings/PresetsSection";
import SaveStatus from "../settings/SaveStatus";
import SoundSection from "../settings/SoundSection";
import TimerSection from "../settings/TimerSection";
import { useSettingsForm } from "../settingsForm";
import Page from "../ui/Page";

const ANCHORS = [
  ["timer-section", "Таймер"],
  ["day-section", "День"],
  ["blocks-section", "Блоки"],
  ["presets-section", "Пресеты"],
  ["activity-section", "Активность"],
  ["sound-section", "Звук"],
  ["overlay-section", "Оверлей"],
  ["app-section", "Приложение"],
] as const;

function scrollToSection(id: string): void {
  document.getElementById(id)?.scrollIntoView({ block: "start" });
}

function Anchors() {
  const shown = ANCHORS.filter(([id]) => id !== "overlay-section" || isDesktop);
  return (
    <nav aria-label="Разделы настроек" className="sticky top-16 hidden w-40 shrink-0 self-start pt-6 wide:block">
      <ul className="flex flex-col">
        {shown.map(([id, title]) => (
          <li key={id}>
            <button
              type="button"
              data-testid={"anchor-" + id}
              onClick={() => scrollToSection(id)}
              className="focus-ring press min-h-9 w-full rounded-ctl px-3 text-left text-sub text-soft"
            >
              {title}
            </button>
          </li>
        ))}
      </ul>
    </nav>
  );
}

export default function SettingsScreen() {
  const { settings, lifecycle, nav, applySettings } = useApp();
  const wide = useWide();
  const { form, change, save } = useSettingsForm(settings, applySettings);
  const { settingsSection, closeSettings } = nav;

  useEffect(() => {
    if (settingsSection) scrollToSection(settingsSection);
  }, [settingsSection]);

  return (
    <Page title="Настройки" about={<SaveStatus save={save} />} onClose={closeSettings} withBar={!wide} testId="settings-page">
      <SettingsFormProvider form={form} change={change}>
        <div className="mx-auto flex max-w-[860px] gap-4 wide:px-4">
          <Anchors />
          <div className="min-w-0 flex-1 pb-12">
            {wide && (
              <div className="sticky top-0 z-10 flex items-center justify-between gap-4 bg-canvas px-6 pb-2 pt-4">
                <h1 className="text-title font-semibold">Настройки</h1>
                <SaveStatus save={save} />
              </div>
            )}
            {androidHost && <PhoneChecks />}
            <TimerSection />
            <DaySection />
            <PresetsSection />
            <ActivitySection />
            <SoundSection />
            <OverlaySection />
            <AppSection lifecycle={lifecycle} />
          </div>
        </div>
      </SettingsFormProvider>
    </Page>
  );
}
