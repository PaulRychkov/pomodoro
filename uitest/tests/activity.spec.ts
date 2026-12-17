import { expect, test } from "@playwright/test";
import { getSettings, reset, showJournal, PomodoroPage } from "./helpers";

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
    await showJournal(page, "activity");
    const card = page.getByTestId("activity-today");
    await expect(card).toBeVisible();
    await expect(page.getByTestId("total-useful")).toHaveText("Полезное 40 мин");
    await expect(page.getByTestId("total-remote")).toHaveText("Удалённая работа 30 мин");
    await expect(page.getByTestId("total-rest")).toHaveText("Отдых 15 мин");
    await expect(page.getByTestId("total-idle")).toHaveText("Неактивный экран 5 мин");
    await expect(page.getByTestId("activity-list")).toContainText("Работа с ИИ и другое");
    await expect(page.getByTestId("activity-list")).toContainText("развлекательное видео");
    const inactive = page.getByTestId("inactive-item");
    await expect(inactive).toHaveCount(1);
    await expect(inactive).toContainText("Работа с ИИ и другое");
    await expect(inactive).toContainText("пауза помидора");
    await expect(page.getByTestId("inactive-screen")).toContainText("Пауз помидора: 1");

    const report = await (await request.get("/api/v1/activity/report")).json();
    expect(report.totals).toEqual({ useful_seconds: 2400, remote_seconds: 1800, unplanned_seconds: 0, rest_seconds: 900, inactive_screen_seconds: 300, unknown_seconds: 0 });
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

  test("без слежения и без данных вместо отчёта — подсказка, ведущая в настройки", async ({ page, request }) => {
    await reset(request, { now: "10:00" });
    const ui = new PomodoroPage(page);
    await ui.open();
    await showJournal(page, "sessions");
    await showJournal(page, "activity");
    await expect(page.getByTestId("activity-today")).toHaveCount(0);
    await expect(page.getByTestId("activity-empty")).toBeVisible();
    await page.getByTestId("activity-empty").getByRole("button").click();
    await expect(page.getByTestId("settings-page")).toBeVisible();
    await expect(page.getByTestId("set-activity-track")).toBeInViewport();
  });
});
