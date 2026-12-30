import { test, expect } from '@playwright/test';
import { makeFrame, dirtyRegion } from '../../simulator/render';
import type { Page, Telemetry, Widget } from '../../protocol/types';

const widget: Widget = { id: 'm', kind: 'media', x: 8, y: 52, w: 464, h: 320, label: 'Сейчас играет' };
const page: Page = { id: 'p', title: 'Панель', island: 'full', dots: true, widgets: [widget] };
const frame = (p: Page, telemetry?: Telemetry) => makeFrame({ width: 480, height: 800 }, p, {}, '1 / 3',
  { version: 3, minute: '12:00', status: '', online: true, telemetry });

test('island and page dots never overlap a widget', () => {
  expect(frame(page).items.map(item => item.id)).toEqual(['island', 'dots', 'widget:m']);
  const full = { ...page, widgets: [{ ...widget, y: 0, h: 800 }] };
  expect(frame(full).items.map(item => item.id)).toEqual(['widget:m']);
});

test('media progress does not refresh every second', () => {
  const snapshot = (position: number): Telemetry => ({ mode: 'windows', metrics: {}, media: { position, duration: 300, title: 'Трек' } });
  expect(dirtyRegion(frame(page, snapshot(0)), frame(page, snapshot(1)))).toBeUndefined();
  expect(dirtyRegion(frame(page, snapshot(0)), frame(page, snapshot(15)))?.full).toBe(false);
});

import { createSampleCache, coverOf, historyOf } from '../../simulator/samples';
import { mediaControls } from '../../simulator/mediaControls';

test('cover is reused only for matching IDs in the same session and history is bounded', () => {
  const receive = createSampleCache();
  const data = (coverId: string, cover?: string): Telemetry => ({ mode: 'windows', metrics: {}, media: { coverId, cover } });
  const first = receive(data('abc', btoa('z'.repeat(2048))));
  expect(coverOf(first)).toBeDefined();
  for (let i = 0; i < 40; ++i) receive(data('abc'));
  const next = receive(data('abc'));
  expect(coverOf(next)).toBe(coverOf(first));
  expect(historyOf(next)).toHaveLength(32);
  expect(coverOf(receive(data('xyz')))).toBeUndefined();
  expect(coverOf(createSampleCache()(data('abc')))).toBeUndefined();
});

test('each media size has contiguous in-bounds actions', () => {
  for (const [h, count] of [[35, 2], [159, 2], [160, 3], [300, 6]]) {
    const controls = mediaControls({ ...widget, h });
    expect(controls.length).toBe(count);
    expect(controls.reduce((sum, c) => sum + c.w, 0)).toBe(widget.w);
    expect(controls.every(c => c.y >= widget.y && c.y + c.h === widget.y + h)).toBeTruthy();
    expect(controls.some(c => c.target === 'media.play_pause')).toBeTruthy();
  }
});
