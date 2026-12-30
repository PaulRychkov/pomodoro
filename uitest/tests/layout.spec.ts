import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { PomodoroPage, advance, closeSlot, getState, openSlot, reset, showJournal, showPlan, showTimer } from "./helpers";
import { isMobile } from "./plan-helpers";

const TOPICS = [
  { id: "topic-a", name: "Очень длинное название темы верхнего уровня для проверки переноса и обрезки текста", parent_id: null },
  { id: "topic-b", name: "Развитие", parent_id: null },
  { id: "topic-c", name: "Вложенная тема с достаточно длинным именем, чтобы не поместиться в одну строку", parent_id: "topic-b" },
];

const TITLES = [
  "Подготовить квартальный отчёт по эффективности работы отдела закупок и согласовать правки в договоре поставки №47/Б-2026",
  "Разобрать входящую почту, ответить всем, кто писал за выходные, и не забыть про счёт от бухгалтерии!!!",
  "Читать_документацию_по_Kubernetes_и_Terraform_СверхДлинноеНазваниеБезПробелов_ЕщёДлиннее_И_ЕщёДлиннее_И_ЕщёДлиннее",
  "Английский: Past Perfect Continuous против Present Perfect, разобрать сорок примеров и записать голосовые",
  "Слепая печать (тренажёр, двадцать минут, потом тест на скорость и ошибки, результат записать в таблицу)",
  "Звонок",
  "Согласование макетов с дизайнером, юристом, заказчиком и тем человеком, который всегда всё меняет в последний момент",
  "Работа с ИИ и другое",
];

const messyTasks = TITLES.map((title, i) => ({
  id: `messy-${i}`,
  title,
  topic_id: TOPICS[i % TOPICS.length].id,
  progress: "pending",
  is_active: true,
  effort_minutes: 120 + (i % 3) * 30,
  priority: 1 + (i % 3),
  requires_pomodoro: true,
}));

const manyTasks = Array.from({ length: 200 }, (_, i) => ({
  id: `many-${i}`,
  title: `${TITLES[i % TITLES.length]} · задача ${i + 1}`,
  topic_id: TOPICS[i % TOPICS.length].id,
  progress: "pending",
  is_active: true,
  effort_minutes: 25,
  priority: 1 + (i % 3),
  requires_pomodoro: true,
}));

const SETTLE_MS = 300;

async function seedSessions(request: APIRequestContext, count: number): Promise<void> {
  for (let i = 0; i < count; i++) {
    const started = await request.post("/api/v1/rpc/start-focus", { data: { label: TITLES[i % TITLES.length] } });
    expect(started.ok(), await started.text()).toBe(true);
    await advance(request, 1501);
    await expect.poll(async () => (await getState(request)).phase).toBe("idle");
  }
}

async function seedActivity(request: APIRequestContext): Promise<void> {
  const clock = await (await request.get("/__test/clock")).json();
  const base = new Date(new Date(clock.now).getTime() - 3 * 3600_000);
  const at = (m: number) => new Date(base.getTime() + m * 60_000).toISOString();
  const res = await request.post("/__test/activity-segments", {
    data: [
      { started_at: at(0), ended_at: at(40), kind: "useful", category: "ai_projects", activity: TITLES[0], app: "code", title: "", summary: TITLES[2], detector: "agent" },
      { started_at: at(40), ended_at: at(46), kind: "idle", category: "ai_projects", activity: TITLES[3], app: "code", title: "", summary: "неактивный экран", detector: "input", paused_session: true, session_id: "6f0d3c2e-1b7a-4d8e-9c55-2a6b1f0e9d11" },
      { started_at: at(46), ended_at: at(70), kind: "rest", category: "entertainment_video", activity: TITLES[6], app: "chrome", title: "", summary: "", detector: "agent" },
    ],
  });
  expect(res.ok(), await res.text()).toBe(true);
}

async function overflowing(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const limit = window.innerWidth + 1;
    const bad: string[] = [];
    for (const el of Array.from(document.querySelectorAll("body *"))) {
      const r = el.getBoundingClientRect();
      if (r.width === 0 || r.height === 0) continue;
      if (r.right > limit || r.left < -1) {
        const owner = el.closest("[data-testid]")?.getAttribute("data-testid") ?? "";
        bad.push(`${el.tagName.toLowerCase()}[${owner}] ${Math.round(r.left)}..${Math.round(r.right)} из ${window.innerWidth}`);
      }
    }
    return bad.slice(0, 10);
  });
}

async function smallTargets(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const selector = 'button, [role="tab"], [role="switch"], input:not([type="range"]), select, a[href]';
    const bad: string[] = [];
    for (const el of Array.from(document.querySelectorAll(selector))) {
      const r = el.getBoundingClientRect();
      if (r.width === 0 || r.height === 0 || getComputedStyle(el).visibility === "hidden") continue;
      if (r.height < 44 || r.width < 44) {
        const label = el.getAttribute("data-testid") ?? el.getAttribute("aria-label") ?? el.textContent?.trim().slice(0, 24) ?? "";
        bad.push(`${el.tagName.toLowerCase()}[${label}] ${Math.round(r.width)}x${Math.round(r.height)}`);
      }
    }
    return bad.slice(0, 10);
  });
}

async function scaleText(page: Page, factor: number): Promise<void> {
  await page.addStyleTag({ content: `:root{--ts:${factor}}` });
  await page.waitForTimeout(SETTLE_MS);
}

async function visitEveryScreen(page: Page, ui: PomodoroPage, check: (name: string) => Promise<void>): Promise<void> {
  await check("таймер");
  await showPlan(page);
  await check("план");
  await openSlot(page, 0);
  await check("редактор помидора");
  await closeSlot(page);
  await showJournal(page, "sessions");
  await check("журнал: помидоры");
  await showJournal(page, "activity");
  await check("журнал: активность");
  await showTimer(page);
  await ui.gotoSettings();
  await check("настройки");
  await ui.gotoTimer();
}

const PHONES = [
  { width: 360, height: 740 },
  { width: 412, height: 915 },
];

for (const size of PHONES) {
  for (const scale of [1, 1.3]) {
    test(`телефон ${size.width}×${size.height}, шрифт ×${scale}: длинные данные не вылезают, цели нажатия не меньше 44`, async ({
      page,
      request,
    }, info) => {
      test.skip(!isMobile(info), "проверка узкого экрана");
      test.setTimeout(120_000);
      await page.setViewportSize(size);
      await reset(request, { now: "08:00", tasks: { tasks: messyTasks, topics: TOPICS }, settings: { activity: { track: true, auto_focus: false, auto_break: false } } });
      await seedSessions(request, 4);
      await seedActivity(request);
      const ui = new PomodoroPage(page);
      await ui.open();
      await scaleText(page, scale);

      await visitEveryScreen(page, ui, async (name) => {
        expect(await overflowing(page), `выходит за ширину экрана: ${name}`).toEqual([]);
        expect(await smallTargets(page), `мелкие цели нажатия: ${name}`).toEqual([]);
      });
    });
  }
}

test("десктоп 980×700: кнопки, счётчик, точки дня и план видны без прокрутки и без лишних кликов", async ({ page, request }, info) => {
  test.skip(isMobile(info), "проверка широкого окна");
  await page.setViewportSize({ width: 980, height: 700 });
  await reset(request, { now: "08:00" });
  const ui = new PomodoroPage(page);
  await ui.open();
  for (const id of ["phase-title", "timer-digits", "btn-focus", "btn-break", "day-counter", "nav-settings", "nav-timer"]) {
    await expect(page.getByTestId(id), id).toBeInViewport({ ratio: 1 });
  }
  await expect(page.getByTestId("day-dot").first()).toBeInViewport({ ratio: 1 });
  await expect(page.getByTestId("plan-slot").first()).toBeInViewport({ ratio: 1 });
  expect(await overflowing(page)).toEqual([]);

  await ui.startFocus();
  for (const id of ["btn-pause", "btn-complete", "btn-stop", "credit-hint"]) {
    await expect(page.getByTestId(id), id).toBeInViewport({ ratio: 1 });
  }
});

const LANDSCAPE = [
  { width: 800, height: 360 },
  { width: 640, height: 340 },
  { width: 915, height: 412 },
];

async function expectWhole(page: Page, ids: string[]): Promise<void> {
  for (const id of ids) {
    await expect(page.getByTestId(id), id).toBeInViewport({ ratio: 1 });
  }
  expect(await overflowing(page)).toEqual([]);
}

async function expectRightOfRing(page: Page, ids: string[]): Promise<void> {
  const digits = (await page.getByTestId("timer-digits").boundingBox())!;
  for (const id of ids) {
    const box = (await page.getByTestId(id).boundingBox())!;
    expect(box.x, `${id} правее кольца`).toBeGreaterThan(digits.x + digits.width);
  }
}

async function expectTouchHeight(page: Page, ids: string[]): Promise<void> {
  for (const id of ids) {
    const box = (await page.getByTestId(id).boundingBox())!;
    expect(box.height, `высота ${id}`).toBeGreaterThanOrEqual(44);
  }
}

for (const size of LANDSCAPE) {
  for (const scale of [1, 1.3]) {
    test(`телефон боком ${size.width}×${size.height}, шрифт ×${scale}: таймер в две колонки, кнопки видны без прокрутки`, async ({
      page,
      request,
    }, info) => {
      test.skip(!isMobile(info), "проверка телефона, повёрнутого боком");
      test.setTimeout(120_000);
      await page.setViewportSize(size);
      await reset(request, { now: "08:00", tasks: { tasks: messyTasks, topics: TOPICS }, settings: { activity: { track: true, auto_focus: false, auto_break: false } } });
      await seedSessions(request, 4);
      await seedActivity(request);
      const ui = new PomodoroPage(page);
      await ui.open();
      await scaleText(page, scale);
      const summary = scale === 1 ? ["now-title", "day-counter", "day-progress"] : [];

      await expectWhole(page, ["phase-title", "timer-digits", "btn-focus", "btn-break", ...summary]);
      await expectRightOfRing(page, ["phase-title", "now-title", "btn-focus", "btn-break", "day-counter"]);
      await expectTouchHeight(page, ["btn-focus", "btn-break"]);

      await ui.startFocus();
      await expectWhole(page, ["phase-title", "timer-digits", "btn-pause", "btn-complete", "btn-stop", ...summary]);
      await expectRightOfRing(page, ["phase-title", "now-title", "btn-pause", "btn-complete", "btn-stop", "day-counter"]);
      await expectTouchHeight(page, ["btn-pause", "btn-complete", "btn-stop"]);

      await page.getByTestId("btn-pause").click();
      await expect(page.getByTestId("paused-label")).toBeVisible();
      await expectWhole(page, ["timer-digits", "paused-label", "btn-pause", "btn-complete", "btn-stop"]);

      await page.getByTestId("btn-stop").click();
      await page.getByTestId("btn-break").click();
      await expect(page.getByTestId("btn-skip-break")).toBeVisible();
      await expectWhole(page, ["phase-title", "timer-digits", "btn-pause", "btn-skip-break", "btn-stop", ...summary]);

      await visitEveryScreen(page, ui, async (name) => {
        expect(await overflowing(page), `выходит за ширину экрана: ${name}`).toEqual([]);
      });
    });
  }
}

for (const scale of [1, 1.3]) {
  test(`десктоп 720×480, шрифт ×${scale}: длинные данные не вылезают`, async ({ page, request }, info) => {
    test.skip(isMobile(info), "проверка широкого окна");
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 720, height: 480 });
    await reset(request, { now: "08:00", tasks: { tasks: messyTasks, topics: TOPICS }, settings: { activity: { track: true, auto_focus: false, auto_break: false } } });
    await seedSessions(request, 4);
    await seedActivity(request);
    const ui = new PomodoroPage(page);
    await ui.open();
    await scaleText(page, scale);
    await visitEveryScreen(page, ui, async (name) => {
      expect(await overflowing(page), `выходит за ширину окна: ${name}`).toEqual([]);
    });
  });
}

test("двести задач: план показывает все слоты, редактор и дерево задач открываются", async ({ page, request }) => {
  test.setTimeout(120_000);
  await reset(request, { now: "05:50", tasks: { tasks: manyTasks, topics: TOPICS } });
  const ui = new PomodoroPage(page);
  await ui.open();
  await showPlan(page);
  const api = (await (await request.get("/api/v1/rpc/day-plan")).json()) as unknown[];
  expect(api.length).toBeGreaterThan(40);
  await expect(page.getByTestId("plan-slot")).toHaveCount(api.length);
  expect(await overflowing(page)).toEqual([]);

  await openSlot(page, 0);
  await expect(page.getByTestId("picker-node").first()).toBeVisible();
  expect(await page.getByTestId("picker-node").count()).toBeGreaterThan(20);
  expect(await overflowing(page)).toEqual([]);
  await closeSlot(page);

  await page.getByTestId("plan-slot").last().scrollIntoViewIfNeeded();
  await expect(page.getByTestId("plan-slot").last()).toBeInViewport();
});
