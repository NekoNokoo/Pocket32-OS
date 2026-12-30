// Source rectangle in the original bitmap. Pan is a percentage of the available overflow.
export function sleepCrop(width: number, height: number, zoom: number, x: number, y: number):
  [number, number, number, number] {
  const scale = Math.min(width / 480, height / 800) / zoom;
  const w = 480 * scale, h = 800 * scale;
  return [(width - w) * x / 100, (height - h) * y / 100, w, h];
}

export const centered = { zoom:1, x:50, y:50, turns:0, flipX:false, flipY:false };
export type Crop = typeof centered;

export function dimensions(photo: ImageBitmap, crop:Crop) {
  return crop.turns%2 ? [photo.height,photo.width] : [photo.width,photo.height];
}

export function drawCrop(ctx:CanvasRenderingContext2D, photo:ImageBitmap, crop:Crop) {
  const [width,height] = dimensions(photo,crop);
  const [x,y,w,h] = sleepCrop(width,height,crop.zoom,crop.x,crop.y);
  ctx.save();
  ctx.fillStyle='#fff';
  ctx.fillRect(0,0,480,800);
  ctx.imageSmoothingQuality='high';
  ctx.scale(480/w,800/h);
  ctx.translate(width/2-x,height/2-y);
  ctx.scale(crop.flipX ? -1 : 1,crop.flipY ? -1 : 1);
  ctx.rotate(crop.turns*Math.PI/2);
  ctx.drawImage(photo,-photo.width/2,-photo.height/2);
  ctx.restore();
  return ctx.getImageData(0,0,480,800);
}

// Keep the source pixel under the pointer stationary, except when clamped at the edges.
export function reposition(photo:ImageBitmap, crop:Crop, zoom:number, x:number,y:number, dx=0,dy=0): Crop {
  const [width,height]=dimensions(photo,crop);
  const [left,top,w,h]=sleepCrop(width,height,crop.zoom,crop.x,crop.y);
  const [, ,nw,nh]=sleepCrop(width,height,zoom,0,0);
  const percent=(offset:number,room:number)=>room<1e-6 ? 50 : Math.min(100, Math.max(0,offset*100/room));
  return {...crop,zoom,x:percent(left+x*(w-nw)-dx*w,width-nw),y:percent(top+y*(h-nh)-dy*h,height-nh)};
}
