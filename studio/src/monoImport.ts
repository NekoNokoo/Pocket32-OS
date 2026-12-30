import { tr } from './language';
import { bitmapStride, type MonoAsset } from '../../protocol/types';

const maxFileBytes = 8 * 1024 * 1024;
const maxSourceSide = 4096;
const maxSourcePixels = 8_000_000;

type Size = { width: number; height: number };

export async function decodeImage(file: File, pixelLimit = maxSourcePixels): Promise<ImageBitmap> {
  if (file.size > maxFileBytes) throw new Error(tr("Файл изображения больше 8 МиБ"));
  const bytes = await file.arrayBuffer();
  const header = new DataView(bytes);
  const png = pngSize(header);
  const size = png ?? jpegSize(header);
  if (!size || size.width < 1 || size.height < 1) {
    throw new Error(tr("Выберите корректное изображение PNG или JPEG"));
  }
  if (size.width > maxSourceSide || size.height > maxSourceSide || size.width * size.height > pixelLimit) {
    throw new Error(`${tr("Изображение слишком большое. Максимум 4096 px по стороне и ")}${pixelLimit / 1e6}${tr(" Мп.")}`);
  }

  let bitmap: ImageBitmap;
  try {
    bitmap = await createImageBitmap(new Blob([bytes], { type: png ? 'image/png' : 'image/jpeg' }));
  } catch {
    throw new Error(tr("Не удалось прочитать изображение"));
  }
  try {
    if (bitmap.width > maxSourceSide || bitmap.height > maxSourceSide || bitmap.width * bitmap.height > pixelLimit) {
      throw new Error(`${tr("Изображение слишком большое. Максимум 4096 px по стороне и ")}${pixelLimit / 1e6}${tr(" Мп.")}`);
    }
    return bitmap;
  } catch (error) {
    bitmap.close();
    throw error;
  }
}

export async function importMonoImage(file: File, screen: Size): Promise<MonoAsset> {
  const bitmap = await decodeImage(file);
  try {
    const scale = Math.min(1, screen.width / bitmap.width, screen.height / bitmap.height);
    const width = Math.max(1, Math.floor(bitmap.width * scale));
    const height = Math.max(1, Math.floor(bitmap.height * scale));
    const canvas = document.createElement('canvas');
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext('2d', { alpha: false, willReadFrequently: true });
    if (!ctx) throw new Error(tr("Не удалось подготовить Canvas для изображения"));

    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, width, height);
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(bitmap, 0, 0, width, height);

    const raster = ctx.getImageData(0, 0, width, height);
    const packed = packMonochrome(raster);
    const stem = file.name.replace(/\.(png|jpe?g)$/i, '').replace(/[\p{Cc}\p{Cf}]/gu, '').trim();
    const name = Array.from(stem).slice(0, 80).join('') || tr("Изображение");
    return { name, width, height, bits: btoa(String.fromCharCode(...packed)) };
  } finally {
    bitmap.close();
  }
}

function pngSize(data: DataView): Size | undefined {
  if (data.byteLength < 24 || data.getUint32(0) !== 0x89504e47 || data.getUint32(4) !== 0x0d0a1a0a ||
      data.getUint32(8) !== 13 || data.getUint32(12) !== 0x49484452) return;
  return { width: data.getUint32(16), height: data.getUint32(20) };
}

function jpegSize(data: DataView): Size | undefined {
  if (data.byteLength < 4 || data.getUint16(0) !== 0xffd8) return;
  let offset = 2;
  while (offset + 3 < data.byteLength) {
    if (data.getUint8(offset++) !== 0xff) return;
    while (offset < data.byteLength && data.getUint8(offset) === 0xff) offset++;
    if (offset + 2 >= data.byteLength) return;
    const marker = data.getUint8(offset++);
    if (marker === 0xda || marker === 0xd9) return; // Scan data or end of image.
    if (marker === 0x01 || (marker >= 0xd0 && marker <= 0xd7)) continue;
    const length = data.getUint16(offset);
    if (length < 2 || offset + length > data.byteLength) return;
    const frameHeader = marker >= 0xc0 && marker <= 0xcf && marker !== 0xc4 && marker !== 0xc8 && marker !== 0xcc;
    if (frameHeader) {
      if (length < 11) return;
      return { width: data.getUint16(offset + 5), height: data.getUint16(offset + 3) };
    }
    offset += length;
  }
}

export function packMonochrome({ data, width, height }: ImageData, contrast = 1) {
  const stride = bitmapStride(width);
  const packed = new Uint8Array(stride * height);
  // A 4×4 ordered dither keeps solid black and white exact.
  const bayer = [0, 8, 2, 10, 12, 4, 14, 6, 3, 11, 1, 9, 15, 7, 13, 5];
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const pixel = (y * width + x) * 4;
      const luminance = .2126 * data[pixel] + .7152 * data[pixel + 1] + .0722 * data[pixel + 2];
      const adjusted = contrast === 1 ? luminance : 127.5 + (luminance - 127.5) * contrast;
      const threshold = bayer[(y % 4) * 4 + (x % 4)] * 16 + 8;
      if (adjusted < threshold) packed[y * stride + Math.floor(x / 8)] |= 0x80 >> (x % 8);
    }
  }
  return packed;
}
