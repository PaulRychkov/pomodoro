import { useApp } from "../model/AppModel";
import JournalScreen from "../screens/JournalScreen";
import PlanScreen from "../screens/PlanScreen";
import TimerScreen from "../screens/TimerScreen";
import TabStrip from "../ui/TabStrip";
import ActionError from "./ActionError";
import Pane from "./Pane";

type Side = "plan" | "journal";

export default function WideLayout() {
  const { nav } = useApp();
  const side: Side = nav.tab === "journal" ? "journal" : "plan";
  return (
    <>
      <ActionError />
      <main className="grid min-h-0 flex-1 grid-cols-[360px_minmax(0,1fr)] grid-rows-[minmax(0,1fr)]">
        <div className="min-h-0 overflow-y-auto overscroll-contain border-r border-line">
          <TimerScreen />
        </div>
        <div className="flex min-h-0 min-w-0 flex-col">
          <TabStrip<Side>
            label="Правая колонка"
            value={side}
            options={[
              { value: "plan", title: "План", testId: "side-plan" },
              { value: "journal", title: "Журнал", testId: "side-journal" },
            ]}
            onChange={nav.setTab}
          />
          <div className="min-h-0 flex-1">
            <Pane active={side === "plan"}>
              <PlanScreen />
            </Pane>
            <Pane active={side === "journal"}>
              <JournalScreen />
            </Pane>
          </div>
        </div>
      </main>
    </>
  );
}
