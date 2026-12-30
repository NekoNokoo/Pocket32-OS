import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import type { BridgeConnection } from './connection';
import { decodeImage, packMonochrome } from './monoImport';
import { sleepCrop } from './sleepCrop';

const initial = { zoom: 1, x: 50, y: 50 };

export function SleepPicture({ connected, request }: {
  connected: boolean; request: BridgeConnection['request'];
}) {
  const [photo, setPhoto] = useState<ImageBitmap>();
  const [crop, setCrop] = useState(initial);
  const [contrast, setContrast] = useState(100);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [result, setResult] = useState('');
  const picker = useRef<HTMLInputElement>(null);
  const preview = useRef<HTMLCanvasElement>(null);
  const bits = useRef('');
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  useEffect(() => () => photo?.close(), [photo]);

  useEffect(() => {
    bits.current = '';
    if (!photo || !preview.current) return;
    const ctx = preview.current.getContext('2d', { alpha: false, willReadFrequently: true });
    if (!ctx) { setError(tr("Не удалось подготовить предпросмотр")); return; }
    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, 480, 800);
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(photo, ...sleepCrop(photo.width, photo.height, crop.zoom, crop.x, crop.y), 0, 0, 480, 800);
    const frame = ctx.getImageData(0, 0, 480, 800);
    const packed = packMonochrome(frame, contrast / 100);
    for (let i = 0; i < packed.length * 8; i++) {
      const value = packed[i >> 3] & (128 >> (i % 8)) ? 0 : 255;
      frame.data[i*4] = frame.data[i*4+1] = frame.data[i*4+2] = value;
    }
    ctx.putImageData(frame, 0, 0);
    bits.current = btoa(String.fromCharCode(...packed));
  }, [crop, photo, contrast]);

  async function load(file: File) {
    setBusy(tr("Открываем фото…"));
    setError(''); setResult(''); setPhoto(undefined);
    try {
      const image = await decodeImage(file, 16_000_000);
      if (!mounted.current) { image.close(); return; }
      setCrop(initial);
      setContrast(100);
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
    <h2 id="sleep-title">{tr("Экран сна")}</h2>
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
    {photo && <div className="sleep-edit">
      <canvas ref={preview} width={480} height={800} aria-label={tr("Предпросмотр заставки")} />
      <div>
        {([['zoom',tr("Масштаб")], ['x',tr("По горизонтали")], ['y',tr("По вертикали")]] as const).map(([key,title]) =>
          <label key={key}>{title}
            <input type="range" min={key === 'zoom' ? 1 : 0} max={key === 'zoom' ? 4 : 100}
              step={key === 'zoom' ? .05 : 1} value={crop[key]} disabled={!!busy}
              onChange={e => {
                setCrop({ ...crop, [key]: e.target.valueAsNumber });
                setResult(''); setError('');
              }} />
          </label>)}
        <label>{tr("Контраст")} {contrast}%
          <input type="range" min={0} max={200} value={contrast} disabled={!!busy}
            aria-valuetext={`${contrast}%`} onChange={e => {
              setContrast(e.target.valueAsNumber);
              setResult(''); setError('');
            }} />
        </label>
        <button type="button" className="quiet" disabled={!!busy}
          onClick={() => { setCrop(initial); setResult(''); }}>{tr("По центру")}</button>
      </div>
    </div>}
    {!connected && <p>{tr("Для отправки подключите ридер к Bridge.")}</p>}
    <div className="device-actions">
      {photo && <button className="primary" type="button" disabled={!connected || !!busy}
        onClick={() => void send(false)}>{tr("Отправить на ридер")}</button>}
      <button className="quiet" type="button" disabled={!connected || !!busy}
        onClick={() => void send(true)}>{tr("Вернуть стандартную заставку")}</button>
    </div>
    {(busy || result) && <p role="status">{busy || result}</p>}
    {error && <p className="error" role="alert">{error}</p>}
  </section>;
}
