import { useEffect, useRef, useState } from "react";
import { api, onStatePush, playChime } from "../api";
import { errorText } from "../format";
import type { Settings, State } from "../types";

const SESSION_REASONS = new Set(["completed", "stopped", "relabeled", "started", "paused", "resumed", "day_rolled", "recounted"]);
const CORE_RETRY_MS = 1000;

export function useAppData() {
  const [state, setState] = useState<State | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [startupError, setStartupError] = useState<string | null>(null);
  const [sessionsVersion, setSessionsVersion] = useState(0);
  const settingsRef = useRef<Settings | null>(null);
  settingsRef.current = settings;
  const stampRef = useRef("");

  useEffect(() => {
    let cancelled = false;
    let offState = () => {};
    const subscribe = (known: State) => {
      offState = onStatePush((push) => {
        setState(push.state);
        let settingsChanged = push.reason === "settings";
        if (push.state.settings_stamp && push.state.settings_stamp !== stampRef.current) {
          const first = stampRef.current === "";
          stampRef.current = push.state.settings_stamp;
          if (!first) {
            settingsChanged = true;
          }
        }
        if (settingsChanged) {
          api.getSettings().then(setSettings).catch(() => undefined);
        }
        if (settingsChanged || SESSION_REASONS.has(push.reason)) {
          setSessionsVersion((v) => v + 1);
        }
        if (push.reason === "completed" && push.state.sound_enabled) {
          playChime(settingsRef.current?.sound_file ?? null);
        }
      }, known);
    };
    const load = () => {
      Promise.resolve()
        .then(() => Promise.all([api.getState(), api.getSettings()]))
        .then(([st, se]) => {
          if (cancelled) return;
          stampRef.current = st.settings_stamp ?? "";
          subscribe(st);
          setState(st);
          setSettings(se);
          setStartupError(null);
        })
        .catch((e) => {
          if (cancelled) return;
          setStartupError(errorText(e));
          window.setTimeout(() => {
            if (!cancelled) load();
          }, CORE_RETRY_MS);
        });
    };
    load();
    return () => {
      cancelled = true;
      offState();
    };
  }, []);

  const applySettings = (saved: Settings) => {
    setSettings(saved);
    setSessionsVersion((v) => v + 1);
  };

  return { state, settings, startupError, sessionsVersion, applySettings };
}
