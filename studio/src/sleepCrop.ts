// Source rectangle in the original bitmap. Pan is a percentage of the available overflow.
export function sleepCrop(width: number, height: number, zoom: number, x: number, y: number):
  [number, number, number, number] {
  const scale = Math.min(width / 480, height / 800) / zoom;
  const w = 480 * scale, h = 800 * scale;
  return [(width - w) * x / 100, (height - h) * y / 100, w, h];
}
