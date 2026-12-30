import { packMonochrome } from './monoImport';

export type Point = { x: number; y: number };
export const straight: Point[] = [{x:0,y:0},{x:255,y:255}];
export const neutral = {
  exposure: 0, brightness: 0, contrast: 100, gamma: 1, shadows: 0, highlights: 0,
  black: 0, white: 255, sharpness: 0, noise: 0,
};
export type Tone = typeof neutral;
export const clamp = (v:number, max=255) => Math.min(max, Math.max(0,v));

// Piecewise cubic Hermite interpolation with a zero tangent at local extrema.
export function curveTable(points: Point[]) {
  const table = new Uint8ClampedArray(256);
  const slopes = points.slice(1).map((p,i) => (p.y-points[i].y)/(p.x-points[i].x));
  const tangent = [slopes[0], ...slopes.slice(1).map((v,i) =>
    v*slopes[i] <= 0 ? 0 : 2*v*slopes[i]/(v+slopes[i])), slopes[slopes.length-1]];
  for (let i=0; i<slopes.length; i++) {
    const a=points[i], b=points[i+1], width=b.x-a.x;
    for (let x=a.x; x<=b.x; x++) {
      const t=(x-a.x)/width, u=1-t;
      table[x] = a.y*u*u*(1+2*t) + b.y*t*t*(1+2*u) + width*t*u*(u*tangent[i]-t*tangent[i+1]);
    }
  }
  return table;
}

export function toneTable(t:Tone, points:Point[]) {
  const curve = curveTable(points);
  const gain = 2 ** t.exposure;
  return Uint8Array.from({length:256}, (_,i) => {
    let v = clamp((gain*i-t.black)/(t.white-t.black), 1) ** (1/t.gamma);
    const weight = 4*v*(1-v);
    v += weight*((1-v)**2*t.shadows + v*v*t.highlights)/100;
    v = (v-.5)*t.contrast/100 + .5 + t.brightness/200;
    return curve[Math.round(clamp(v*255))];
  });
}

// Work on a separate plane so the next slider change always starts from the original crop.
export function packPhoto(frame: ImageData, tone:Tone, points:Point[]) {
  if (points === straight && (Object.keys(neutral) as (keyof Tone)[])
    .every(k => k === 'contrast' || tone[k] === neutral[k])) {
    return packMonochrome(frame,tone.contrast/100);
  }
  const {width:w,height:h,data}=frame;
  const pixels=new Float32Array(w*h);
  for (let i=0,j=0; i<pixels.length; i++,j+=4)
    pixels[i]=.2126*data[j]+.7152*data[j+1]+.0722*data[j+2];

  function detail(amount:number, smooth:boolean) {
    if (!amount) return;
    const source=pixels.slice();
    for (let y=0;y<h;y++) {
      const up=y ? -w : 0, down=y+1<h ? w : 0;
      for (let x=0;x<w;x++) {
        const i=y*w+x, l=x ? i-1 : i, r=x+1<w ? i+1 : i, v=source[i];
        const blur=(source[l+up]+2*source[i+up]+source[r+up]+2*source[l]+4*v+
          2*source[r]+source[l+down]+2*source[i+down]+source[r+down])/16;
        const residual=v-blur;
        pixels[i]=smooth ? v-residual*amount/(1+(residual/42)**2) : v+residual*amount;
      }
    }
  }
  detail(tone.noise/100,true);
  detail(tone.sharpness/50,false);
  const lut=toneTable(tone,points);
  const gray=new ImageData(w,h);
  for (let i=0,j=0; i<pixels.length; i++,j+=4)
    gray.data[j]=gray.data[j+1]=gray.data[j+2]=lut[Math.round(clamp(pixels[i]))];
  return packMonochrome(gray);
}
