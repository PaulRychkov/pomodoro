import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "./api";
import { errorText } from "./format";
import type { Settings } from "./types";

export type Change = (s: Settings) => Settings;

export type SaveState = { kind: "idle" | "saving" | "saved" } | { kind: "failed"; error: string };

const TYPING_MS = 600;
const RETRY_MS = 3000;
const ATTEMPTS = 5;
const SAVED_SHOWN_MS = 2000;

const apply = (base: Settings, changes: Change[]) => changes.reduce((s, change) => change(s), base);

export function useSettingsForm(settings: Settings, onSaved: (s: Settings) => void) {
  const [form, setForm] = useState(settings);
  const [save, setSave] = useState<SaveState>({ kind: "idle" });
  const base = useRef(settings);
  const waiting = useRef<Change[]>([]);
  const sending = useRef<Change[]>([]);
  const timer = useRef(0);
  const failures = useRef(0);
  const mounted = useRef(true);
  const saved = useRef(onSaved);
  saved.current = onSaved;

  const show = useCallback(() => {
    if (mounted.current) setForm(apply(base.current, [...sending.current, ...waiting.current]));
  }, []);

  const flush = useCallback(() => {
    window.clearTimeout(timer.current);
    if (sending.current.length > 0 || waiting.current.length === 0) return;
    sending.current = waiting.current;
    waiting.current = [];
    Promise.resolve()
      .then(() => api.saveSettings(apply(base.current, sending.current)))
      .then((stored) => {
        base.current = stored;
        sending.current = [];
        failures.current = 0;
        saved.current(stored);
        show();
        if (waiting.current.length > 0) {
          flush();
        } else if (mounted.current) {
          setSave({ kind: "saved" });
        }
      })
      .catch((e) => {
        failures.current += 1;
        const givenUp = failures.current >= ATTEMPTS;
        waiting.current = givenUp ? [] : [...sending.current, ...waiting.current];
        sending.current = [];
        if (mounted.current) setSave({ kind: "failed", error: errorText(e) });
        if (givenUp) {
          failures.current = 0;
          show();
        } else {
          timer.current = window.setTimeout(flush, RETRY_MS);
        }
      });
  }, [show]);

  const change = useCallback(
    (next: Change, typing = false) => {
      waiting.current = [...waiting.current, next];
      setSave({ kind: "saving" });
      show();
      window.clearTimeout(timer.current);
      if (typing) {
        timer.current = window.setTimeout(flush, TYPING_MS);
      } else {
        flush();
      }
    },
    [flush, show],
  );

  useEffect(() => {
    base.current = settings;
    show();
  }, [settings, show]);

  useEffect(() => {
    if (save.kind !== "saved") return;
    const id = window.setTimeout(() => setSave({ kind: "idle" }), SAVED_SHOWN_MS);
    return () => window.clearTimeout(id);
  }, [save]);

  useEffect(() => {
    mounted.current = true;
    window.addEventListener("pagehide", flush);
    window.addEventListener("blur", flush);
    return () => {
      mounted.current = false;
      window.removeEventListener("pagehide", flush);
      window.removeEventListener("blur", flush);
      flush();
    };
  }, [flush]);

  return { form, change, save };
}
