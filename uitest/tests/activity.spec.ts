import { expect, test } from "@playwright/test";
import { advance, getSettings, reset, PomodoroPage } from "./helpers";

async function seed(request: import("@playwright/test").APIRequestContext, segments: unknown[]): Promise<void> {
  const res = await request.post("/__test/activity-segments", { data: segments });
  expect(res.ok(), await res.text()).toBe(true);
}

const minutes = (base: Date, m: number) => new Date(base.getTime() + m * 60_000).toISOString();

test.describe("активность на ноутбуке", () => {
  test("флажки сохраняются, выключение слежения снимает автостарты, но не историю браузера", async ({ page, request }) => {
    await reset(request, { now: "10:00" });
    const ui = new PomodoroPage(page);
    await ui.open();
    await ui.navSettings.click();
    const section = page.getByTestId("activity-section");
    await expect(section).toBeVisible();
    await expect(page.getByTestId("set-activity-track")).toHaveAttribute("data-checked", "false");
    await expect(page.getByTestId("set-activity-browser-history")).toHaveAttribute("data-checked", "true");

    await page.getByTestId("set-activity-autofocus").click();
    await expect(page.getByTestId("set-activity-track")).toHaveAttribute("data-checked", "true");
    await expect(page.getByTestId("set-activity-plaque")).toHaveAttribute("data-checked", "true");
    await page.getByTestId("set-activity-autobreak").click();
    await expect.poll(async () => (await getSettings(request)).activity).toEqual({ track: true, auto_focus: true, auto_break: true, browser_history: true });

    await page.getByTestId("set-activity-track").click();
    await expect(page.getByTestId("set-activity-autofocus")).toHaveAttribute("data-checked", "false");
    await expect(page.getByTestId("set-activity-autobreak")).toHaveAttribute("data-checked", "false");
    await expect.poll(async () => (await getSettings(request)).activity).toEqual({ track: false, auto_focus: false, auto_break: false, browser_history: true });

    await page.getByTestId("set-activity-browser-history").click();
    await expect(page.getByTestId("set-activity-browser-history")).toHaveAttribute("data-checked", "false");
    await expect.poll(async () => (await getSettings(request)).activity).toEqual({ track: false, auto_focus: false, auto_break: false, browser_history: false });
  });

  test("плашка выключается отдельно, при выключенных автостартах приложение только собирает данные", async ({ page, request }) => {
    await reset(request, { now: "10:00", settings: { activity: { track: true, auto_focus: true, auto_break: true, browser_history: true } } });
    const ui = new PomodoroPage(page);
    await ui.open();
    await ui.navSettings.click();
    const plaque = page.getByTestId("set-activity-plaque");
    await expect(plaque).toHaveAttribute("data-checked", "true");
    await plaque.click();
    await expect.poll(async () => (await getSettings(request)).activity).toEqual({ track: true, auto_focus: true, auto_break: true, browser_history: true, plaque: false });
    await expect(page.getByTestId("only-collects")).toHaveCount(0);
    await page.getByTestId("set-activity-autofocus").click();
    await page.getByTestId("set-activity-autobreak").click();
    await expect(page.getByTestId("only-collects")).toBeVisible();
    await expect.poll(async () => (await getSettings(request)).activity).toEqual({ track: true, auto_focus: false, auto_break: false, browser_history: true, plaque: false });
  });

  test("отчёт дня: полезное, отдых и неактивный экран с паузой помидора", async ({ page, request }) => {
    const clock = await reset(request, { now: "10:00", settings: { activity: { track: true, auto_focus: false, auto_break: false } } });
    const base = new Date(new Date(clock.now).getTime() - 2 * 3600_000);
    await seed(request, [
      { started_at: minutes(base, 0), ended_at: minutes(base, 40), kind: "useful", category: "ai_projects", activity: "Работа с ИИ и другое", app: "code", title: "", summary: "", detector: "agent" },
      { started_at: minutes(base, 40), ended_at: minutes(base, 45), kind: "idle", category: "ai_projects", activity: "Работа с ИИ и другое", app: "code", title: "", summary: "неактивный экран", detector: "input", paused_session: true, session_id: "6f0d3c2e-1b7a-4d8e-9c55-2a6b1f0e9d11" },
      { started_at: minutes(base, 45), ended_at: minutes(base, 60), kind: "rest", category: "entertainment_video", activity: "", app: "chrome", title: "", summary: "развлекательное видео", detector: "agent" },
      { started_at: minutes(base, 60), ended_at: minutes(base, 90), kind: "remote", category: "work", activity: "Работа", app: "msrdc", title: "", summary: "", detector: "remote" },
    ]);
    const ui = new PomodoroPage(page);
    await ui.open();
    const card = page.getByTestId("activity-today");
    await expect(card).toBeVisible();
    await expect(page.getByTestId("total-useful")).toHaveText("Полезное: 40 мин");
    await expect(page.getByTestId("total-remote")).toHaveText("Удалённая работа: 30 мин");
    await expect(page.getByTestId("total-rest")).toHaveText("Отдых: 15 мин");
    await expect(page.getByTestId("total-idle")).toHaveText("Неактивный экран: 5 мин");
    await expect(page.getByTestId("activity-list")).toContainText("Работа с ИИ и другое");
    await expect(page.getByTestId("activity-list")).toContainText("развлекательное видео");
    const inactive = page.getByTestId("inactive-item");
    await expect(inactive).toHaveCount(1);
    await expect(inactive).toContainText("Работа с ИИ и другое");
    await expect(inactive).toContainText("пауза помидора");
    await expect(page.getByTestId("inactive-screen")).toContainText("пауз помидора: 1");

    const report = await (await request.get("/api/v1/activity/report")).json();
    expect(report.totals).toEqual({ useful_seconds: 2400, remote_seconds: 1800, unplanned_seconds: 0, rest_seconds: 900, inactive_screen_seconds: 300, unknown_seconds: 0 });
  });

  test("кружок помидора: серая часть раскрашена активностями этого помидора, при наведении — помидор и день", async ({ page, request }) => {
    const clock = await reset(request, { now: "10:00", settings: { activity: { track: true, auto_focus: false, auto_break: false }, overlay: { size: 120 } } });
    const started = await request.post("/api/v1/rpc/start-focus", { data: {} });
    expect(started.ok(), await started.text()).toBe(true);
    const focus = await started.json();
    const sid: string = focus.session_id;
    const planned: number = focus.planned_seconds;
    await advance(request, 15 * 60);
    const begin = new Date(clock.now);
    const early = new Date(begin.getTime() - 3 * 3600_000);
    const other = "6f0d3c2e-1b7a-4d8e-9c55-2a6b1f0e9d11";
    const seg = (from: number, to: number, kind: string, activity: string, app: string, session?: string) => ({
      started_at: minutes(begin, from), ended_at: minutes(begin, to), kind, category: "", activity, app, title: "", summary: "", detector: "agent",
      ...(session ? { session_id: session } : {}),
    });
    await seed(request, [
      { ...seg(0, 0, "remote", "Работа", "msrdc"), started_at: minutes(early, 0), ended_at: minutes(early, 60) },
      { ...seg(0, 0, "useful", "Слепая печать", "chrome", other), started_at: minutes(early, 70), ended_at: minutes(early, 72) },
      seg(0, 3, "useful", "Работа с ИИ и другое", "code", sid),
      seg(3, 9, "remote", "Работа", "msrdc", sid),
      seg(9, 11, "rest", "", "chrome", sid),
      seg(11, 12, "useful", "Английский", "chrome", sid),
    ]);

    await page.addInitScript(() => {
      const w = window as unknown as Record<string, unknown> & { __panel: number[][]; __events: Record<string, ((data: unknown) => void)[]> };
      w.__panel = [];
      w.__events = {};
      const rpc = async (method: string, path: string, body?: unknown) => {
        const res = await fetch("/api/v1/rpc" + path, {
          method,
          headers: body === undefined ? undefined : { "Content-Type": "application/json" },
          body: body === undefined ? undefined : JSON.stringify(body),
        });
        return res.json();
      };
      w.runtime = {
        EventsOn: (name: string, cb: (data: unknown) => void) => {
          (w.__events[name] ??= []).push(cb);
          return () => undefined;
        },
      };
      w.go = {
        main: {
          App: {
            GetState: () => rpc("GET", "/state"),
            GetSettings: async () => (await fetch("/api/v1/settings")).json(),
            GetMode: async () => "overlay",
            GetRestSince: async () => "",
            GetActivityReport: () => rpc("GET", "/activity-report"),
            GetActivityStatus: () => rpc("GET", "/activity-status"),
            GetSessionActivity: (id: string) => rpc("GET", "/session-activity?id=" + encodeURIComponent(id)),
            GetPlanAdvice: () => rpc("GET", "/plan-advice"),
            SetOverlayPanel: async (width: number, height: number) => {
              w.__panel.push([width, height]);
            },
            ExitOverlay: async () => undefined,
            Pause: () => rpc("POST", "/pause", {}),
            Resume: () => rpc("POST", "/resume", {}),
            Stop: (outcome: string) => rpc("POST", "/stop", { outcome }),
          },
        },
      };
    });
    const panelCalls = () => page.evaluate(() => (window as unknown as { __panel: number[][] }).__panel.slice());
    const hover = (inside: boolean) =>
      page.evaluate((v) => {
        const events = (window as unknown as { __events: Record<string, ((data: unknown) => void)[]> }).__events["overlay:hover"] ?? [];
        events.forEach((cb) => cb(v));
        return events.length;
      }, inside);

    await page.goto("/");
    const overlay = page.getByTestId("overlay");
    await expect(overlay).toBeVisible();
    const sectors = page.getByTestId("spent-sectors").locator("path");
    await expect(sectors).toHaveCount(3);
    expect(await sectors.evaluateAll((els) => els.map((e) => e.getAttribute("fill")))).toEqual(["#007D9C", "#5DC9E2", "#005B73"]);
    const spans = await sectors.evaluateAll((els) => els.map((e) => Number(e.getAttribute("data-span"))));
    [360, 180, 60].forEach((sec, i) => expect(Math.abs(spans[i] - sec / planned), `сектор ${i} пропорционален времени`).toBeLessThan(0.002));
    await expect(page.getByTestId("overlay-useful")).toHaveCount(0);
    expect(await panelCalls()).toEqual([]);

    await overlay.locator("svg").first().hover();
    await expect(page.getByTestId("overlay-useful"), "наведение решает Go по реальному курсору, а не DOM").toHaveCount(0);
    expect(await hover(true)).toBe(1);
    const panel = page.getByTestId("overlay-useful");
    await expect(panel).toBeVisible();
    await expect(page.getByTestId("pomodoro-total")).toHaveText("10 мин");
    const mine = page.getByTestId("pomodoro-item");
    await expect(mine).toHaveCount(3);
    await expect(mine.nth(0)).toContainText("Работа6 мин");
    await expect(mine.nth(1)).toContainText("Работа с ИИ и другое3 мин");
    await expect(mine.nth(2)).toContainText("Английский1 мин");
    await expect(page.getByTestId("today-total")).toHaveText("1 ч 12 мин");
    const day = page.getByTestId("today-item");
    await expect(day).toHaveCount(4);
    await expect(day.nth(0)).toContainText("Работа1 ч 6 мин");
    await expect(day.nth(1)).toContainText("Работа с ИИ и другое3 мин");
    await expect(day.nth(2)).toContainText("Слепая печать2 мин");
    await expect(day.nth(3)).toContainText("Английский1 мин");
    await expect.poll(async () => (await panelCalls()).at(-1)?.[0]).toBe(240);
    const advice = await (await request.get("/api/v1/rpc/plan-advice")).json();
    expect(advice?.title, "в плане дня есть что посоветовать").toBeTruthy();
    await expect(page.getByTestId("overlay-plan"), "помидор без темы — карточка говорит, что по плану сейчас").toHaveText(`По плану сейчас: ${advice.title}`);
    await expect(page.getByTestId("overlay-now")).toHaveCount(0);
    const withoutNow = (await panelCalls()).at(-1)?.[1] ?? 0;
    await page.evaluate(() => {
      const events = (window as unknown as { __events: Record<string, ((data: unknown) => void)[]> }).__events["activity:status"] ?? [];
      const status = { tracking: true, kind: "useful", activity: "Работа с ИИ и другое", category: "ai_projects", app: "code", title: "", summary: "Обсуждает с Claude логику помидора", detector: "agent", since: null, rest_since: null, idle_seconds: 0, idle_limit_seconds: 120, agent: { enabled: true, model: "z-ai/glm-5.3-flash", calls_today: 1, call_limit: 1000, last_error: "" } };
      events.forEach((cb) => cb(status));
    });
    await expect(page.getByTestId("overlay-now"), "в карточке видно, что система видит сейчас").toHaveText("Сейчас: Обсуждает с Claude логику помидора");
    await expect.poll(async () => (await panelCalls()).at(-1)?.[1] ?? 0, "окно растёт под строку «Сейчас»").toBeGreaterThan(withoutNow);
    const box = await panel.boundingBox();
    const opened = (await panelCalls()).at(-1) ?? [0, 0];
    expect(Math.abs(opened[1] - (box?.height ?? 0) - 6)).toBeLessThan(2);

    await hover(false);
    await expect(panel).toHaveCount(0);
    await expect.poll(async () => (await panelCalls()).at(-1)).toEqual([0, 0]);
  });
  test("главный экран подсказывает, что делать сейчас по плану", async ({ page, request }) => {
    await reset(request, { now: "10:00", settings: { activity: { track: true, auto_focus: false, auto_break: false } } });
    const before = await (await request.get("/api/v1/rpc/plan-advice")).json();
    expect(before?.title).toBeTruthy();
    expect(before.matches).toBe(false);
    const ui = new PomodoroPage(page);
    await ui.open();
    const line = page.getByTestId("activity-plan");
    await expect(line).toHaveText(`По плану сейчас: ${before.title}`);

    const started = await request.post("/api/v1/rpc/start-slot", { data: { idx: before.idx } });
    expect(started.ok(), await started.text()).toBe(true);
    const after = await (await request.get("/api/v1/rpc/plan-advice")).json();
    expect(after.matches, "помидор из плана совпадает с планом").toBe(true);
    await expect(line).toHaveText(after.next ? `Совпадает с планом · дальше: ${after.next}` : "Совпадает с планом");
  });

  test("без слежения и без данных карточки нет", async ({ page, request }) => {
    await reset(request, { now: "10:00" });
    const ui = new PomodoroPage(page);
    await ui.open();
    await expect(page.getByTestId("sessions-today")).toBeVisible();
    await expect(page.getByTestId("activity-today")).toHaveCount(0);
  });
});
