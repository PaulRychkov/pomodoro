import { isDesktop } from "../api";
import { useBack } from "../back";
import { useApp } from "../model/AppModel";
import type { Tab } from "../model/useNav";
import JournalScreen from "../screens/JournalScreen";
import PlanScreen from "../screens/PlanScreen";
import TimerScreen from "../screens/TimerScreen";
import ActionError from "./ActionError";
import AppBar from "./AppBar";
import BottomBar from "./BottomBar";
import Pane from "./Pane";

const TITLES: Record<Tab, string> = { timer: "Таймер", plan: "План", journal: "Журнал" };

export default function CompactLayout() {
  const { nav } = useApp();
  const { tab, setTab, closeSettings, openSettings } = nav;
  useBack(tab !== "timer", () => setTab("timer"));
  const choose = (next: Tab) => {
    closeSettings();
    setTab(next);
  };
  return (
    <>
      {!isDesktop && <AppBar title={TITLES[tab]} onSettings={() => openSettings()} />}
      <ActionError />
      <main className="min-h-0 flex-1">
        <Pane active={tab === "timer"}>
          <TimerScreen />
        </Pane>
        <Pane active={tab === "plan"}>
          <PlanScreen />
        </Pane>
        <Pane active={tab === "journal"}>
          <JournalScreen />
        </Pane>
      </main>
      <BottomBar tab={tab} onChange={choose} />
    </>
  );
}
