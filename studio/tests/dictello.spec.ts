import { test, expect } from '@playwright/test';
import { mkdirSync, writeFileSync } from 'node:fs';
import { viewport, type Profile } from '../../protocol/types';
import * as presets from '../src/monitoringPresets';

for (const orientation of ['portrait', 'landscape'] as const) {
  test('Dictello page geometry, navigation and export in ' + orientation, () => {
    const { width, height } = viewport(orientation);
    const outputs: Record<string, Profile> = {};
    expect(presets.dictelloProfile).toBeDefined();
    for (const id of presets.dictelloKeys) {
      const profile = presets.dictelloProfile(id, orientation, 1000);
      expect(profile.pages.length).toBe(id === 'all' ? 8 : 1);
      outputs[id] = profile;
    }
    const monitor = presets.monitoringProfile(outputs.all);
    const rounds = (['summary', 'gaming', 'thermal'] as const).map(id => presets.monitoringPage(id, orientation));
    outputs.monitoring = { ...monitor, pages: [...monitor.pages, ...rounds] };
    for (const [id, profile] of Object.entries(outputs)) {
      expect(profile.version).toBe(3);
      expect(new Set(profile.pages.map(page => page.id)).size).toBe(profile.pages.length);
      for (const page of profile.pages) {
        expect(page.island).toBeTruthy();
        expect(page.dots).toBe(true);
        expect(new Set(page.widgets.map(w => w.id)).size).toBe(page.widgets.length);
        for (const [index, a] of page.widgets.entries()) {
          expect(a.w >= 48 && a.h >= 40 && a.x >= 0 && a.x + a.w <= width &&
            a.y >= 44 && a.y + a.h <= height - 32, JSON.stringify(a)).toBe(true);
          for (const b of page.widgets.slice(index + 1)) {
            expect(a.x >= b.x + b.w || b.x >= a.x + a.w || a.y >= b.y + b.h || b.y >= a.y + a.h,
              page.title + ' ' + a.label + ' / ' + b.label).toBe(true);
          }
        }
      }
      if (process.env.POCKET_EXPORT) {
        mkdirSync(process.env.POCKET_EXPORT, { recursive: true });
        writeFileSync(process.env.POCKET_EXPORT + '/' + id + '-' + orientation + '.json', JSON.stringify(profile));
      }
    }
  });
}

import { editPage, makeWidget } from '../src/profileEdit';
import { addAppTile } from '../src/applicationTile';

test('new features upgrade old pages only on demand and preserve slot geometry', () => {
  const page = { id: 'legacy', title: 'Профиль', widgets: [] };
  const old: Profile = { id: 'legacy', title: 'Профиль', refreshMs: 1000, orientation: 'portrait', version: 1, pages: [page] };
  const add = (kind: 'metric' | 'history' | 'media') => editPage(old, page.id, p => ({
    ...p, widgets: [makeWidget(kind, p, old)],
  }));
  expect(add('metric').version).toBe(1);
  expect(add('history').version).toBe(3);
  expect(add('media').version).toBe(3);
  expect(editPage(old, page.id, p => ({ ...p, island: 'compact' })).version).toBe(3);
  const preset = presets.dictelloProfile('home', 'portrait', 1000);
  const slot = preset.pages[0].widgets.find(w => w.kind === 'action')!;
  const tile = addAppTile(preset, preset.pages[0].id, { id: 'local.one', label: 'Программа' },
    { name: 'Знак', bits: 'gA==', width: 1, height: 1 }, slot.id);
  expect(tile.profile.pages[0].widgets.length).toBe(preset.pages[0].widgets.length);
  expect(tile.widget).toMatchObject({ id: slot.id, x: slot.x, w: slot.w, target: 'local.one' });
  expect(tile.widget.icon).toBeTruthy();
  expect(tile.widget.style?.symbol).toBeUndefined();
});

import { pair, stop, useBridgeFixture } from './bridgeFixture';
test.describe('Studio gallery',()=>{
  const {launch}=useBridgeFixture();
  test('publishes the whole set to a paired simulator and selects music',async({browser})=>{
    const {proc,origin,studioCode,deviceCode}=await launch('dictello-library.json');
    try{
      const studio=await browser.newPage();
      await studio.goto(origin+'/studio');
      await pair(studio,studioCode);
      await studio.getByRole('button',{name:'Галерея Dictello'}).click();
      const gallery=studio.getByRole('dialog',{name:'Галерея Dictello'});
      await expect(gallery.locator('canvas')).toHaveCount(16);
      await gallery.locator('article').filter({hasText:'Полный комплект'}).getByText('Создать профиль').click();
      await expect(studio.getByLabel('Название профиля')).toHaveValue(/Полный комплект/);
      await studio.getByRole('button',{name:'Отправить на ридер',exact:true}).click();
      const sim=await browser.newPage();
      await sim.goto(origin+'/simulator');
      await pair(sim,deviceCode);
      const screen=sim.getByRole('region',{name:'Экран X4 Pro'});
      await expect(screen.getByText('Главная',{exact:true})).toBeVisible();
      for(const title of ['Мониторинг','Игровой','Музыка']){
        await sim.getByRole('button',{name:'Правая кнопка',exact:true}).press('Space');
        await expect(screen.getByText(title,{exact:true})).toBeVisible();
      }
      await expect(screen.getByRole('button',{name:'Следующий трек'})).toBeVisible();
      await sim.close();
      await studio.close();
    } finally {await stop(proc);}
  });
});
