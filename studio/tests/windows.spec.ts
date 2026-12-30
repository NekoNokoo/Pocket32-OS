import { mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { basename, join } from 'node:path';
import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

test.skip(process.platform !== 'win32', 'Uses the native Win32 adapter');
const fixture = useBridgeFixture();

test('reads Windows telemetry and launches a locally approved application', async ({ browser }, testInfo) => {
  const windows = process.env.SystemRoot;
  if (!windows) throw new Error('SystemRoot is required on Windows');
  const markerName = 'Pocket32 action marker.txt';
  const marker = 'Created by the application action from Pocket Simulator.';
  const source = testInfo.outputPath(markerName);
  const destination = testInfo.outputPath('Copied by Pocket32');
  await mkdir(destination, { recursive: true });
  await writeFile(source, marker);
  const { proc, origin, studioCode, deviceCode } = await fixture.launch('windows-profile.json', '0', {
    registration: [
      '--kind', 'application', '--id', 'app.copy', '--label', 'Копирование файла',
      '--path', join(windows, 'System32', 'xcopy.exe'), '--arg', source, '--arg', destination, '--arg', '/y',
    ],
  });
  try {
    const studio = await browser.newPage();
    await studio.goto(origin + '/studio');
    await pair(studio, studioCode);
    await expect(studio.getByText('Windows', { exact: true })).toBeVisible();
    await expect(studio.getByText('Mock Mode')).toHaveCount(0);
    if (proc.pid === undefined) throw new Error('Bridge PID is unavailable');
    await studio.getByRole('button', { name: 'Процессы' }).click();
    const processes = studio.getByRole('dialog', { name: 'Процессы' });
    const bridgeName = basename(proc.spawnfile);
    await processes.getByLabel('Имя процесса').fill(bridgeName.toUpperCase());
    await processes.getByRole('button', { name: 'Найти' }).click();
    const bridgeProcess = processes.getByRole('row').filter({ has: studio.getByRole('cell', { name: String(proc.pid), exact: true }) });
    await expect(bridgeProcess.getByRole('cell', { name: bridgeName, exact: true })).toBeVisible();
    await expect(bridgeProcess.getByRole('cell').nth(2)).toHaveText(/^[1-9]\d*$/);
    await processes.getByRole('button', { name: 'Закрыть' }).click();

    const simulator = await browser.newPage();
    await simulator.goto(origin + '/simulator');
    await pair(simulator, deviceCode);
    for (const label of ['Процессор', 'Память']) {
      await expect(simulator.locator('.readings div').filter({ has: simulator.getByText(label, { exact: true }) }).locator('dd')).toHaveText(/^\d{1,3}%$/);
    }
    await expect(simulator.locator('.readings div').filter({ hasText: 'Частота CPU' }).locator('dd')).toHaveText(/^(?:[1-9]\d* МГц|Недоступно)$/);
    const vram = simulator.locator('.readings div').filter({ hasText: 'Видеопамять' }).locator('dd');
    await expect(vram).toHaveText(/^(?:\d{1,3}%|Недоступно)$/);
    for (const label of ['Всего RAM', 'Занято RAM', 'Доступно RAM', 'Системный диск · всего', 'Системный диск · свободно']) {
      await expect(simulator.locator('.readings div').filter({ hasText: label }).locator('dd')).toHaveText(/^\d+\.\d ГиБ$/);
    }
    for (const label of ['Чтение системного диска', 'Запись системного диска', 'Приём по сети', 'Передача по сети']) {
      await expect(simulator.locator('.readings div').filter({ hasText: label }).locator('dd')).toHaveText(/^(?:\d+\.\d МиБ\/с|Недоступно)$/);
    }
    await expect(simulator.locator('.readings div').filter({ hasText: 'Физическая сеть ПК' }).locator('dd')).toHaveText(/^(?:Подключено|Отключено)$/);
    await expect(simulator.locator('.readings div').filter({ hasText: 'Время работы ПК' }).locator('dd')).toHaveText(/^(?:\d+ д )?\d{2}:\d{2}$/);
    await expect(simulator.locator('.readings div').filter({ hasText: 'Питание ПК' }).locator('dd')).toHaveText(/^(?:От батареи|От сети|Заряжается|Недоступно)$/);
    await expect(simulator.locator('.readings div').filter({ hasText: 'Заряд ПК' }).locator('dd')).toHaveText(/^(?:\d{1,3}%|Недоступно)$/);
    await expect(simulator.getByText('Mock Mode')).toHaveCount(0);

    await studio.getByRole('button', { name: 'Добавить страницу' }).click();
    await studio.getByLabel('Название страницы').fill('Действия Windows');
    await studio.getByLabel('Название профиля').fill('Windows проверка');
    await studio.getByRole('button', { name: 'Действие', exact: true }).click();
    await expect(studio.getByRole('combobox', { name: 'Действие', exact: true })).toHaveValue('app.copy');
    await studio.getByLabel('Подпись виджета').fill('Скопировать файл');
    await studio.getByLabel('Нажатие').selectOption('home.short');
    await studio.getByLabel('Назначение').selectOption({ label: 'Действия Windows' });
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();

    await expect(simulator.getByText('Windows проверка', { exact: true })).toBeVisible();
    const action = simulator.getByRole('region', { name: 'Экран X4 Pro' }).getByRole('button', { name: 'Скопировать файл' });
    await simulator.getByRole('button', { name: 'Home', exact: true }).press('Space');
    await expect(action).toBeEnabled();
    const copied = join(destination, markerName);
    await expect(readFile(copied, 'utf8')).rejects.toMatchObject({ code: 'ENOENT' });
    await action.click();
    await expect(simulator.getByText('Приложение запущено', { exact: true })).toBeVisible();
    await expect.poll(async () => {
      try {
        return await readFile(copied, 'utf8');
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code === 'ENOENT') return undefined;
        throw error;
      }
    }).toBe(marker);
  } finally {
    await stop(proc);
  }
});

test('runs an approved PowerShell script and a Studio macro from the Windows simulator', async ({ browser }, testInfo) => {
  const script = testInfo.outputPath('Pocket32 local action.ps1');
  const marker = testInfo.outputPath('script-result.txt');
  await writeFile(script, [
    "$ErrorActionPreference = 'Stop'",
    "Set-Content -LiteralPath (Join-Path $PSScriptRoot 'script-result.txt') -Value 'done' -NoNewline",
    '[Console]::Out.WriteLine("stdout from native PowerShell")',
    '[Console]::Error.WriteLine("stderr from native PowerShell")',
    '',
  ].join('\r\n'));
  const { proc, origin, studioCode, deviceCode } = await fixture.launch('windows-script.json', '0', {
    registration: ['--kind', 'script', '--id', 'script.test', '--label', 'Проверочный сценарий', '--path', script],
  }, [], {
    PSExecutionPolicyPreference: 'RemoteSigned',
  });
  try {
    const studio = await browser.newPage();
    await studio.goto(origin + '/studio');
    await pair(studio, studioCode);
    await expect(studio.getByText('Windows', { exact: true })).toBeVisible();
    await studio.getByRole('button', { name: 'Действие', exact: true }).click();
    await expect(studio.getByRole('combobox', { name: 'Действие', exact: true })).toHaveValue('script.test');
    await studio.getByLabel('Подпись виджета').fill('Запустить сценарий');
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();

    const simulator = await browser.newPage();
    await simulator.goto(origin + '/simulator');
    await pair(simulator, deviceCode);
    const screen = simulator.getByRole('region', { name: 'Экран X4 Pro' });
    await screen.getByRole('button', { name: 'Запустить сценарий' }).click();
    await expect(simulator.getByText('Сценарий завершён', { exact: true })).toBeVisible();
    expect(await readFile(marker, 'utf8')).toBe('done');
    await expect(simulator.getByText('stdout from native PowerShell')).toHaveCount(0);

    await studio.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
    await studio.getByRole('region', { name: 'Экран X4 Pro' }).getByRole('button', { name: 'Запустить сценарий' }).click();
    await studio.getByRole('group', { name: 'Подтверждение запуска' }).getByRole('button', { name: 'Запустить' }).click();
    const report = studio.getByLabel('Вывод сценария');
    await expect(report.getByText('Код завершения 0')).toBeVisible();
    await expect(report.getByText('stdout from native PowerShell')).toBeVisible();
    await expect(report.getByText('stderr from native PowerShell')).toBeVisible();
    await studio.getByRole('button', { name: 'Вернуться к редактору' }).click();
    await rm(marker);

    await studio.getByRole('button', { name: 'Макросы', exact: true }).click();
    const macros = studio.getByRole('dialog', { name: 'Макросы' });
    await macros.getByRole('button', { name: 'Новый макрос' }).click();
    await macros.getByLabel('Название макроса').fill('Проверочный макрос');
    await macros.getByRole('button', { name: 'Добавить задержку' }).click();
    await macros.getByLabel('Задержка шага 1, мс').fill('50');
    await macros.getByRole('button', { name: 'Добавить действие' }).click();
    await macros.getByRole('button', { name: 'Сохранить', exact: true }).click();
    await expect(macros.getByText('Макрос сохранён')).toBeVisible();
    await macros.getByRole('button', { name: 'Закрыть' }).click();

    await studio.getByRole('region', { name: 'Экран X4 Pro' }).getByRole('button', { name: 'Запустить сценарий' }).click();
    await studio.getByRole('combobox', { name: 'Действие', exact: true }).selectOption({ label: 'Проверочный макрос' });
    await studio.getByLabel('Подпись виджета').fill('Запустить макрос');
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 3')).toBeVisible();
    await screen.getByRole('button', { name: 'Запустить макрос' }).click();
    await expect(simulator.getByText('Макрос выполнен', { exact: true })).toBeVisible();
    expect(await readFile(marker, 'utf8')).toBe('done');
  } finally {
    await stop(proc);
  }
});
