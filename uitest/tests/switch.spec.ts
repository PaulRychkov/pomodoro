import { expect, test, type Locator, type Page } from "@playwright/test";
import { advance, getState, showPlan, showTimer } from "./helpers";
import { boot, committed, readPlan, slotAt } from "./plan-helpers";

const control = (page: Page, idx: number): Locator => slotAt(page, idx).getByTestId("slot-control");
const taskOf = (page: Page, idx: number): Locator => slotAt(page, idx).getByTestId("slot-task");

async function elapsedSeconds(page: Page, idx: number): Promise<number | null> {
  const raw = await slotAt(page, idx).getAttribute("data-elapsed");
  return raw === null || raw === "" ? null : Number(raw);
}

async function expectElapsedBetween(page: Page, idx: number, min: number, max: number): Promise<void> {
  await expect
    .poll(async () => (await elapsedSeconds(page, idx)) ?? -1, { message: `время слота #${idx}` })
    .toBeGreaterThanOrEqual(min);
  expect((await elapsedSeconds(page, idx)) ?? -1).toBeLessThanOrEqual(max);
}

test.describe("запуск помидоров из списка", () => {
  test("другой помидор из плана: текущий встаёт на паузу, время видно только у запускавшихся", async ({
    page,
    request,
  }) => {
    const ui = await boot(request, page, { now: "08:00" });
    await showPlan(page);
    const slots = committed(await readPlan(page));
    expect(slots.length).toBeGreaterThan(4);
    for (const s of slots) {
      await expect(slotAt(page, s.idx).getByTestId("slot-elapsed")).toHaveText("");
    }
    const firstTask = slots[0].task;
    const chosenTask = slots[3].task;

    await expect(control(page, 0)).toHaveAttribute("data-action", "start");
    await control(page, 0).click();
    await expect(ui.phaseTitle).toContainText("Фокус");
    await expect(slotAt(page, 0)).toHaveAttribute("data-session-state", "running");
    await expect(control(page, 0)).toHaveAttribute("data-action", "pause");

    await advance(request, 300);
    await expectElapsedBetween(page, 0, 300, 330);

    await control(page, 3).click();
    await expect(slotAt(page, 0)).toHaveAttribute("data-session-state", "running");
    await expect(taskOf(page, 0)).toHaveText(chosenTask);
    await expect(ui.nowTitle).toHaveText(chosenTask);
    await expect(slotAt(page, 1)).toHaveAttribute("data-session-state", "paused");
    await expect(taskOf(page, 1)).toHaveText(firstTask);
    await expect(control(page, 1)).toHaveAttribute("data-action", "start");
    await expectElapsedBetween(page, 1, 300, 330);
    for (const s of slots.slice(2)) {
      await expect(slotAt(page, s.idx).getByTestId("slot-elapsed")).toHaveText("");
    }
    const running = await getState(request);
    expect(running.phase).toBe("focus");
    expect(running.paused).toBe(false);

    await advance(request, 60);
    await expectElapsedBetween(page, 0, 60, 90);
    await control(page, 1).click();
    await expect(taskOf(page, 0)).toHaveText(firstTask);
    await expect(slotAt(page, 0)).toHaveAttribute("data-session-state", "running");
    await expectElapsedBetween(page, 0, 300, 340);
    await expect(taskOf(page, 1)).toHaveText(chosenTask);
    await expect(slotAt(page, 1)).toHaveAttribute("data-session-state", "paused");
    await expectElapsedBetween(page, 1, 60, 90);

    await control(page, 0).click();
    await expect(slotAt(page, 0)).toHaveAttribute("data-session-state", "paused");
    await expect(control(page, 0)).toHaveAttribute("data-action", "resume");
    expect((await getState(request)).paused).toBe(true);
    await control(page, 0).click();
    await expect(slotAt(page, 0)).toHaveAttribute("data-session-state", "running");
    expect((await getState(request)).paused).toBe(false);
  });

  test("отложенный помидор продолжается главной кнопкой после завершения другого", async ({ page, request }) => {
    const ui = await boot(request, page, { now: "08:00" });
    const slots = committed(await readPlan(page));
    const firstTask = slots[0].task;

    await ui.startFocus();
    const planned = (await getState(request)).planned_seconds;
    await advance(request, 120);
    await showPlan(page);
    await expectElapsedBetween(page, 0, 120, 150);

    await control(page, 2).click();
    await expect(slotAt(page, 1)).toHaveAttribute("data-session-state", "paused");
    const second = await getState(request);
    await advance(request, second.remaining_seconds + 2);
    await expect(page.getByTestId("day-counter")).toHaveAttribute("data-completed", "1");

    await expect(slotAt(page, 0)).toHaveAttribute("data-done", "true");
    await expect(slotAt(page, 0)).toHaveAttribute("data-session-state", "done");
    await expect(slotAt(page, 0).getByTestId("slot-elapsed")).not.toHaveText("");
    await expect(taskOf(page, 1)).toHaveText(firstTask);
    await expect(slotAt(page, 1)).toHaveAttribute("data-active", "true");
    await showTimer(page);
    await expect(ui.btnFocus).toHaveText(/Продолжить/);
    const idle = await ui.seconds();
    expect(idle).toBeLessThanOrEqual(planned - 120);
    expect(idle).toBeGreaterThan(planned - 160);

    await ui.btnFocus.click();
    await expect(slotAt(page, 1)).toHaveAttribute("data-session-state", "running");
    const resumed = await getState(request);
    expect(resumed.phase).toBe("focus");
    expect(resumed.remaining_seconds).toBeLessThanOrEqual(planned - 120);
    expect(resumed.remaining_seconds).toBeGreaterThan(planned - 160);
    await expect(ui.nowTitle).toHaveText(firstTask);
  });
});
