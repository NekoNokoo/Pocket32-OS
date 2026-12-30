import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('publishes a layout and executes its action on an independently paired simulator', async ({ browser }) => {
  const { proc, origin, studioCode, deviceCode } = await launch('integration.json');
  try {
    const operator = await browser.newContext();
    const device = await browser.newContext();
    try {
      const studio = await operator.newPage();
      const simulator = await device.newPage();
      let holdTelemetry = false;
      await simulator.routeWebSocket('**/ws', route => {
        const server = route.connectToServer();
        server.onMessage(message => {
          if (holdTelemetry && typeof message === 'string' && JSON.parse(message).type === 'telemetry.snapshot') return;
          route.send(message);
        });
      });
      await studio.goto(origin + '/studio');
      await simulator.goto(origin + '/simulator');
      await pair(studio, studioCode);
      await pair(simulator, deviceCode);
      const screen = simulator.getByRole('region', { name: 'Экран X4 Pro' });
      await expect(screen.getByRole('button', { name: 'Проверить отклик' })).toBeEnabled();
      await expect(simulator.getByText('Mock Mode')).toBeVisible();
      await expect(screen.locator('canvas')).toHaveAttribute('width', '480');
      await expect(screen.locator('canvas')).toHaveAttribute('height', '800');
      await expect(screen.locator('canvas')).toHaveAttribute('data-refresh', /^(full|partial)$/);
      await expect.poll(() => screen.locator('canvas').evaluate(canvas => {
        const data = (canvas as HTMLCanvasElement).getContext('2d')!.getImageData(0, 0, 480, 800).data;
        let hasInk = false;
        let hasPaper = false;
        for (let i = 0; i < data.length; i += 4) {
          if (data[i] !== data[i + 1] || data[i] !== data[i + 2] || data[i + 3] !== 255) return false;
          hasInk ||= data[i] === 0;
          hasPaper ||= data[i] === 255;
        }
        return hasInk && hasPaper;
      })).toBe(true);

      await studio.getByRole('button', { name: 'Проверить отклик', exact: true }).last().click();
      await studio.getByLabel('Подпись виджета').fill('Проверка связи');
      await studio.getByRole('button', { name: 'Отправить на ридер' }).click();
      await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();
      await screen.getByRole('button', { name: 'Проверка связи' }).click();
      await expect(simulator.getByText('Bridge ответил')).toBeVisible();

      holdTelemetry = true;
      const updatedAt = simulator.locator('time');
      await expect(updatedAt).toHaveAttribute('datetime', /T/);
      await expect(simulator.getByText('Телеметрия устарела')).toBeVisible({ timeout: 7_000 });
      const oldTimestamp = await updatedAt.getAttribute('datetime');
      const cpuReading = simulator.locator('.readings div').filter({ hasText: 'Процессор' }).locator('dd');
      const oldCPU = await cpuReading.textContent();
      await simulator.getByRole('button', { name: 'Разорвать связь' }).click();
      await expect(screen.getByRole('button', { name: 'Проверка связи' })).toBeDisabled();
      await expect(simulator.getByText('Телеметрия устарела')).toBeVisible();
      await simulator.getByRole('button', { name: 'Восстановить связь' }).click();
      await expect(screen.getByRole('button', { name: 'Проверка связи' })).toBeEnabled();
      await expect(simulator.getByText('Телеметрия устарела')).toBeVisible();
      await expect(updatedAt).toHaveAttribute('datetime', oldTimestamp!);
      await expect(cpuReading).toHaveText(oldCPU!);
      holdTelemetry = false;
      await expect(simulator.getByText('Телеметрия устарела')).toHaveCount(0);
      await expect(updatedAt).not.toHaveAttribute('datetime', oldTimestamp!);

      await simulator.getByRole('slider', { name: /Задержка E/ }).press('End');
      await simulator.getByRole('button', { name: 'Правая кнопка', exact: true }).press('Space');
      const newScreenAction = screen.getByRole('button', { name: 'Проверить отклик' });
      await expect(newScreenAction).toBeDisabled({ timeout: 450 });
      await expect(screen.getByText('Управление', { exact: true })).toBeVisible();
      await simulator.getByRole('button', { name: 'Power', exact: true }).click();
      await expect(simulator.getByText('Устройство спит')).toBeVisible();
      await simulator.getByRole('button', { name: 'Power', exact: true }).click();
      await expect(screen.getByText('Управление', { exact: true })).toBeVisible();

      await studio.getByRole('button', { name: 'Добавить страницу' }).click();
      await studio.getByLabel('Название страницы').fill('Пульт');
      await studio.getByRole('button', { name: 'Действие', exact: true }).click();
      await studio.getByLabel('Подпись виджета').fill('Диагностика');
      await studio.getByLabel('Ширина').fill('240');
      await studio.getByLabel('Ориентация').selectOption('landscape');
      await studio.getByLabel('Нажатие').selectOption('home.short');
      await studio.getByLabel('Назначение').selectOption({ label: 'Пульт' });
      await studio.getByLabel('Нажатие').selectOption('right.double');
      await studio.getByLabel('Назначение').selectOption('action:demo.ping');
      await studio.getByRole('button', { name: 'Отправить на ридер' }).click();
      await expect(studio.getByText('Опубликована ревизия 3')).toBeVisible();
      await expect(screen.locator('canvas')).toHaveAttribute('width', '800');
      await expect(screen.locator('canvas')).toHaveAttribute('height', '480');
      await simulator.getByRole('button', { name: 'Home', exact: true }).press('Space');
      await expect(screen.getByRole('button', { name: 'Диагностика' })).toBeEnabled();

      const rightKey = simulator.getByRole('button', { name: 'Правая кнопка', exact: true });
      const power = simulator.getByRole('button', { name: 'Power', exact: true });
      await rightKey.click();
      await power.click();
      await expect(screen.getByText('Устройство спит')).toBeVisible();
      await expect(screen.locator('canvas')).toHaveAttribute('data-refresh', 'full');
      await power.click();
      await expect(screen.getByRole('button', { name: 'Диагностика' })).toBeEnabled();
      await rightKey.click();
      await expect(screen.getByText('Обзор', { exact: true })).toBeVisible();
    } finally {
      await Promise.all([operator.close(), device.close()]);
    }
  } finally {
    await stop(proc);
  }
});

test('reconnects if Bridge authenticates without delivering the first profile', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('missing-first-profile.json');
  try {
    let connections = 0;
    let firstProfileDropped = false;
    await page.clock.install();
    await page.routeWebSocket('**/ws', route => {
      const attempt = ++connections;
      const server = route.connectToServer();
      server.onMessage(message => {
        if (attempt === 1 && typeof message === 'string' && JSON.parse(message).type === 'profile.snapshot') {
          firstProfileDropped = true;
          return;
        }
        route.send(message);
      });
    });
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await expect.poll(() => firstProfileDropped).toBe(true);
    await expect.poll(() => page.evaluate(() => sessionStorage.getItem('pocket32.session.studio'))).toBeTruthy();
    await expect(page.getByText('Bridge подключён', { exact: true })).toHaveCount(0);

    await page.clock.fastForward(10_000);
    await expect(page.getByText('Bridge подключён', { exact: true })).toBeVisible();
    await expect(page.getByLabel('Название профиля')).toHaveValue('Рабочий профиль');
    expect(connections).toBe(2);
  } finally {
    await stop(proc);
  }
});

test('restores a saved simulator profile after Bridge restarts without repeating an interrupted action', async ({ browser }) => {
  const first = await launch('restart.json');
  let replacement: Awaited<ReturnType<typeof launch>> | undefined;
  try {
    const studio = await browser.newPage();
    const simulator = await browser.newPage();
    let actionRequests = 0;
    let firstResultDropped = false;
    await simulator.routeWebSocket('**/ws', route => {
      const server = route.connectToServer();
      route.onMessage(message => {
        if (typeof message === 'string' && JSON.parse(message).type === 'action.execute') actionRequests++;
        server.send(message);
      });
      server.onMessage(message => {
        if (!firstResultDropped && typeof message === 'string' && JSON.parse(message).type === 'action.completed') {
          firstResultDropped = true;
          return;
        }
        route.send(message);
      });
    });
    await studio.goto(first.origin + '/studio');
    await pair(studio, first.studioCode);
    await studio.getByLabel('Название профиля').fill('Сохранённый профиль');
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();
    await simulator.goto(first.origin + '/simulator');
    await pair(simulator, first.deviceCode);
    const screen = simulator.getByRole('region', { name: 'Экран X4 Pro' });
    const action = screen.getByRole('button', { name: 'Проверить отклик', exact: true });

    await action.click();
    await expect.poll(() => firstResultDropped).toBe(true);
    await stop(first.proc);
    await expect(simulator.getByText('Связь прервалась. Результат запроса неизвестен.')).toBeVisible();
    await expect(action).toBeDisabled();
    replacement = await launch('restart.json', new URL(first.origin).port);
    await pair(simulator, replacement.deviceCode);
    await expect(simulator.getByText('Сохранённый профиль', { exact: true })).toBeVisible();
    await expect(action).toBeEnabled();
    expect(actionRequests).toBe(1);

    await action.click();
    await expect(simulator.getByText('Bridge ответил', { exact: true })).toBeVisible();
    expect(actionRequests).toBe(2);
  } finally {
    await stop(first.proc);
    if (replacement) await stop(replacement.proc);
  }
});

test('a newly paired Bridge can load a lower revision without silently overwriting it', async ({ page }) => {
  const previous = await launch('previous.json');
  let replacement: Awaited<ReturnType<typeof launch>> | undefined;
  try {
    await page.goto(previous.origin + '/studio');
    await pair(page, previous.studioCode);
    const title = page.getByLabel('Название профиля');
    await title.fill('Старый профиль');
    await page.getByRole('button', { name: 'Отправить на ридер' }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
    await title.fill('Незавершённый черновик');
    await stop(previous.proc);
    replacement = await launch('replacement.json', new URL(previous.origin).port);
    await pair(page, replacement.studioCode);
    await expect(page.getByRole('button', { name: 'Отправить на ридер' })).toBeDisabled();
    await page.getByRole('button', { name: 'Загрузить ревизию Bridge' }).click();
    await expect(title).toHaveValue('Рабочий профиль');
    await expect(page.getByText('Ревизия 1', { exact: true })).toBeVisible();
  } finally {
    await stop(previous.proc);
    if (replacement) await stop(replacement.proc);
  }
});
