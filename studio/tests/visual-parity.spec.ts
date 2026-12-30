import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname } from 'node:path';
import { expect, test } from '@playwright/test';
import { viewport, type Profile, type Widget } from '../../protocol/types';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const probe = process.env.POCKET32_FRAME_PROBE;
const fixture = JSON.parse(readFileSync(new URL('../../protocol/testdata/visual-frame-profile.json', import.meta.url), 'utf8')) as Profile;
const { launch } = useBridgeFixture();

function inkBands(frame: Buffer, width: number, label: Widget) {
  const stride = width / 8;
  let bands = 0;
  let previous = false;
  for (let y = label.y; y < label.y + label.h; y++) {
    const start = y * stride + label.x / 8;
    const occupied = frame.subarray(start, start + label.w / 8).some(byte => byte !== 0);
    if (occupied && !previous) bands++;
    previous = occupied;
  }
  return bands;
}

for (const orientation of ['portrait', 'landscape'] as const) {
  test(`renders every published monitoring page in the firmware in ${orientation}`, async ({ page }, testInfo) => {
    test.skip(!probe, 'Set POCKET32_FRAME_PROBE to the host firmware_profile_tests executable');
    const storePath = testInfo.outputPath('store.json');
    const sourceOrientation = orientation === 'portrait' ? 'landscape' : 'portrait';
    mkdirSync(dirname(storePath), { recursive: true });
    writeFileSync(storePath, JSON.stringify({ revision: 1, profile: { ...fixture, orientation: sourceOrientation } }));
    let bridge = await launch(storePath);
    try {
      await page.goto(bridge.origin + '/studio');
      await pair(page, bridge.studioCode);
      const monitoringOrientation = page.getByRole('combobox', { name: 'Формат страниц мониторинга', exact: true });
      await expect(monitoringOrientation).toHaveValue(sourceOrientation, { timeout: 5000 });
      await monitoringOrientation.selectOption(orientation);
      await expect(page.getByRole('combobox', { name: 'Ориентация', exact: true })).toHaveValue(sourceOrientation);
      await expect(page.getByRole('button', { name: 'Отправить на ридер', exact: true })).toBeDisabled();
      await page.getByRole('button', { name: 'Профиль «Мониторинг ПК»', exact: true }).click();
      await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
      await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
      await stop(bridge.proc);
      bridge = await launch(storePath);
      await page.goto(bridge.origin + '/studio');
      await pair(page, bridge.studioCode);
      await expect(page.getByLabel('Название профиля')).toHaveValue('Мониторинг ПК');
      await expect(page.getByRole('combobox', { name: 'Ориентация', exact: true })).toHaveValue(orientation);
      await expect(page.getByRole('combobox', { name: 'Сохранённый профиль', exact: true })
        .locator('option', { hasText: fixture.title })).toHaveCount(1);
      const [download] = await Promise.all([
        page.waitForEvent('download'),
        page.getByRole('button', { name: 'Экспорт JSON' }).click(),
      ]);
      const profilePath = testInfo.outputPath('monitoring.json');
      await download.saveAs(profilePath);
      const profile = JSON.parse(readFileSync(profilePath, 'utf8')) as Profile;
      expect(profile.orientation).toBe(orientation);
      expect(profile.pages.map(item => item.title)).toEqual(expect.arrayContaining([
        'Обзор ПК', 'CPU и память', 'Radeon', 'Диски и сеть',
      ]));
      const { width, height } = viewport(orientation);
      const header = `P4\n${width} ${height}\n`;
      const frames = new Set<string>();
      for (const [index, item] of profile.pages.entries()) {
        const path = testInfo.outputPath(`monitoring-${index + 1}.pbm`);
        execFileSync(probe!, ['--snapshot', profilePath, path, String(index)], { timeout: 5000 });
        const frame = readFileSync(path);
        expect(frame.subarray(0, header.length).toString()).toBe(header);
        const pixels = frame.subarray(header.length);
        expect(pixels.length).toBe(width * height / 8);
        for (const widget of item.widgets) {
          let painted = false;
          for (let y = widget.y + 2; y < widget.y + widget.h - 2 && !painted; y++) {
            const start = y * width / 8 + Math.ceil((widget.x + 2) / 8);
            const end = y * width / 8 + Math.floor((widget.x + widget.w - 2) / 8);
            painted = pixels.subarray(start, end).some(byte => byte !== 0);
          }
          expect(painted, `${item.title} · ${widget.label}`).toBe(true);
        }
        frames.add(pixels.toString('base64'));
      }
      expect(frames.size).toBe(profile.pages.length);
    } finally {
      await stop(bridge.proc);
    }
  });
}

function widgetPixels(frame: Buffer, width: number, height: number, label: Widget) {
  const stride = width / 8;
  const top = 76;
  const pixels = Buffer.from(frame.subarray(top * stride, (height - 60) * stride));
  for (let y = label.y; y < label.y + label.h; y++) {
    const start = (y - top) * stride + label.x / 8;
    pixels.fill(0, start, start + label.w / 8);
  }
  return pixels;
}

for (const orientation of ['portrait', 'landscape'] as const) {
  test(`matches simulator and firmware widget snapshots in ${orientation}`, async ({ page }, testInfo) => {
    test.skip(!probe, 'Set POCKET32_FRAME_PROBE to the host firmware_profile_tests executable');
    const profile = { ...fixture, orientation };
    const label = profile.pages[0].widgets[0];
    const { width, height } = viewport(orientation);
    const profilePath = testInfo.outputPath('profile.json');
    const storePath = testInfo.outputPath('store.json');
    const firmwarePath = testInfo.outputPath('firmware.pbm');
    mkdirSync(dirname(profilePath), { recursive: true });
    writeFileSync(profilePath, JSON.stringify(profile));
    writeFileSync(storePath, JSON.stringify({ revision: 1, profile }));
    execFileSync(probe!, ['--snapshot', profilePath, firmwarePath], { timeout: 5000 });
    const firmware = readFileSync(firmwarePath);
    const header = `P4\n${width} ${height}\n`;
    expect(firmware.subarray(0, header.length).toString()).toBe(header);
    const nativePixels = firmware.subarray(header.length);
    expect(nativePixels.length).toBe(width * height / 8);
    await testInfo.attach('firmware', { path: firmwarePath, contentType: 'image/x-portable-bitmap' });

    const { proc, origin, deviceCode } = await launch(storePath);
    try {
      await page.goto(origin + '/simulator');
      await pair(page, deviceCode);
      const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
      await expect(screen.getByText('Контрольный кадр', { exact: true })).toBeVisible();
      const canvas = screen.locator('canvas');
      await expect(canvas).toHaveAttribute('width', String(width));
      await expect(canvas).toHaveAttribute('height', String(height));
      await expect(canvas).toHaveAttribute('data-refresh', /^(full|partial)$/);
      const browser = await canvas.evaluate(async (element: HTMLCanvasElement) => {
        await document.fonts.ready;
        const { width, height } = element;
        const rgba = element.getContext('2d')!.getImageData(0, 0, width, height).data;
        const bytes = new Uint8Array(width * height / 8);
        for (let i = 0; i < width * height; i++) {
          if (rgba[i * 4] === 0) bytes[i >> 3] |= 0x80 >> (i % 8);
        }
        return { png: element.toDataURL(), bytes: Array.from(bytes) };
      });
      const simulatorPath = testInfo.outputPath('simulator.png');
      writeFileSync(simulatorPath, Buffer.from(browser.png.split(',')[1], 'base64'));
      await testInfo.attach('simulator', { path: simulatorPath, contentType: 'image/png' });
      const browserPixels = Buffer.from(browser.bytes);
      const geometry = widgetPixels(browserPixels, width, height, label);
      expect(geometry.some(byte => byte !== 0)).toBe(true);
      expect(geometry.equals(widgetPixels(nativePixels, width, height, label)), 'bitmap, layering and divider pixels').toBe(true);
      expect(inkBands(browserPixels, width, label)).toBe(2);
      expect(inkBands(nativePixels, width, label)).toBe(2);
    } finally {
      await stop(proc);
    }
  });
}
