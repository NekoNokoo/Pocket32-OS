import { bitmapStride, type MonoAsset } from '../protocol/types';
import type { Rect } from './render';

const bitmaps = new WeakMap<MonoAsset, HTMLCanvasElement>();

export function paintBitmap(ctx: CanvasRenderingContext2D, asset: MonoAsset, rect: Rect, inverted = false) {
  const scale = Math.min(rect.w / asset.width, rect.h / asset.height);
  const width = Math.max(1, Math.floor(asset.width * scale));
  const height = Math.max(1, Math.floor(asset.height * scale));
  const left = rect.x + Math.floor((rect.w - width) / 2);
  const top = rect.y + Math.floor((rect.h - height) / 2);
  let canvas = bitmaps.get(asset);
  if (!canvas || canvas.width !== width || canvas.height !== height) {
    canvas = rasterize(asset, width, height);
    bitmaps.set(asset, canvas);
  }
  ctx.save();
  if (inverted) ctx.filter = 'invert(1)';
  ctx.drawImage(canvas, left, top);
  ctx.restore();
}

function rasterize({ width: sourceWidth, height: sourceHeight, bits }: MonoAsset, width: number, height: number) {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext('2d', { alpha: false })!;
  const raster = ctx.createImageData(width, height);
  const bytes = atob(bits);
  const stride = bitmapStride(sourceWidth);
  // Match the sampling points in the firmware's monochrome renderer.
  const sourceXs = Array.from({ length: width }, (_, x) => Math.floor((2 * x + 1) * sourceWidth / (2 * width)));
  for (let y = 0; y < height; y++) {
    const sourceRow = Math.floor((2 * y + 1) * sourceHeight / (2 * height)) * stride;
    for (let x = 0; x < width; x++) {
      const sourceX = sourceXs[x];
      const value = bytes.charCodeAt(sourceRow + Math.floor(sourceX / 8));
      const shade = value & (0x80 >> (sourceX % 8)) ? 0 : 255;
      const i = (y * width + x) * 4;
      raster.data[i] = raster.data[i + 1] = raster.data[i + 2] = shade;
      raster.data[i + 3] = 255;
    }
  }
  ctx.putImageData(raster, 0, 0);
  return canvas;
}
