import { expect, test } from "@playwright/test";
import { PomodoroPage, advance, getState, openSlot, reset, showJournal, showPlan, showTimer } from "./helpers";
import { boot, expectNoHorizontalScroll } from "./plan-helpers";

const DAY_BLOCKS = [3, 3, 3, 3, 3, 3, 3, 2];

async function finishFocus(ui: PomodoroPage, request: Parameters<typeof advance>[0]): Promise<void> {
  await ui.startFocus();
  await advance(request, (await getState(request)).planned_seconds + 2);
  await expect(ui.btnFocus.or(ui.btnBreak).first()).toBeVisible();
}

test.describe("экран таймера", () => {
  test("в покое кольцо пустое: дуга появляется вместе с помидором и исчезает после остановки", async ({ page, request }) => {
    const ui = await boot(request, page, { now: "08:00" });
    await expect(page.getByTestId("ring-arc")).toHaveCount(0);
    await expect(ui.digits).toHaveText(/^\d+:00$/);

    await ui.startFocus();
    await expect(page.getByTestId("ring-arc")).toHaveCount(1);

    await ui.btnStop.click();
    await expect(ui.btnFocus).toBeVisible();
    await expect(page.getByTestId("ring-arc")).toHaveCount(0);
  });

  test("после завершённого помидора перерыв стоит первым и крупнее фокуса", async ({ page, request }) => {
    const ui = await boot(request, page, { now: "08:00" });
    const idle = await ui.btnFocus.boundingBox();
    const idleBreak = await ui.btnBreak.boundingBox();
    expect(idle && idleBreak && idle.y < idleBreak.y, "до помидора первым идёт фокус").toBe(true);
    expect(idle && idleBreak && idle.height > idleBreak.height, "до помидора фокус крупнее").toBe(true);

    await finishFocus(ui, request);
    const focus = await ui.btnFocus.boundingBox();
    const rest = await ui.btnBreak.boundingBox();
    expect(focus && rest && rest.y < focus.y, "после помидора первым идёт перерыв").toBe(true);
    expect(focus && rest && rest.height > focus.height, "после помидора перерыв крупнее").toBe(true);
  });

  test("на паузе подпись «пауза» стоит внутри круга, а кнопка зовёт продолжить", async ({ page, request }) => {
    const ui = await boot(request, page, { now: "08:00" });
    await ui.startFocus();
    await ui.btnPause.click();
    await expect(ui.btnPause).toHaveAttribute("data-paused", "true");
    await expect(ui.btnPause).toHaveText("Продолжить");
    const ring = await page.getByTestId("timer-digits").boundingBox();
    const label = await ui.pausedLabel.boundingBox();
    expect(ring && label && label.y > ring.y + ring.height / 2, "подпись под цифрами").toBe(true);
  });

  test("день показан одной строкой: блок за блоком, все точки на одной высоте", async ({ page, request }) => {
    const ui = await boot(request, page, { now: "08:00", blocks: DAY_BLOCKS });
    await showTimer(page);
    const blocks = ((await getState(request)).day_blocks ?? []) as number[];
    expect(blocks.length, "в состоянии есть блоки дня").toBeGreaterThan(1);
    const planned = blocks.reduce((a, b) => a + b, 0);
    const total = Number((await getState(request)).day_total);
    await expect(page.getByTestId("day-block")).toHaveCount(blocks.length + (total > planned ? 1 : 0));
    await expect(page.getByTestId("day-dot")).toHaveCount(total);
    const tops = await page.getByTestId("day-dot").evaluateAll((dots) => dots.map((d) => Math.round(d.getBoundingClientRect().top)));
    expect(new Set(tops).size, "точки дня лежат в одной строке").toBe(1);
    const box = await page.getByTestId("day-progress").boundingBox();
    const width = page.viewportSize()?.width ?? 0;
    expect(box && box.x + box.width <= width + 1, "полоса дня не шире экрана").toBe(true);
    await expect(ui.dayCounter).toHaveAttribute("data-completed", "0");
  });

  test("подсказка «по плану сейчас» не повторяет заголовок в покое, но остаётся для чтения с экрана", async ({ page, request }) => {
    await reset(request, { now: "10:00", settings: { activity: { track: true, auto_focus: false, auto_break: false } } });
    const advice = await (await request.get("/api/v1/rpc/plan-advice")).json();
    const ui = new PomodoroPage(page);
    await ui.open();
    const line = page.getByTestId("activity-plan");
    await expect(line).toHaveText(`По плану сейчас: ${advice.title}`);
    await expect(ui.nowTitle).toHaveText(advice.title);
    const box = await line.boundingBox();
    expect(box && box.width <= 1 && box.height <= 1, "повтор заголовка скрыт визуально").toBe(true);
  });

  test("ошибка действия — тёмная плашка без служебного «Error:», вёрстка не прыгает, «Скрыть» убирает", async ({ page, request }) => {
    const ui = await boot(request, page, { now: "08:00" });
    const message = "Не удалось запустить помидор: нет связи с ядром";
    await page.route("**/api/v1/rpc/start-slot", (r) =>
      r.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ error: { message: `Error: ${message}` } }) }),
    );
    await page.route("**/api/v1/rpc/start-focus", (r) =>
      r.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ error: { message: `Error: ${message}` } }) }),
    );
    const before = await ui.btnFocus.boundingBox();
    await ui.btnFocus.click();
    const toast = page.getByTestId("app-error");
    await expect(toast).toBeVisible();
    await expect(toast).toHaveText(new RegExp(`^${message}`));
    await expect(toast).not.toContainText("Error");
    await expect(toast).toHaveAttribute("role", "alert");
    expect(await ui.btnFocus.boundingBox(), "плашка не сдвигает кнопки").toEqual(before);

    await toast.getByRole("button", { name: "Скрыть" }).click();
    await expect(toast).toHaveCount(0);
  });
});

test.describe("план", () => {
  test("сводка на своей строке, полоса растёт с сделанными помидорами", async ({ page, request }, info) => {
    const ui = await boot(request, page, { now: "08:00", blocks: DAY_BLOCKS });
    await showPlan(page);
    const summary = page.getByTestId("plan-summary");
    await expect(summary).toHaveText(/^\d+ помидор(а|ов)? · сделано 0/);
    await expect(page.getByTestId("plan-progress")).toHaveAttribute("aria-valuenow", "0");
    const lines = await summary.evaluate((el) => Math.round(el.getBoundingClientRect().height / parseFloat(getComputedStyle(el).lineHeight)));
    expect(lines, "сводка плана умещается в одну строку").toBe(1);

    await finishFocus(ui, request);
    await showPlan(page);
    await expect(summary).toContainText("сделано 1");
    await expect.poll(async () => Number(await page.getByTestId("plan-progress").getAttribute("aria-valuenow"))).toBeGreaterThan(0);
    await expectNoHorizontalScroll(page, info);
  });

  test("при открытии плана текущий помидор уже в поле зрения, даже если он глубоко в дне", async ({ page, request }) => {
    await boot(request, page, { now: "08:00", blocks: DAY_BLOCKS });
    const started = await request.post("/api/v1/rpc/start-slot", { data: { idx: 12 } });
    expect(started.ok(), await started.text()).toBe(true);
    await page.reload();
    await expect(page.getByTestId("timer-digits")).toBeVisible();
    await showPlan(page);
    const current = page.locator('[data-testid="plan-slot"][data-active="true"]');
    await expect(current).toHaveCount(1);
    await expect(current).toBeInViewport({ ratio: 1 });
  });

  test("у текущей строки время идёт рядом с названием, а подпись длительности читается целиком", async ({ page, request }) => {
    await boot(request, page, { now: "08:00" });
    const started = await request.post("/api/v1/rpc/start-slot", { data: { idx: 1 } });
    expect(started.ok(), await started.text()).toBe(true);
    await page.reload();
    await showPlan(page);
    const current = page.locator('[data-testid="plan-slot"][data-active="true"]');
    await expect(current).toBeVisible();
    const elapsed = await current.getByTestId("slot-elapsed").boundingBox();
    const title = await current.getByTestId("slot-task").boundingBox();
    expect(elapsed && title && Math.abs(elapsed.y - title.y) < 12, "время и название на одной строке").toBe(true);
    const truncated = await current.evaluate((row) =>
      Array.from(row.querySelectorAll("span")).some((s) => s.scrollWidth > s.clientWidth + 1 && s.className.includes("truncate")),
    );
    expect(truncated, "подпись «N мин · перерыв M» не обрезана").toBe(false);
  });
});

test.describe("журнал", () => {
  test("над списком помидоров — итог: сколько их, сколько фокуса и сколько засчитано", async ({ page, request }) => {
    const ui = await boot(request, page, { now: "08:00" });
    await showJournal(page, "sessions");
    await expect(page.getByTestId("sessions-summary")).toHaveCount(0);

    await finishFocus(ui, request);
    await showJournal(page, "sessions");
    await expect(page.getByTestId("sessions-summary")).toHaveText(/^1 помидор · фокус .+ · засчитано 1$/);
  });

  test("время в строке журнала отделено от названия", async ({ page, request }) => {
    const ui = await boot(request, page, { now: "08:00" });
    await finishFocus(ui, request);
    await showJournal(page, "sessions");
    const row = ui.sessionRows.first();
    const gap = await row.evaluate((el) => {
      const range = document.createRange();
      range.selectNodeContents(el.querySelector('[data-testid="session-time"]') as Element);
      const title = (el.querySelector('[data-testid="session-title"]') as Element).getBoundingClientRect();
      return title.left - range.getBoundingClientRect().right;
    });
    expect(gap, "между временем и названием есть зазор").toBeGreaterThanOrEqual(8);
  });

  test("итоги активности: цветная полоса долей и точка у каждой строки", async ({ page, request }) => {
    const clock = await reset(request, { now: "10:00", settings: { activity: { track: true, auto_focus: false, auto_break: false } } });
    const base = new Date(new Date(clock.now).getTime() - 2 * 3600_000);
    const at = (m: number) => new Date(base.getTime() + m * 60_000).toISOString();
    const seeded = await request.post("/__test/activity-segments", {
      data: [
        { started_at: at(0), ended_at: at(40), kind: "useful", category: "ai_projects", activity: "Работа с ИИ и другое", app: "code", title: "", summary: "", detector: "agent" },
        { started_at: at(40), ended_at: at(55), kind: "rest", category: "entertainment_video", activity: "", app: "chrome", title: "", summary: "развлекательное видео", detector: "agent" },
        { started_at: at(55), ended_at: at(85), kind: "remote", category: "work", activity: "Работа", app: "msrdc", title: "", summary: "", detector: "remote" },
      ],
    });
    expect(seeded.ok(), await seeded.text()).toBe(true);
    const ui = new PomodoroPage(page);
    await ui.open();
    await showJournal(page, "activity");
    const share = page.getByTestId("activity-share");
    await expect(share).toBeVisible();
    await expect(share.locator("> span")).toHaveCount(3);
    const widths = await share.locator("> span").evaluateAll((parts) => parts.map((p) => p.getBoundingClientRect().width));
    expect(widths[0], "полезное (40 мин) шире отдыха (15 мин)").toBeGreaterThan(widths[1]);
  });
});

test.describe("план без повторов", () => {
  test("сделанный помидор показывает минуты, а название повторяется только там, где оно нужно", async ({ page, request }) => {
    const title = "Отчёт для клиента";
    const tasks = {
      tasks: [{ id: "report", title, progress: "pending", is_active: true, effort_minutes: 150, priority: 3, requires_pomodoro: true }],
      topics: [],
    };
    await boot(request, page, { now: "08:00", tasks });
    const started = await request.post("/api/v1/rpc/start-slot", { data: { idx: 0 } });
    expect(started.ok(), await started.text()).toBe(true);
    await advance(request, (await getState(request)).planned_seconds + 2);
    await expect.poll(async () => (await getState(request)).completed_today).toBe(1);
    await page.reload();
    await showPlan(page);
    const row = (idx: number) => page.locator(`[data-testid="plan-slot"][data-idx="${idx}"]`);
    await expect(row(0).getByTestId("slot-elapsed")).toHaveText(/^\d+ мин$/);
    for (const idx of [0, 1, 2]) await expect(row(idx).getByTestId("slot-task")).toHaveText(title);
    await expect(row(0).getByTestId("slot-task")).not.toHaveClass("sr-only");
    await expect(row(1).getByTestId("slot-task")).not.toHaveClass("sr-only");
    await expect(row(2).getByTestId("slot-task")).toHaveClass("sr-only");
    await expect(row(2)).toContainText(/\d+ мин · перерыв \d+/);
    await openSlot(page, 2);
  });
});
