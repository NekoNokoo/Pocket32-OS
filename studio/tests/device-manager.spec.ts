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
    const open=page.getByRole('button',{name:'Устройства'});
    await open.click();
    const toggle=page.getByRole('checkbox',{name:'Управлять мультимедиа с ридера'});
    await toggle.check({timeout:2000});
    await expect.poll(()=>enabled).toBe(true);
    await expect(toggle).toBeEnabled();
    await expect(toggle).toBeChecked();
    await page.keyboard.press('Escape');
    await open.click();
    await expect(toggle).toBeChecked();
    await toggle.uncheck();
    await expect.poll(()=>enabled).toBe(false);
    await expect(toggle).toBeEnabled();
    await expect(toggle).not.toBeChecked();
  } finally {await stop(host.proc)}
});
