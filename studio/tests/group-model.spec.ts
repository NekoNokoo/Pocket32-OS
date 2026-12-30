import { expect, test } from '@playwright/test';
import type { Page, Profile, Widget } from '../../protocol/types';
import { fitGroupDelta, groupWidgets, moveGroup, removeWidget, ungroupWidget } from '../src/groupEdit';
import { duplicateWidget, withoutPage } from '../src/profileEdit';

const widget = (id: string, x = 15, y = 31, group?: string): Widget => ({
  id, kind: 'text', label: id, x, y, w: 100, h: 48, ...(group ? { group } : {}),
});

const page = (widgets: Widget[]): Page => ({ id: 'main', title: 'Main', widgets });

const profile = (main: Page): Profile => ({
  version: 1, id: 'demo', title: 'Demo', orientation: 'portrait', refreshMs: 1000, pages: [main],
});

test('merges every member of selected groups without changing layers or geometry', () => {
  const main = page([
    widget('a', 15, 31, 'first'), widget('loose'), widget('b', 120, 100, 'first'),
    widget('c', 240, 100, 'second'), widget('d', 120, 180, 'second'), widget('other'),
  ]);
  const next = groupWidgets(main, new Set(['c', 'loose', 'a']));
  expect(next.widgets).toEqual(main.widgets.map(item => item.id === 'other' ? item : { ...item, group: 'first' }));
  expect(groupWidgets(next, new Set(['a', 'd']))).toBe(next);
});

test('assigns a shared ID when grouping standalone widgets', () => {
  const main = page([widget('a'), widget('unselected'), widget('b')]);
  const next = groupWidgets(main, new Set(['b', 'a']));
  expect(next.widgets[0].group).toMatch(/^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$/);
  expect(next.widgets[2].group).toBe(next.widgets[0].group);
  expect(next.widgets[1]).toBe(main.widgets[1]);
  expect(groupWidgets(main, new Set(['a', 'stale']))).toBe(main);
});

test('clamps a shared drag delta to the whole group while snapping the anchor', () => {
  const main = page([widget('a', 15, 31, 'pair'), widget('solo'), widget('b', 350, 687, 'pair')]);
  const working = profile(main);
  expect(fitGroupDelta(main, 'a', working, 23, 39, 8)).toEqual({ x: 9, y: 9 });
  expect(fitGroupDelta(main, 'a', working, -120, -110)).toEqual({ x: -15, y: -31 });
  expect(fitGroupDelta(main, 'solo', working, 395, 807, 8)).toEqual({ x: 365, y: 721 });
  const delta = fitGroupDelta(main, 'a', working, 200, 400, 8)!;
  expect(delta).toEqual({ x: 30, y: 65 });
  expect(moveGroup(main, 'a', delta).widgets).toEqual([
    widget('a', 45, 96, 'pair'), main.widgets[1], widget('b', 380, 752, 'pair'),
  ]);
  expect(moveGroup(main, 'a', { x: 0, y: 0 })).toBe(main);
});

test('clears grouping when ungrouping or removing the other member', () => {
  const main = page([widget('a', 15, 31, 'pair'), widget('b', 35, 51, 'pair'), widget('solo')]);
  expect(ungroupWidget(main, 'b').widgets).toEqual([widget('a'), widget('b', 35, 51), widget('solo')]);
  expect(removeWidget(main, 'a').widgets).toEqual([widget('b', 35, 51), widget('solo')]);
});

test('duplicates a grouped widget as a standalone copy', () => {
  const main = page([widget('a', 15, 31, 'pair'), widget('b', 35, 51, 'pair')]);
  const duplicate = duplicateWidget(main.widgets[0], profile(main));
  expect(duplicate.group).toBeUndefined();
  expect(duplicate.id).not.toBe(main.widgets[0].id);
});

test('removes orphaned groups when deleting a linked page', () => {
  const main = page([
    widget('a', 15, 31, 'pair'),
    { ...widget('link', 35, 51, 'pair'), kind: 'page', target: 'destination' },
  ]);
  const working = profile(main);
  working.pages.push({ id: 'destination', title: 'Destination', widgets: [] });
  expect(withoutPage(working, 'destination').pages).toEqual([page([widget('a')])]);
});
