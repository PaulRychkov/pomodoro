import React from "react";
import { report } from "./health";

const RELOADS_KEY = "pomodoro.crashReloads";
const RELOAD_WINDOW_MS = 10 * 60 * 1000;
const MAX_RELOADS = 3;
const RELOAD_DELAY_MS = 1500;

function mayReload(): boolean {
  const now = Date.now();
  let stamps: number[] = [];
  try {
    const parsed: unknown = JSON.parse(sessionStorage.getItem(RELOADS_KEY) ?? "[]");
    if (Array.isArray(parsed)) {
      stamps = parsed.filter((t): t is number => typeof t === "number");
    }
  } catch {
    stamps = [];
  }
  stamps = stamps.filter((t) => now - t < RELOAD_WINDOW_MS);
  if (stamps.length >= MAX_RELOADS) {
    return false;
  }
  stamps.push(now);
  try {
    sessionStorage.setItem(RELOADS_KEY, JSON.stringify(stamps));
  } catch {
    return false;
  }
  return true;
}

interface Props {
  children: React.ReactNode;
}

interface BoundaryState {
  failed: boolean;
}

export default class ErrorBoundary extends React.Component<Props, BoundaryState> {
  state: BoundaryState = { failed: false };

  static getDerivedStateFromError(): BoundaryState {
    return { failed: true };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo): void {
    report(`render: ${error.message}\n${error.stack ?? ""}\n${info.componentStack ?? ""}`);
    if (mayReload()) {
      window.setTimeout(() => window.location.reload(), RELOAD_DELAY_MS);
    }
  }

  render(): React.ReactNode {
    if (this.state.failed) {
      return (
        <div data-testid="app-crashed" className="draggable flex h-full items-center justify-center bg-canvas px-4 text-center text-body text-soft">
          Интерфейс перезапускается…
        </div>
      );
    }
    return this.props.children;
  }
}
