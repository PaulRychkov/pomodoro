import { useApp } from "../model/AppModel";
import ActivityPanel from "../journal/ActivityPanel";
import SessionList from "../journal/SessionList";
import Segmented from "../ui/Segmented";

export default function JournalScreen() {
  const { nav } = useApp();
  return (
    <div>
      <div className="px-4 pb-1 pt-3 wide:px-6">
        <Segmented
          label="Журнал"
          value={nav.pane}
          options={[
            { value: "sessions", title: "Помидоры", testId: "journal-sessions" },
            { value: "activity", title: "Активность", testId: "journal-activity" },
          ]}
          onChange={nav.setPane}
        />
      </div>
      <div hidden={nav.pane !== "sessions"}>
        <SessionList />
      </div>
      <div hidden={nav.pane !== "activity"}>
        <ActivityPanel />
      </div>
    </div>
  );
}
