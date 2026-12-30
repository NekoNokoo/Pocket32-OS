import bits from './symbols.json';
import { paintBitmap } from './monoBitmap';
import type { MonoAsset } from '../protocol/types';

const icons = new Map<string, MonoAsset>(Object.entries(bits).map(([name, data]) =>
  [name, { name, width: 80, height: 80, bits: data }]));

export function symbol(ctx: CanvasRenderingContext2D, name: string, cx: number, cy: number, size: number, inverted: boolean) {
  const d = Math.floor(size);
  if (d < 1) return;
  paintBitmap(ctx, icons.get(name) ?? icons.get('app')!,
    { x: Math.round(cx - d / 2), y: Math.round(cy - d / 2), w: d, h: d }, inverted);
}
