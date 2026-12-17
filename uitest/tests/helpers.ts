import { expect, type APIRequestContext, type APIResponse, type Locator, type Page } from "@playwright/test";

export const DEFAULT_NOW = "05:50";

export const NO_TASKS = { tasks: [] };

export interface PomodoroState {
  phase: "idle" | "focus" | "short_break" | "long_break";
  next_phase: "focus" | "short_break" | "long_break";
  paused: boolean;
  paused_at: string | null;
  paused_total_seconds: number;
  planned_seconds: number;
  remaining_seconds: number;
  completed_today: number;
  credit_today: number;
  day_total: number;
  session_id: string | null;
  [key: string]: unknown;
}

export interface ClockInfo {
  now: string;
  offset_ms: number;
  state?: PomodoroState;
}

export interface ResetOptions {
  now?: string;
  tasks?: unknown;
  settings?: Record<string, unknown>;
}

export interface TasksLogEntry {
  at: string;
  kind: "progress" | "complete";
  occurrence_id: string;
  task_id: string;
  date: string;
  minutes?: number;
}

async function json<T>(res: APIResponse): Promise<T> {
  if (!res.ok()) {
    throw new Error(`${res.url()} -> ${res.status()}: ${await res.text()}`);
  }
  return (await res.json()) as T;
}

export async function reset(request: APIRequestContext, opts: ResetOptions = {}): Promise<ClockInfo> {
  const settings = { auto_start_break: false, ...(opts.settings ?? {}) };
  return json(await request.post("/__test/reset", { data: { now: DEFAULT_NOW, ...opts, settings } }));
}

export async function setClock(request: APIRequestContext, now: string): Promise<ClockInfo> {
  return json(await request.post("/__test/clock", { data: { now } }));
}

export async function advance(request: APIRequestContext, seconds: number): Promise<ClockInfo> {
  return json(await request.post("/__test/clock", { data: { advance_seconds: seconds } }));
}

export async function getClock(request: APIRequestContext): Promise<ClockInfo> {
  return json(await request.get("/__test/clock"));
}

export async function tasksLog(request: APIRequestContext): Promise<TasksLogEntry[]> {
  return json(await request.get("/__test/tasks-log"));
}

export async function putTasks(request: APIRequestContext, fixture: unknown): Promise<void> {
  const res = await request.put("/__test/tasks", { data: fixture });
  if (!res.ok()) throw new Error(`PUT /__test/tasks -> ${res.status()}: ${await res.text()}`);
}

export async function getState(request: APIRequestContext): Promise<PomodoroState> {
  return json(await request.get("/api/v1/rpc/state"));
}

export async function getSettings(request: APIRequestContext): Promise<Record<string, unknown>> {
  return json(await request.get("/api/v1/settings"));
}

export const COMPACT_MAX_WIDTH = 700;

export const isCompact = (page: Page): boolean => (page.viewportSize()?.width ?? 1280) < COMPACT_MAX_WIDTH;

export type JournalPane = "sessions" | "activity";

export async function showTimer(page: Page): Promise<void> {
  if (isCompact(page)) await page.getByTestId("nav-timer").click();
  await expect(page.getByTestId("timer-digits")).toBeVisible();
}

export async function showPlan(page: Page): Promise<void> {
  await page.getByTestId(isCompact(page) ? "nav-plan" : "side-plan").click();
  await expect(page.getByTestId("plan")).toBeVisible();
}

export async function showJournal(page: Page, pane: JournalPane = "sessions"): Promise<void> {
  await page.getByTestId(isCompact(page) ? "nav-journal" : "side-journal").click();
  await page.getByTestId(`journal-${pane}`).click();
  const shown = pane === "sessions" ? page.getByTestId("sessions-today") : page.getByTestId("activity-today").or(page.getByTestId("activity-empty"));
  await expect(shown).toBeVisible();
}

export async function openSlot(page: Page, idx: number): Promise<void> {
  await showPlan(page);
  await page.locator(`[data-testid="plan-slot"][data-idx="${idx}"] [data-testid="slot-task"]`).click();
  await expect(page.getByTestId("slot-editor")).toBeVisible();
}

export async function closeSlot(page: Page): Promise<void> {
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("slot-editor")).toHaveCount(0);
}

export async function commitMinutes(page: Page, field: Locator, value: string): Promise<void> {
  const saved = page.waitForResponse((r) => r.url().includes("/set-plan-slot") && r.ok());
  await field.fill(value);
  await field.press("Enter");
  await saved;
}

export class PomodoroPage {
  readonly phaseTitle: Locator;
  readonly digits: Locator;
  readonly pausedLabel: Locator;
  readonly dayCounter: Locator;
  readonly creditHint: Locator;
  readonly nowTitle: Locator;
  readonly btnFocus: Locator;
  readonly btnBreak: Locator;
  readonly btnPause: Locator;
  readonly btnComplete: Locator;
  readonly btnStop: Locator;
  readonly navSettings: Locator;
  readonly sessionRows: Locator;

  constructor(readonly page: Page) {
    const byId = (id: string) => page.getByTestId(id);

    this.phaseTitle = byId("phase-title");
    this.digits = byId("timer-digits");
    this.pausedLabel = byId("paused-label");
    this.dayCounter = byId("day-counter");
    this.creditHint = byId("credit-hint");
    this.nowTitle = byId("now-title");
    this.btnFocus = byId("btn-focus");
    this.btnBreak = byId("btn-break");
    this.btnPause = byId("btn-pause");
    this.btnComplete = byId("btn-complete");
    this.btnStop = byId("btn-stop");
    this.navSettings = byId("nav-settings");
    this.sessionRows = byId("session-row");
  }

  async open(): Promise<void> {
    await this.page.goto("/");
    await expect(this.digits).toBeVisible();
  }

  async seconds(): Promise<number> {
    const text = (await this.digits.textContent()) ?? "";
    const m = /^(\d+):(\d\d)$/.exec(text.trim());
    if (!m) throw new Error(`unexpected digits: ${JSON.stringify(text)}`);
    return Number(m[1]) * 60 + Number(m[2]);
  }

  async startFocus(): Promise<void> {
    await showTimer(this.page);
    await this.btnFocus.click();
    await expect(this.phaseTitle).toContainText("Фокус");
    await expect(this.btnStop).toBeVisible();
  }

  async startBreak(): Promise<void> {
    await showTimer(this.page);
    await this.btnBreak.click();
    await expect(this.btnStop).toBeVisible();
  }

  creditBadge(row: Locator): Locator {
    return row.getByTestId("session-credit");
  }

  async gotoSettings(): Promise<void> {
    await this.navSettings.click();
    await expect(this.page.getByTestId("settings-page")).toBeVisible();
    await expect(this.page.getByTestId("set-focus")).toBeVisible();
  }

  async gotoTimer(): Promise<void> {
    const settingsOpen = await this.page.getByTestId("settings-page").isVisible();
    if (settingsOpen && isCompact(this.page)) {
      await this.page.getByTestId("page-back").click();
    } else {
      await this.page.getByTestId("nav-timer").click();
    }
    await showTimer(this.page);
  }
}
