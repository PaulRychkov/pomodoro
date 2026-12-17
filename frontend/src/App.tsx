import { useState } from "react";
import CloseDialog from "./dialogs/CloseDialog";
import { useLifecycle } from "./lifecycle";
import { AppModelProvider } from "./model/AppModel";
import { useAppData } from "./model/useAppData";
import LoadingScreen from "./shell/LoadingScreen";
import Shell from "./shell/Shell";

export default function App() {
  const { state, settings, startupError, sessionsVersion, applySettings } = useAppData();
  const lifecycle = useLifecycle();
  const [actionError, setActionError] = useState<string | null>(null);

  const dialog = lifecycle.question && (
    <CloseDialog
      question={lifecycle.question}
      onDone={(failure) => {
        lifecycle.ask(null);
        if (failure) setActionError(failure);
      }}
    />
  );

  if (!state || !settings) {
    return <LoadingScreen startupError={startupError} lifecycle={lifecycle} dialog={dialog} />;
  }

  return (
    <AppModelProvider
      state={state}
      settings={settings}
      sessionsVersion={sessionsVersion}
      lifecycle={lifecycle}
      actionError={actionError}
      setActionError={setActionError}
      applySettings={applySettings}
    >
      <Shell dialog={dialog} />
    </AppModelProvider>
  );
}
