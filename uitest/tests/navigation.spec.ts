import { expect, test, type Page } from "@playwright/test";
import { NO_TASKS, PomodoroPage, advance, openSlot, reset, showJournal, showPlan } from "./helpers";
import { isMobile } from "./plan-helpers";

const SETTINGS_CONTROLS = [
  "set-focus",
  "set-short",
  "set-long",
  "set-autostart-break",
  "set-autostart-focus",
  "set-day-start",
  "set-day-end",
  "set-share",
  "set-block",
  "set-block-add",
  "preset-name",
  "preset-save",
  "preset-weekday",
  "set-activity-track",
  "set-activity-autofocus",
  "set-activity-autobreak",
  "set-activity-plaque",
  "set-activity-browser-history",
  "set-sound",
  "set-sound-file",
  "set-sound-pick",
  "set-sound-reset",
  "set-sound-test",
];

const pressBack = (page: Page): Promise<boolean> =>
  page.evaluate(() => !window.dispatchEvent(new Event("app-back", { cancelable: true })));

async function open(page: Page, request: Parameters<typeof reset>[0]): Promise<PomodoroPage> {
  await reset(request, { tasks: NO_TASKS });
  const ui = new PomodoroPage(page);
  await ui.open();
  return ui;
}

test.describe("телефон: нижняя панель", () => {
  test.beforeEach(({}, info) => {
    test.skip(!isMobile(info), "панель есть только на узком экране");
  });

  test("три раздела с подписями, переключение показывает только свой экран", async ({ page, request }) => {
    await open(page, request);
    const bar = page.getByRole("navigation", { name: "Разделы", exact: true });
    await expect(bar.getByRole("button")).toHaveText(["Таймер", "План", "Журнал"]);
    await expect(page.getByTestId("nav-timer")).toHaveAttribute("aria-current", "page");
    await expect(page.getByTestId("timer-screen")).toBeVisible();
    await expect(page.getByTestId("plan")).toBeHidden();

    await page.getByTestId("nav-plan").click();
    await expect(page.getByTestId("plan")).toBeVisible();
    await expect(page.getByTestId("timer-screen")).toBeHidden();
    await expect(page.getByTestId("nav-plan")).toHaveAttribute("aria-current", "page");

    await page.getByTestId("nav-journal").click();
    await expect(page.getByTestId("sessions-today")).toBeVisible();
    await expect(page.getByTestId("plan")).toBeHidden();
    await expect(page.getByTestId("btn-sync")).toHaveCount(0);

    await page.getByTestId("nav-timer").click();
    await expect(page.getByTestId("timer-screen")).toBeVisible();
  });

  test("журнал: переключатель «Помидоры | Активность» показывает одну из двух панелей", async ({ page, request }) => {
    await open(page, request);
    await page.getByTestId("nav-journal").click();
    await expect(page.getByTestId("journal-sessions")).toHaveAttribute("aria-selected", "true");
    await expect(page.getByTestId("sessions-today")).toBeVisible();
    await expect(page.getByTestId("activity-empty")).toBeHidden();

    await page.getByTestId("journal-activity").click();
    await expect(page.getByTestId("journal-activity")).toHaveAttribute("aria-selected", "true");
    await expect(page.getByTestId("activity-empty")).toBeVisible();
    await expect(page.getByTestId("sessions-today")).toBeHidden();
  });

  test("системная «назад»: сначала закрывает слой, потом возвращает на таймер, на таймере не перехватывается", async ({
    page,
    request,
  }) => {
    await open(page, request);
    await page.getByTestId("nav-plan").click();
    await page.getByTestId("nav-settings").click();
    await expect(page.getByTestId("settings-page")).toBeVisible();

    expect(await pressBack(page), "первое «назад» закрывает настройки").toBe(true);
    await expect(page.getByTestId("settings-page")).toHaveCount(0);
    await expect(page.getByTestId("plan")).toBeVisible();

    expect(await pressBack(page), "второе «назад» возвращает на таймер").toBe(true);
    await expect(page.getByTestId("timer-screen")).toBeVisible();

    expect(await pressBack(page), "на таймере «назад» оставлено системе").toBe(false);
  });

  test("шестерёнка открывает настройки на весь экран, стрелка и Escape их закрывают", async ({ page, request }) => {
    await open(page, request);
    await page.getByTestId("nav-settings").click();
    const settings = page.getByTestId("settings-page");
    await expect(settings).toBeVisible();
    const box = await settings.boundingBox();
    expect(box?.width).toBe(page.viewportSize()?.width);
    await expect(page.getByTestId("page-back")).toBeVisible();
    await expect(page.getByTestId("settings-status")).toBeVisible();

    await page.getByTestId("page-back").click();
    await expect(settings).toHaveCount(0);
    await expect(page.getByTestId("timer-screen")).toBeVisible();

    await page.getByTestId("nav-settings").click();
    await expect(settings).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(settings).toHaveCount(0);
  });

  test("помидор из плана открывается на весь экран, «назад» закрывает его и остаётся на плане", async ({ page, request }) => {
    await reset(request, { now: "08:00" });
    const ui = new PomodoroPage(page);
    await ui.open();
    await openSlot(page, 0);
    await expect(page.getByTestId("page-back")).toBeVisible();
    expect(await pressBack(page)).toBe(true);
    await expect(page.getByTestId("slot-editor")).toHaveCount(0);
    await expect(page.getByTestId("plan")).toBeVisible();
  });
});

test.describe("десктоп: две колонки", () => {
  test.beforeEach(({}, info) => {
    test.skip(isMobile(info), "две колонки только на широком экране");
  });

  test("таймер слева, план справа одновременно; нижней панели нет", async ({ page, request }) => {
    await open(page, request);
    await expect(page.getByTestId("timer-screen")).toBeVisible();
    await expect(page.getByTestId("plan")).toBeVisible();
    await expect(page.getByTestId("day-dot").first()).toBeVisible();
    await expect(page.getByTestId("nav-plan")).toHaveCount(0);
    await expect(page.getByTestId("nav-journal")).toHaveCount(0);
    await expect(page.locator("header").first()).toHaveClass(/draggable/);
  });

  test("правая колонка: вкладки «План» и «Журнал», в журнале — две панели", async ({ page, request }) => {
    await open(page, request);
    await expect(page.getByTestId("side-plan")).toHaveAttribute("aria-selected", "true");

    await showJournal(page, "sessions");
    await expect(page.getByTestId("side-journal")).toHaveAttribute("aria-selected", "true");
    await expect(page.getByTestId("plan")).toBeHidden();
    await expect(page.getByTestId("timer-screen")).toBeVisible();

    await showJournal(page, "activity");
    await expect(page.getByTestId("sessions-today")).toBeHidden();

    await showPlan(page);
    await expect(page.getByTestId("plan")).toBeVisible();
  });

  test("настройки: шестерёнка открывает, «Таймер» возвращает, повторный клик не закрывает, Escape закрывает", async ({
    page,
    request,
  }) => {
    const ui = await open(page, request);
    await ui.navSettings.click();
    await expect(page.getByTestId("settings-page")).toBeVisible();
    await ui.navSettings.click();
    await expect(page.getByTestId("settings-page")).toBeVisible();
    await expect(page.getByTestId("nav-timer")).toHaveText("Таймер");

    await page.getByTestId("nav-timer").click();
    await expect(page.getByTestId("settings-page")).toHaveCount(0);
    await expect(page.getByTestId("timer-screen")).toBeVisible();

    await ui.navSettings.click();
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("settings-page")).toHaveCount(0);
  });

  test("настройки: якоря слева прокручивают к разделам", async ({ page, request }) => {
    const ui = await open(page, request);
    await ui.gotoSettings();
    await page.getByTestId("anchor-activity-section").click();
    await expect(page.getByTestId("set-activity-track")).toBeInViewport();
    await page.getByTestId("anchor-sound-section").click();
    await expect(page.getByTestId("set-sound-pick")).toBeInViewport();
    await page.getByTestId("anchor-timer-section").click();
    await expect(page.getByTestId("set-focus")).toBeInViewport();
  });
});

test.describe("страница настроек", () => {
  test("все группы на месте и достижимы прокруткой", async ({ page, request }) => {
    const ui = await open(page, request);
    await ui.gotoSettings();
    for (const id of SETTINGS_CONTROLS) {
      const control = page.getByTestId(id).first();
      await control.scrollIntoViewIfNeeded();
      await expect(control, id).toBeVisible();
      await expect(control, id).toBeInViewport();
    }
    await expect(page.getByTestId("overlay-section"), "оверлей есть только в окне Windows").toHaveCount(0);
    await expect(page.getByTestId("app-section"), "выход и самовосстановление есть только в приложениях").toHaveCount(0);
  });

  test("сохранение видно в строке состояния и не теряется при выходе со страницы", async ({ page, request }) => {
    const ui = await open(page, request);
    await ui.gotoSettings();
    await expect(page.getByTestId("settings-status")).toHaveAttribute("data-state", "idle");
    await page.getByTestId("set-autostart-break").click();
    await expect(page.getByTestId("settings-status")).toHaveAttribute("data-state", /^(saving|saved)$/);
    await expect(page.getByTestId("settings-status")).toHaveAttribute("data-state", /^(saved|idle)$/);
    await ui.gotoTimer();
    await ui.gotoSettings();
    await expect(page.getByTestId("set-autostart-break")).toHaveAttribute("data-checked", "true");
  });
});

test.describe("пустые состояния", () => {
  test("журнал без помидоров и активности объясняет, что делать", async ({ page, request }) => {
    await open(page, request);
    await showJournal(page, "sessions");
    await expect(page.getByTestId("sessions-empty")).toBeVisible();
    await expect(page.getByTestId("sessions-empty")).toContainText("Запусти первый помидор");
    await showJournal(page, "activity");
    await expect(page.getByTestId("activity-empty")).toContainText("Слежение выключено");
  });

  test("пока первый помидор идёт, журнал не зовёт его запустить", async ({ page, request }) => {
    await reset(request, { tasks: NO_TASKS, now: "10:20" });
    const ui = new PomodoroPage(page);
    await ui.open();
    await ui.startFocus();
    await advance(request, 5 * 60);
    await showJournal(page, "sessions");
    await expect(page.getByTestId("sessions-empty")).toContainText("Первый помидор ещё идёт");
    await expect(page.getByTestId("sessions-empty")).not.toContainText("Запусти");
  });
});
