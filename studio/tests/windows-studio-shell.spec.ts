import { spawn } from 'node:child_process';
import { mkdtemp, rm } from 'node:fs/promises';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { expect, test, type Browser } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const executable = process.env.POCKET32_STUDIO_EXE;
test.skip(process.platform !== 'win32' || !executable, 'Runs the Windows Studio build with native WebView2');
const { launch } = useBridgeFixture();

async function reserveDebugPort() {
  const server = createServer();
  return new Promise<number>((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const address = server.address();
      server.close(error => {
        if (error || !address || typeof address === 'string') reject(error ?? new Error('TCP port unavailable'));
        else resolve(address.port);
      });
    });
  });
}

test('pairs and publishes through native Windows Studio', async ({ playwright }) => {
  test.setTimeout(60_000);
  const { proc, origin, studioCode } = await launch('studio-shell.json');
  const folder = await mkdtemp(join(tmpdir(), 'pocket32-webview-'));
  const port = new URL(origin).port;
  const debugPort = await reserveDebugPort();
  const debugOrigin = 'http://127.0.0.1:' + debugPort;
  const studio = spawn(executable!, ['--port', port], {
    stdio: 'ignore',
    env: {
      ...process.env,
      WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: '--remote-debugging-port=' + debugPort,
      WEBVIEW2_USER_DATA_FOLDER: folder,
    },
  });
  let browser: Browser | undefined;
  let spawnError: Error | undefined;
  studio.on('error', error => { spawnError = error; });
  try {
    await expect.poll(async () => {
      if (spawnError) throw spawnError;
      if (studio.exitCode !== null) throw new Error('Studio exited with code ' + studio.exitCode);
      try {
        const response = await fetch(debugOrigin + '/json/list', { signal: AbortSignal.timeout(800) });
        const targets = await response.json() as { url: string }[];
        return targets.some(target => target.url === origin + '/studio');
      } catch {
        return false;
      }
    }, { timeout: 30_000, message: 'WebView2 should load the running Bridge' }).toBe(true);

    browser = await playwright.chromium.connectOverCDP(debugOrigin);
    const page = browser.contexts().flatMap(context => context.pages()).find(page => page.url() === origin + '/studio');
    if (!page) throw new Error('Studio page did not appear in WebView2');
    await pair(page, studioCode);
    await page.getByLabel('Название профиля').fill('Pocket Studio WebView2');
    await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
    await expect(page.goto(origin + '/missing')).rejects.toThrow();
    await expect(page).toHaveURL(origin + '/studio');
    await page.getByRole('link', { name: 'Pocket Simulator' }).click();
    await expect(page).toHaveURL(origin + '/simulator');
    await page.getByRole('link', { name: 'Pocket Studio' }).click();
    await expect(page.getByLabel('Название профиля')).toHaveValue('Pocket Studio WebView2');
  } finally {
    await browser?.close().catch(() => {});
    await stop(studio);
    await stop(proc);
    await rm(folder, { recursive: true, force: true, maxRetries: 10, retryDelay: 250 });
  }
});
