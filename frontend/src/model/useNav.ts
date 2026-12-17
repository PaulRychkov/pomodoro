import { useCallback, useState } from "react";

export type Tab = "timer" | "plan" | "journal";
export type JournalPane = "sessions" | "activity";

export function useNav() {
  const [tab, setTab] = useState<Tab>("timer");
  const [pane, setPane] = useState<JournalPane>("sessions");
  const [settings, setSettings] = useState<{ section: string | null } | null>(null);

  const openSettings = useCallback((section?: string) => setSettings({ section: section ?? null }), []);
  const closeSettings = useCallback(() => setSettings(null), []);

  return {
    tab,
    setTab,
    pane,
    setPane,
    settingsOpen: settings !== null,
    settingsSection: settings?.section ?? null,
    openSettings,
    closeSettings,
  };
}

export type Nav = ReturnType<typeof useNav>;
