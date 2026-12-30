import { test, expect } from '@playwright/test';
import { sleepCrop } from '../src/sleepCrop';

test('cover screen, pan to either edge without blank pixels and zoom around center', () => {
  expect(sleepCrop(120,60,1,0,50)).toEqual([0,0,36,60]);
  expect(sleepCrop(120,60,1,100,50)).toEqual([84,0,36,60]);
  expect(sleepCrop(480,800,2,50,50)).toEqual([120,200,240,400]);
  expect(sleepCrop(480,900,1,50,100)).toEqual([0,100,480,800]);
});

import { curveTable, neutral, straight, toneTable } from '../src/photoTone';

test('tone curve preserves identity, passes through points and never overshoots', () => {
  expect([...toneTable(neutral,straight)]).toEqual(Array.from({length:256},(_,i)=>i));
  const curve=curveTable([{x:0,y:50},{x:69,y:210},{x:123,y:100},{x:255,y:125}]);
  expect([curve[0],curve[69],curve[123],curve[255]]).toEqual([50,210,100,125]);
  expect(Math.min(...curve)).toBe(50);
  expect(Math.max(...curve)).toBe(210);
  expect(Math.max(...curve.slice(123))).toBe(125);
});

test('black and white points clip, exposure and gamma lift midtones', () => {
  const range=toneTable({...neutral,black:30,white:180},straight);
  expect([range[29],range[30],range[180],range[181]]).toEqual([0,0,255,255]);
  expect(toneTable({...neutral,exposure:1},straight)[60]).toBe(120);
  expect(toneTable({...neutral,gamma:2},straight)[64]).toBe(128);
});
