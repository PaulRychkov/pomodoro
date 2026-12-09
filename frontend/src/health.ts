import { api, isDesktop } from "./api";

const PING_EVENT = "app:ping";
const RUNTIME_WAIT_MS = 500;
const RUNTIME_ATTEMPTS = 40;

function describe(value: unknown): string {
  if (value instanceof Error) {
    return `${value.message}\n${value.stack ?? ""}`;
  }
  return String(value);
}

export function report(message: string): void {
  void api.reportError(message).catch(() => undefined);
}

function answerPings(attempt: number): void {
  if (!isDesktop) {
    return;
  }
  if (!window.runtime) {
    if (attempt < RUNTIME_ATTEMPTS) {
      window.setTimeout(() => answerPings(attempt + 1), RUNTIME_WAIT_MS);
    }
    return;
  }
  window.runtime.EventsOn(PING_EVENT, (seq) => {
    void api.pong(Number(seq)).catch(() => undefined);
  });
}

export function startHealth(): void {
  answerPings(0);
  window.addEventListener("error", (e) => {
    report(`error: ${e.message} @ ${e.filename}:${e.lineno}:${e.colno}${e.error ? "\n" + describe(e.error) : ""}`);
  });
  window.addEventListener("unhandledrejection", (e) => {
    report(`unhandled rejection: ${describe(e.reason)}`);
  });
}
