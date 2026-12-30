import { tr } from './language';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { BridgeConnection } from './connection';
import { decodeImage } from './monoImport';
import { centered, drawCrop, reposition, type Crop } from './sleepCrop';
import { neutral, straight, packPhoto } from './photoTone';
import { Curve, Light, Slider } from './PhotoControls';
import './photo.css';

export function SleepPicture({ connected, request }: {
  connected: boolean; request: BridgeConnection['request'];
}) {
  const [photo, setPhoto] = useState<ImageBitmap>();
  const [crop, setCrop] = useState(centered);
  const [tone,setTone] = useState(neutral);
  const [points,setPoints] = useState(straight);
  const [tab,setTab] = useState(0);
  const source = useRef<ImageData | undefined>(undefined);
  const pan = useRef<{id:number; x:number; y:number; start:Crop} | undefined>(undefined);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [result, setResult] = useState('');
  const picker = useRef<HTMLInputElement>(null);
  const preview = useRef<HTMLCanvasElement>(null);
  const display = useRef<HTMLCanvasElement>(null);
  const bits = useRef('');
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  useEffect(() => () => photo?.close(), [photo]);

  // Minify the actual packed pixels with area filtering. Browser bilinear CSS scaling
  // otherwise aliases the 4×4 E-Ink dither into visible stripes at laptop sizes.
  function scalePreview() {
    const input=preview.current, output=display.current;
    if (!input || !output) return;
    const rect=input.getBoundingClientRect();
    const width=Math.round(rect.width*window.devicePixelRatio);
    const height=Math.round(rect.height*window.devicePixelRatio);
    if (!width || !height || width>=480) {
      output.hidden=true;
      return;
    }
    output.hidden=false;
    if (output.width!==width) output.width=width;
    if (output.height!==height) output.height=height;
    const ctx=output.getContext('2d',{alpha:false});
    if (ctx) {
      ctx.imageSmoothingQuality='high';
      ctx.drawImage(input,0,0,width,height);
    }
  }

  useEffect(()=>{
    if (!photo || !preview.current) return;
    const observer=new ResizeObserver(scalePreview);
    observer.observe(preview.current);
    window.addEventListener('resize',scalePreview);
    return ()=>{
      observer.disconnect();
      window.removeEventListener('resize',scalePreview);
    };
  },[photo]);

  function resetEdits() {
    setCrop(centered);
    setTone(neutral);
    setPoints(straight);
    setResult('');
    setError('');
  }

  useEffect(() => {
    const target=preview.current;
    if (!photo || !target || busy) return;
    function wheel(event:WheelEvent) {
      if (!photo || !target || event.ctrlKey || !event.deltaY) return;
      event.preventDefault();
      const bounds=target.getBoundingClientRect();
      setCrop(c=>{
        const zoom=Math.max(1,Math.min(4,Math.round((c.zoom-Math.sign(event.deltaY)*.1)*20)/20));
        return reposition(photo,c,zoom,(event.clientX-bounds.left)/bounds.width,(event.clientY-bounds.top)/bounds.height);
      });
    }
    target.addEventListener('wheel',wheel,{passive:false});
    return ()=>target.removeEventListener('wheel',wheel);
  },[photo,busy]);

  useLayoutEffect(() => {
    const ctx=preview.current?.getContext('2d',{alpha:false,willReadFrequently:true});
    source.current=photo && ctx ? drawCrop(ctx,photo,crop) : undefined;
  },[photo,crop]);

  useLayoutEffect(() => {
    bits.current='';
    if (!photo) return;
    setError(''); setResult('');
    const ctx=preview.current?.getContext('2d');
    if (!ctx || !source.current) { setError(tr("Не удалось подготовить предпросмотр")); return; }
    const packed=packPhoto(source.current,tone,points);
    const frame=ctx.createImageData(480,800);
    for (let i = 0; i < packed.length * 8; i++) {
      const value = packed[i >> 3] & (128 >> (i % 8)) ? 0 : 255;
      frame.data[i*4+3]=255;
      frame.data[i*4] = frame.data[i*4+1] = frame.data[i*4+2] = value;
    }
    ctx.putImageData(frame, 0, 0);
    scalePreview();
    bits.current = btoa(String.fromCharCode(...packed));
  }, [crop, photo, tone, points]);

  async function load(file: File) {
    setBusy(tr("Открываем фото…"));
    setError(''); setResult(''); setPhoto(undefined);
    try {
      const image = await decodeImage(file, 16_000_000);
      if (!mounted.current) { image.close(); return; }
      resetEdits();
      setPhoto(image);
    } catch (e) {
      setError(e instanceof Error ? e.message : tr("Не удалось прочитать файл"));
    } finally { setBusy(''); }
  }

  async function send(reset: boolean) {
    if (!connected || busy || (!reset && !bits.current)) return;
    setBusy(tr("Ждём подтверждения от ридера…"));
    setError(''); setResult('');
    try {
      const response = await request('sleep.set', { bits: reset ? '' : bits.current });
      if (response.type !== 'sleep.saved' || (response.payload as {custom?: boolean})?.custom !== !reset)
        throw new Error(tr("Ридер не подтвердил сохранение заставки"));
      if (reset) setPhoto(undefined);
      setResult(reset ? tr("Восстановлена стандартная заставка") : tr("Заставка сохранена на ридере"));
    } catch (e) {
      setError(e instanceof Error ? e.message : tr("Не удалось отправить заставку"));
    } finally { setBusy(''); }
  }

  return <section className="sleep-picture" aria-labelledby="sleep-title">
    <h2 className="sr-only" id="sleep-title">{tr("Экран сна")}</h2>
    <p>{tr("Заставка сохраняется на microSD и работает без компьютера.")}</p>
    <div className="sleep-source">
      <button type="button" className="quiet" disabled={!!busy} onClick={() => picker.current?.click()}>
        {photo ? tr("Заменить фото") : tr("Выбрать фото")}
      </button>
      <span className="secondary">{tr("JPG или PNG до 8 МиБ")}</span>
      <input ref={picker} hidden aria-label={tr("Фото для экрана сна")} type="file" accept="image/png,image/jpeg" disabled={!!busy}
        onChange={event => {
          const file = event.target.files?.[0];
          event.target.value = '';
          if (file) void load(file);
        }} />
    </div>
    {photo && <div className="photo-workbench">
      <div className="photo-stage">
        <div className="photo-proof">
        <canvas ref={preview} width={480} height={800} aria-label={tr("Предпросмотр заставки")}
          onPointerDown={e=>{
            if (busy || !e.isPrimary || e.button!==0) return;
            e.currentTarget.setPointerCapture(e.pointerId);
            pan.current={id:e.pointerId,x:e.clientX,y:e.clientY,start:crop};
          }}
          onLostPointerCapture={()=>{pan.current=undefined;}}
          onPointerMove={e=>{
            const drag=pan.current;
            if (busy || !drag || drag.id!==e.pointerId) return;
            const rect=e.currentTarget.getBoundingClientRect();
            setCrop(reposition(photo,drag.start,drag.start.zoom,0,0,
              (e.clientX-drag.x)/rect.width,(e.clientY-drag.y)/rect.height));
          }}/>
        <canvas ref={display} aria-hidden="true" className="photo-display"/>
        </div>
        <small>480 × 800 · E-Ink</small>
      </div>
      <fieldset className="photo-tools" disabled={!!busy}>
        <div className="photo-tabs">
          {[tr("Кадр"),tr("Свет и детали"),tr("Кривая")].map((name,i)=>
            <button type="button" key={name} aria-pressed={tab===i} onClick={()=>setTab(i)}>{name}</button>)}
        </div>
        {tab===0 && <>
          <p>{tr("Перетаскивайте фото мышью. Колесо меняет масштаб под курсором.")}</p>
          <Slider name={tr("Масштаб")} value={crop.zoom} min={1} max={4} step={.05} unit="×"
            set={zoom=>setCrop(reposition(photo,crop,zoom,.5,.5))}/>
          <Slider name={tr("По горизонтали")} value={crop.x} min={0} max={100} unit="%" set={x=>setCrop({...crop,x})}/>
          <Slider name={tr("По вертикали")} value={crop.y} min={0} max={100} unit="%" set={y=>setCrop({...crop,y})}/>
          <div className="photo-rotate">
            {([-1,1] as const).map(dir=><button type="button" key={dir} className="quiet"
              aria-label={dir===1?tr("Повернуть вправо"):tr("Повернуть влево")}
              onClick={()=>setCrop({...crop,turns:(crop.turns+dir+4)%4,flipX:crop.flipY,flipY:crop.flipX,
                x:dir===1?100-crop.y:crop.y,y:dir===1?crop.x:100-crop.x})}>
              {dir===1?'↻':'↺'} 90°</button>)}
            <button type="button" className="quiet" aria-pressed={crop.flipX}
              onClick={()=>setCrop({...crop,flipX:!crop.flipX,x:100-crop.x})}>{tr("Отразить по горизонтали")}</button>
            <button type="button" className="quiet" aria-pressed={crop.flipY}
              onClick={()=>setCrop({...crop,flipY:!crop.flipY,y:100-crop.y})}>{tr("Отразить по вертикали")}</button>
          </div>
          <button type="button" className="quiet" onClick={()=>setCrop({...crop,zoom:1,x:50,y:50})}>{tr("По центру")}</button>
        </>}
        {tab===1 && <Light tone={tone} set={setTone}/>}
        {tab===2 && <Curve points={points} set={setPoints} disabled={!!busy}/>}
        <button type="button" className="quiet photo-reset" onClick={resetEdits}>{tr("Сбросить всё")}</button>
      </fieldset>
    </div>}
    {!connected && <p>{tr("Для отправки подключите ридер к Bridge.")}</p>}
    <div className="device-actions">
      {photo && <button className="primary" type="button" disabled={!connected || !!busy}
        onClick={() => void send(false)}>{tr("Отправить заставку")}</button>}
      <button className="quiet" type="button" disabled={!connected || !!busy}
        onClick={() => void send(true)}>{tr("Вернуть стандартную заставку")}</button>
    </div>
    {(busy || result) && <p role="status">{busy || result}</p>}
    {error && <p className="error" role="alert">{error}</p>}
  </section>;
}
