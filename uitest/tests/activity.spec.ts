import { expect, test } from "@playwright/test";
import { getSettings, reset, PomodoroPage } from "./helpers";

async function seed(request: import("@playwright/test").APIRequestContext, segments: unknown[]): Promise<void> {
  const res = await request.post("/__test/activity-segments", { data: segments });
  expect(res.ok(), await res.text()).toBe(true);
}

const minutes = (base: Date, m: number) => new Date(base.getTime() + m * 60_000).toISOString();

test.describe("активность на ноутбуке", () => {
  test("три флажка сохраняются, выключение слежения снимает автостарты", async ({ page, request }) => {
    await reset(request, { now: "10:00" });
    const ui = new PomodoroPage(page);
    await ui.open();
    await ui.navSettings.click();
    const section = page.getByTestId("activity-section");
    await expect(section).toBeVisible();
    await expect(page.getByTestId("set-activity-track")).toHaveAttribute("data-checked", "false");

    await page.getByTestId("set-activity-autofocus").click();
    await expect(page.getByTestId("set-activity-track")).toHaveAttribute("data-checked", "true");
    await page.getByTestId("set-activity-autobreak").click();
    await page.getByTestId("settings-save").click();
    await expect.poll(async () => (await getSettings(request)).activity).toEqual({ track: true, auto_focus: true, auto_break: true });

    await page.getByTestId("set-activity-track").click();
    await expect(page.getByTestId("set-activity-autofocus")).toHaveAttribute("data-checked", "false");
    await expect(page.getByTestId("set-activity-autobreak")).toHaveAttribute("data-checked", "false");
    await page.getByTestId("settings-save").click();
    await expect.poll(async () => (await getSettings(request)).activity).toEqual({ track: false, auto_focus: false, auto_break: false });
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
    expect(report.totals).toEqual({ useful_seconds: 2400, remote_seconds: 1800, rest_seconds: 900, inactive_screen_seconds: 300, unknown_seconds: 0 });
  });

  test("без слежения и без данных карточки нет", async ({ page, request }) => {
    await reset(request, { now: "10:00" });
    const ui = new PomodoroPage(page);
    await ui.open();
    await expect(page.getByTestId("sessions-today")).toBeVisible();
    await expect(page.getByTestId("activity-today")).toHaveCount(0);
  });
});
