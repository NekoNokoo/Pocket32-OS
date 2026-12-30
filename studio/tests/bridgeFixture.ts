import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import { accessSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { isAbsolute, join, resolve } from 'node:path';
import { test, type Page } from '@playwright/test';

export function useBridgeFixture() {
  let dir: string;
  let exe: string;

  test.beforeAll(() => {
    dir = mkdtempSync(join(tmpdir(), 'pocket32-test-'));
    const packagedBridge = process.env.POCKET32_BRIDGE_EXE;
    if (packagedBridge) {
      exe = resolve(packagedBridge);
      accessSync(exe);
      return;
    }
    exe = join(dir, process.platform === 'win32' ? 'bridge.exe' : 'bridge');
    execFileSync('go', ['build', '-tags', 'embedded_ui', '-o', exe, './bridge/cmd/pocket-bridge'], { cwd: '..', timeout: 30_000 });
  });

  test.afterAll(() => {
    rmSync(dir, { recursive: true, force: true, maxRetries: 5 });
  });

  async function launch(profile: string, port = '0', windowsActions?: string | { registration: string[] },
    extraArgs: string[] = [], env?: NodeJS.ProcessEnv) {
    const args = ['--port', port, '--profile', isAbsolute(profile) ? profile : join(dir, profile), ...extraArgs];
    if (windowsActions === undefined) {
      args.push('--mock');
    } else {
      const catalog = join(dir, 'actions.json');
      if (typeof windowsActions === 'string') {
        writeFileSync(catalog, windowsActions);
      } else {
        execFileSync(exe, ['action-add', '--catalog', catalog, ...windowsActions.registration], { timeout: 5000 });
      }
      args.push('--actions', catalog);
    }
    const proc = spawn(exe, args, { stdio: ['ignore', 'pipe', 'pipe'], env: { ...process.env, ...env } });
    try {
      const [origin, studioCode, deviceCode, deviceUrl] = await new Promise<string[]>((resolve, reject) => {
        let output = '';
        const timer = setTimeout(() => reject(new Error('Bridge startup timed out')), 5_000);
        proc.stdout.on('data', chunk => {
          output += String(chunk);
          const match = output.match(/URL=(http:\/\/127\.0\.0\.1:\d+)\r?\nSTUDIO_CODE=([a-f0-9]+)\r?\nDEVICE_CODE=([a-f0-9]+)\r?\n/);
          const deviceUrl = output.match(/LAN_DEVICE_URL=(wss:\/\/127\.0\.0\.1:\d+\/ws)\r?\n/)?.[1];
          if (match && (!extraArgs.includes('--device-listen') || deviceUrl)) {
            clearTimeout(timer);
            resolve([...match.slice(1), deviceUrl ?? '']);
          }
        });
        proc.once('error', error => { clearTimeout(timer); reject(error); });
        proc.once('exit', code => {
          clearTimeout(timer);
          reject(new Error('Bridge exited with code ' + code));
        });
      });
      return { proc, origin, studioCode, deviceCode, deviceUrl };
    } catch (error) {
      await stop(proc);
      throw error;
    }
  }

  return { launch };
}

export async function stop(proc: ChildProcess) {
  if (proc.exitCode !== null || proc.signalCode !== null || !proc.pid) return;
  const stopped = new Promise<void>(resolve => proc.once('exit', () => resolve()));
  proc.kill();
  await stopped;
}

export async function pair(page: Page, code: string) {
  await page.getByLabel('Код сопряжения').fill(code);
  await page.getByRole('button', { name: 'Подключить' }).click();
}
