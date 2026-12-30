import fixture from '../../protocol/testdata/startup-save.json' with { type: 'json' };
import { test, expect } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('keeps the existing sensor port and configures Windows startup without sending a path', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('startup.json');
  let saved: unknown;
  const panels:string[]=[];
  try {
    await page.routeWebSocket('**/ws', ws => {
      const server = ws.connectToServer();
      server.onMessage(data => {
        const message = JSON.parse(String(data));
        if (message.type === 'hello') message.payload.mode = 'windows';
        if (message.type === 'telemetry.snapshot') message.payload.metrics['cpu.temperature.celsius'] = { status: 'ok', value: 48 };
        ws.send(JSON.stringify(message));
      });
      ws.onMessage(data => {
        const message = JSON.parse(String(data));
        if (message.type === 'desktop.open') {
          expect(Object.keys(message.payload)).toEqual(['panel']);
          panels.push(message.payload.panel);
          ws.send(JSON.stringify({...message,type:'desktop.opened'}));
          return;
        }
        if (message.type === 'startup.probe') {
          expect(message.payload).toEqual({port:8085});
          ws.send(JSON.stringify({...message,type:'startup.probed',payload:{available:true}}));
          return;
        }
        if (message.type === 'startup.get' || message.type === 'startup.save') {
          if (message.type === 'startup.save') saved = message.payload;
          ws.send(JSON.stringify({ ...message, type: 'startup.state', payload: saved ?? { login: false, tray: true, monitor: false, port: 8085 } }));
        } else server.send(data);
      });
    });
    await page.setViewportSize({ width: 1366, height: 768 });
    await page.emulateMedia({ colorScheme: 'dark' }); await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await expect(page.getByRole('button', { name: 'Добавить приложение' })).toBeInViewport();
    await page.getByRole('button',{name:'Устройства'}).click();
    await page.getByRole('button',{name:'Настроить подключение'}).click();
    await expect.poll(()=>panels).toEqual(['setup']);
    await page.keyboard.press('Escape');
    await page.getByRole('button', { name: 'Запуск и мониторинг' }).click({ timeout: 3000 });
    await expect(page.getByLabel('Порт LibreHardwareMonitor')).toHaveValue('8085');
    await page.getByRole('button',{name:'Обновления Pocket32'}).click();
    await expect.poll(()=>panels).toEqual(['setup','updates']);
    await page.getByRole('button',{name:'Проверить датчики'}).click({timeout:2000});
    await expect(page.getByText('Датчики доступны')).toBeVisible();
    expect(saved).toBeUndefined();
    await page.getByLabel('Запускать Pocket32 при входе в Windows').check();
    await page.getByLabel('Запускать LibreHardwareMonitor вместе с Pocket32').check();
    await expect(page.getByText('48 °C', { exact: true })).toBeVisible();
    if (process.env.CAPTURE) await page.screenshot({path: '../out/studio-ux/settings.png'});
    await page.getByRole('button', { name: 'Выбрать EXE и сохранить' }).click();
    await expect(page.getByText('Настройки сохранены')).toBeVisible();
    expect(saved).toEqual(fixture);
    await page.getByLabel('Запускать Pocket32 при входе в Windows').uncheck();
    await page.getByLabel('Получать показания с этого компьютера').uncheck();
    await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
    await expect.poll(() => saved).toEqual({ login: false, tray: true, monitor: false, choose: false, port: 0 });
  } finally { await stop(proc); }
});
