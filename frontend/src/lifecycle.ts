import { useCallback, useEffect, useState } from "react";
import { api, isDesktop } from "./api";

export interface PhoneCheck {
  id: string;
  title: string;
  state: "ok" | "missing" | "warn" | "unknown";
  detail: string;
  action: string;
  required: boolean;
}

interface AndroidHost {
  openSync(): void;
  pickSound(): void;
  selfRestore(): boolean;
  setSelfRestore(on: boolean): void;
  closeApp(): void;
  turnOff(): void;
  exitApp(): void;
  checks(): string;
  openCheck(id: string): void;
}

export const androidHost = (window as unknown as { AndroidHost?: AndroidHost }).AndroidHost;

export const hasLifecycle = isDesktop || androidHost !== undefined;

export type CloseQuestion = "close" | "exit";

async function readSelfRestore(): Promise<boolean> {
  if (androidHost) return androidHost.selfRestore();
  return (await api.getLifecycle()).self_restore;
}

async function writeSelfRestore(on: boolean): Promise<boolean> {
  if (androidHost) {
    androidHost.setSelfRestore(on);
    return androidHost.selfRestore();
  }
  return (await api.setSelfRestore(on)).self_restore;
}

export function turnOffPomodoros(): Promise<void> {
  if (androidHost) {
    androidHost.turnOff();
    return Promise.resolve();
  }
  return api.turnOffPomodoros();
}

export function exitCompletely(): Promise<void> {
  if (androidHost) {
    androidHost.exitApp();
    return Promise.resolve();
  }
  return api.exit();
}

function hide(): Promise<void> {
  if (androidHost) {
    androidHost.closeApp();
    return Promise.resolve();
  }
  return api.closeWindow();
}

function onAskClose(cb: () => void): () => void {
  const off = window.runtime?.EventsOn("app:ask-close", cb);
  window.addEventListener("app-ask-close", cb);
  return () => {
    off?.();
    window.removeEventListener("app-ask-close", cb);
  };
}

export function useLifecycle() {
  const [selfRestore, setSelfRestore] = useState(true);
  const [question, setQuestion] = useState<CloseQuestion | null>(null);

  useEffect(() => {
    if (!hasLifecycle) return;
    readSelfRestore().then(setSelfRestore).catch(() => undefined);
    return onAskClose(() => setQuestion("close"));
  }, []);

  const change = useCallback((on: boolean) => {
    void writeSelfRestore(on).then(setSelfRestore);
  }, []);

  const close = useCallback(() => {
    if (selfRestore) {
      void hide();
    } else {
      setQuestion("close");
    }
  }, [selfRestore]);

  return { selfRestore, change, question, ask: setQuestion, close };
}

export type LifecycleControl = ReturnType<typeof useLifecycle>;

export function useChecks(): { checks: PhoneCheck[]; fix: (id: string) => void } {
  const [checks, setChecks] = useState<PhoneCheck[]>([]);
  const read = useCallback(() => {
    if (!androidHost) return;
    try {
      setChecks(JSON.parse(androidHost.checks()) as PhoneCheck[]);
    } catch {
      setChecks([]);
    }
  }, []);
  useEffect(() => {
    if (!androidHost) return;
    read();
    const timer = window.setInterval(read, 5000);
    window.addEventListener("app-resumed", read);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener("app-resumed", read);
    };
  }, [read]);
  return { checks, fix: (id) => androidHost?.openCheck(id) };
}
