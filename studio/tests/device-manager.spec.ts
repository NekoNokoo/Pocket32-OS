import { execFileSync, spawn } from 'node:child_process';
import { mkdirSync } from 'node:fs';
import { test, expect } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('shows the disabled LAN endpoint without management actions', async ({ page }) => {
  const bridge = await launch('devices-disabled.json');
  try {
    await page.goto(bridge.origin + '/studio');
    await pair(page, bridge.studioCode);
    await page.getByRole('button', { name: 'Устройства' }).click();
    const panel = page.getByRole('dialog', { name: 'Устройства' });
    await expect(panel.getByRole('status', { name: 'Состояние LAN' })).toHaveText('LAN-вход выключен');
    await expect(panel.getByRole('button', { name: 'Новый код' })).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(panel).toBeHidden();
  } finally {
    await stop(bridge.proc);
  }
});

test('issues a LAN code, tracks a TLS peer and confirms revocation', async ({ page }, testInfo) => {
  mkdirSync(testInfo.outputDir, { recursive: true });
  const exe = testInfo.outputPath(process.platform === 'win32' ? 'lan-peer.exe' : 'lan-peer');
  const cert = testInfo.outputPath('server.pem');
  const key = testInfo.outputPath('key.pem');
  execFileSync('go', ['build', '-o', exe, 'studio/tests/fixtures/testdata/lan_peer.go'], { cwd: '..', timeout: 20_000 });
  execFileSync(exe, ['cert', cert, key]);
  const bridge = await launch('devices-enabled.json', '0', undefined,
    ['--device-listen', '127.0.0.1:0', '--device-tls-cert', cert, '--device-tls-key', key]);
  let peer: ReturnType<typeof spawn> | undefined;
  try {
    await page.goto(bridge.origin + '/studio');
    await pair(page, bridge.studioCode);
    await page.getByRole('button', { name: 'Устройства' }).click();
    const panel = page.getByRole('dialog', { name: 'Устройства' });
    const status = panel.getByRole('status', { name: 'Состояние LAN' });
    await expect(status).toHaveText('Ожидает сопряжения');
    await expect(panel.getByText(bridge.deviceUrl)).toBeVisible();
    await panel.getByRole('button', { name: 'Новый код' }).click();
    const code = panel.getByLabel('Код LAN');
    await expect(code).toHaveText(/^[0-9a-f]{12}$/);

    peer = spawn(exe, ['pair', cert, bridge.deviceUrl], { stdio: ['pipe', 'ignore', 'ignore'] });
    const revoked = new Promise<void>((resolve, reject) => {
      peer?.once('exit', status => status === 0 ? resolve() : reject(new Error('LAN peer failed')));
      peer?.once('error', reject);
    });
    void revoked.catch(() => undefined);
    peer.stdin?.end((await code.textContent()) + '\n');
    await expect(status).toHaveText('Устройство на связи');
    await expect(code).toHaveCount(0);
    await panel.getByRole('button', { name: 'Отозвать доступ' }).click();
    await panel.getByRole('button', { name: 'Отмена' }).click();
    await expect(status).toHaveText('Устройство на связи');
    await panel.getByRole('button', { name: 'Отозвать доступ' }).click();
    await panel.getByRole('button', { name: 'Подтвердить отзыв' }).click();
    await expect(status).toHaveText('Ожидает сопряжения');
    await expect(panel.getByRole('button', { name: 'Отозвать доступ' })).toBeDisabled();
    await revoked;
  } finally {
    if (peer) await stop(peer);
    await stop(bridge.proc);
  }
});

test('changes media permission on a paired reader without re-pairing', async ({page})=>{
  const host=await launch('player.json');
  let enabled=false;
  try {
    await page.routeWebSocket('**/ws', ws=>{
      const server=ws.connectToServer();
      server.onMessage(data=>ws.send(data));
      ws.onMessage(data=>{
        const msg=JSON.parse(String(data));
        if (!['device.status','device.media.set'].includes(msg.type)) {server.send(data);return;}
        if (msg.type==='device.media.set') {
          expect(msg.payload).toEqual({enabled:!enabled});
          enabled=msg.payload.enabled;
        }
        ws.send(JSON.stringify({...msg,type:'device.status',payload:{
          state:'online',address:'wss://192.168.10.2:47323/ws',mediaEnabled:enabled,codeAvailable:false,codeRevision:1,
        }}));
      });
    });
    await page.goto(host.origin+'/studio');
    await pair(page,host.studioCode);
    const open=async () => {
      await page.getByRole('button',{name:'Настройки',exact:true}).click();
      await page.getByRole('dialog').getByRole('button',{name:'Мультимедиа'}).click();
    };
    await open();
    const toggle=page.getByRole('checkbox',{name:'Управлять мультимедиа с ридера'});
    await toggle.check({timeout:2000});
    await expect.poll(()=>enabled).toBe(true);
    await expect(toggle).toBeEnabled();
    await expect(toggle).toBeChecked();
    await page.keyboard.press('Escape');
    await open();
    await expect(toggle).toBeChecked();
    await toggle.uncheck();
    await expect.poll(()=>enabled).toBe(false);
    await expect(toggle).toBeEnabled();
    await expect(toggle).not.toBeChecked();
  } finally {await stop(host.proc)}
});

test('reader settings show full refresh limits and save a custom limit and interval', async ({page}) => {
  const host = await launch('refresh.json');
  let saved: unknown;
  try {
    await page.routeWebSocket('**/ws', ws => {
      const server = ws.connectToServer();
      server.onMessage(data => ws.send(data));
      ws.onMessage(data => {
        const msg = JSON.parse(String(data));
        const reply = (type:string, payload:unknown) => ws.send(JSON.stringify({...msg,type,payload}));
        if (msg.type === 'device.status') return reply('device.status', {state:'online'});
        if (msg.type === 'eink.get') return reply('eink.settings', {mode:1,fullAfter:60,intervalMs:0});
        if (msg.type === 'eink.set') {
          saved = msg.payload;
          return reply('eink.saved', {});
        }
        server.send(data);
      });
    });
    await page.goto(host.origin+'/studio');
    await pair(page,host.studioCode);
    await page.getByRole('button',{name:'Настройки',exact:true}).click({timeout:2000});
    const panel = page.getByRole('dialog',{name:'Настройки'});
    const save = panel.getByRole('button',{name:'Сохранить на ридере'});
    if (process.env.UX_SCREEN) await panel.getByText('60 быстрых обновлений').waitFor();
    if (process.env.UX_SCREEN) await page.screenshot({path:'../out/ux/'+process.env.UX_SCREEN+'-eink.png'});
    for (const [mode,limit] of [12,60,300].entries()) {
      await panel.getByRole('button',{name:new RegExp(limit+' быстрых')}).click();
      await save.click();
      await expect.poll(()=>saved).toEqual({mode,fullAfter:limit,intervalMs:0});
    }
    await panel.getByRole('button',{name:'Свой лимит'}).click();
    const input = panel.getByLabel('Быстрых обновлений до очистки');
    await input.fill('301');
    await expect(save).toBeDisabled();
    await input.fill('86');
    await panel.getByLabel('Интервал обновления данных').selectOption({label:'5 с'});
    await expect(panel.getByText('25 мин при шаге 5 с')).toBeVisible();
    await save.click();
    await expect.poll(()=>saved).toEqual({mode:3,fullAfter:86,intervalMs:5000});
  } finally { await stop(host.proc); }
});
