import { createContext, useContext, type ReactNode } from "react";
import type { Change } from "../settingsForm";
import type { ActivityConfig, OverlayConfig, Settings } from "../types";

export function activityOf(s: Settings): ActivityConfig {
  return s.activity ?? { track: false, auto_focus: false, auto_break: false, browser_history: true };
}

interface FormModel {
  form: Settings;
  change: (next: Change, typing?: boolean) => void;
  patch: (p: Partial<Settings>, typing?: boolean) => void;
  patchActivity: (edit: (a: ActivityConfig) => Partial<ActivityConfig>) => void;
  patchOverlay: (p: Partial<OverlayConfig>, typing?: boolean) => void;
}

const FormContext = createContext<FormModel | null>(null);

export function useForm(): FormModel {
  const model = useContext(FormContext);
  if (!model) throw new Error("SettingsFormProvider is missing");
  return model;
}

interface ProviderProps {
  form: Settings;
  change: FormModel["change"];
  children: ReactNode;
}

export function SettingsFormProvider({ form, change, children }: ProviderProps) {
  const model: FormModel = {
    form,
    change,
    patch: (p, typing = false) => change((s) => ({ ...s, ...p }), typing),
    patchActivity: (edit) => change((s) => ({ ...s, activity: { ...activityOf(s), ...edit(activityOf(s)) } })),
    patchOverlay: (p, typing = false) => change((s) => ({ ...s, overlay: { ...s.overlay, ...p } }), typing),
  };
  return <FormContext.Provider value={model}>{children}</FormContext.Provider>;
}
