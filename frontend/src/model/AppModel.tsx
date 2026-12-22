import { createContext, useCallback, useContext, useEffect, type ReactNode } from "react";
import { api, isDesktop } from "../api";
import { errorText } from "../format";
import type { LifecycleControl } from "../lifecycle";
import type { PlanSlot, Settings, State } from "../types";
import { useCountdown } from "./useCountdown";
import { useNav, type Nav } from "./useNav";
import { usePlan, type PlanModel } from "./usePlan";
import { buildTimerView, type TimerView } from "./useTimerView";

interface AppModel {
  state: State;
  settings: Settings;
  remaining: number;
  timer: TimerView;
  plan: PlanModel;
  activeSlot: PlanSlot | undefined;
  sessionsVersion: number;
  nav: Nav;
  lifecycle: LifecycleControl;
  actionError: string | null;
  dismissActionError: () => void;
  act: (action: Promise<unknown>) => void;
  applySettings: (saved: Settings) => void;
}

const AppModelContext = createContext<AppModel | null>(null);

export function useApp(): AppModel {
  const model = useContext(AppModelContext);
  if (!model) throw new Error("AppModelProvider is missing");
  return model;
}

interface ProviderProps {
  state: State;
  settings: Settings;
  sessionsVersion: number;
  lifecycle: LifecycleControl;
  actionError: string | null;
  setActionError: (error: string | null) => void;
  applySettings: (saved: Settings) => void;
  children: ReactNode;
}

export function AppModelProvider({
  state,
  settings,
  sessionsVersion,
  lifecycle,
  actionError,
  setActionError,
  applySettings,
  children,
}: ProviderProps) {
  const remaining = useCountdown(state);
  const nav = useNav();
  const plan = usePlan({ version: sessionsVersion, completedToday: state.completed_today, phase: state.phase, paused: state.paused });
  const activeSlot = plan.plan.find((s) => s.idx === state.completed_today);
  const timer = buildTimerView(state, settings, remaining, activeSlot);

  const act = useCallback(
    (action: Promise<unknown>) => {
      action.then(() => setActionError(null)).catch((e) => setActionError(errorText(e)));
    },
    [setActionError],
  );

  useEffect(() => {
    if (!isDesktop) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "F9") {
        e.preventDefault();
        void api.enterOverlay();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const model: AppModel = {
    state,
    settings,
    remaining,
    timer,
    plan,
    activeSlot,
    sessionsVersion,
    nav,
    lifecycle,
    actionError,
    dismissActionError: () => setActionError(null),
    act,
    applySettings,
  };
  return <AppModelContext.Provider value={model}>{children}</AppModelContext.Provider>;
}
