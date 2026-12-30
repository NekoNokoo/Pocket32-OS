import { tr } from './language';
import { useEffect, useState } from 'react';
import type { EinkSettings } from '../../protocol/types';
import type { BridgeConnection } from './connection';

const presets = [
  {limit:12, name:tr("Чистота"), icon:'M2 7l10-5 10 5-10 5zM2 12l10 5 10-5M2 17l10 5 10-5'},
  {limit:60, name:tr("Баланс"), icon:'M12 2v19M8 21h8M4 5h16M5 5l-4 10h8zM19 5l-4 10h8zM1 15q4 5 8 0M15 15q4 5 8 0'},
  {limit:300, name:tr("Скорость"), icon:'M15 1L4 14h7l-2 9 11-13h-7z'},
];

export function EinkControls({ request, profileMs }: { profileMs?: number; request: BridgeConnection['request'] }) {
  const [settings, setSettings] = useState<EinkSettings>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    let active = true;
    setError('');
    request('eink.get', {}).then(reply => {
      if (active && reply.type === 'eink.settings') setSettings(reply.payload as EinkSettings);
    }).catch(e => { if (active) setError(e.message); });
    return () => { active = false; };
  }, [request, revision]);

  function update(change: Partial<EinkSettings>) {
    if (settings) setSettings({ ...settings, ...change });
    setNotice('');
    setError('');
  }

  async function send(clear: boolean) {
    setBusy(true);
    setError('');
    setNotice('');
    try {
      const result = await request(clear ? 'eink.clear' : 'eink.set', clear ? {} : settings);
      if (result.type !== 'eink.saved') throw new Error(tr("Нет подтверждения от ридера"));
      setNotice(clear ? tr("Ридер принял запрос очистки") : tr("Режим сохранён на ридере"));
    } catch (e) {
      setError(e instanceof Error ? e.message : tr("Не удалось связаться с ридером"));
    } finally { setBusy(false); }
  }

  const invalid = settings && (!Number.isInteger(settings.fullAfter) || settings.fullAfter < 12 || settings.fullAfter > 300);
  const interval = settings?.intervalMs || profileMs;
  const example = (limit: number) => {
    if (!interval) return null;
    const seconds = limit * interval / 1000;
    return <small>{seconds % 60 === 0 ? seconds / 60 + tr(" мин") : seconds + tr(" сек")}
      {tr(" при шаге ")}{interval / 1000} {tr("с")}</small>;
  };
  return <section className="reader-eink" aria-labelledby="eink-title">
    <div className="reader-card">
      <h2 id="eink-title">{tr("Режим обновления")}</h2>
      {!settings && !error && <p role="status">{tr("Загрузка…")}</p>}
      {settings && <>
        <div className="eink-modes">
          {presets.map(({limit, name, icon}, mode) =>
            <button type="button" key={mode} disabled={busy} aria-pressed={settings.mode === mode}
              onClick={() => update({mode, fullAfter:limit})}>
              <svg aria-hidden="true" viewBox="0 0 24 24"><path d={icon} /></svg>
              <strong>{name}</strong>
              <span>{limit} {tr("быстрых обновлений")}</span>
              {example(limit)}
            </button>)}
        </div>
        <div className="eink-row">
          <button type="button" className="quiet" disabled={busy} aria-pressed={settings.mode === 3}
            onClick={() => update({mode:3})}>{tr("Свой лимит")}</button>
          {settings.mode === 3 && <label>{tr("Быстрых обновлений до очистки")}
            <input type="number" min="12" max="300" required disabled={busy} value={settings.fullAfter || ''}
              aria-invalid={invalid} onChange={e => update({fullAfter: Number(e.target.value)})} />
          </label>}
        </div>
        {invalid && <p className="error">{tr("Укажите целое число от 12 до 300.")}</p>}
        <p className="secondary">{tr("Число на карточке — лимит быстрых обновлений до полной очистки. Время указано для непрерывных изменений. Одинаковые кадры пропускаются, а при больших изменениях экран может очиститься раньше.")}
          {settings.fullAfter > 60 && tr(" Экспериментальный интервал. Если остаются следы, очистите экран и уменьшите лимит.")}</p>
        <label className="eink-row">{tr("Интервал обновления данных")}
          <select value={settings.intervalMs} disabled={busy} onChange={e => update({intervalMs: Number(e.target.value)})}>
            <option value="0">{tr("Из профиля")}{profileMs ? ' · ' + profileMs / 1000 + ' ' + tr("с") : ''}</option>
            {[...new Set([1000, 2000, 3000, 5000, 10000, 15000, 30000, 60000, settings.intervalMs])]
              .filter(Boolean).sort((a,b) => a-b).map(ms => <option key={ms} value={ms}>{ms / 1000} {tr("с")}</option>)}
          </select>
        </label>
        <div className="eink-row eink-clear">
          <div><strong>{tr("Полная очистка экрана")}</strong><p className="secondary">{tr("Убирает следы предыдущих кадров.")}</p></div>
          <button type="button" className="quiet" disabled={busy} onClick={() => void send(true)}>{tr("Очистить сейчас")}</button>
        </div>
      </>}
    </div>
    {error && <p role="alert" className="error">{error}</p>}
    {!settings && error && <button type="button" className="quiet" onClick={() => setRevision(n => n + 1)}>{tr("Проверить ещё раз")}</button>}
    {notice && <p role="status">{notice}</p>}
    {settings && <button type="button" className="primary" onClick={() => void send(false)}
      disabled={busy || invalid}>{tr("Сохранить на ридере")}</button>}
  </section>;
}
