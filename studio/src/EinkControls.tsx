import { tr } from './language';
import { useEffect, useState } from 'react';
import type { EinkSettings } from '../../protocol/types';
import type { BridgeConnection } from './connection';

const presets = [12, 60, 300];

export function EinkControls({ request }: { request: BridgeConnection['request'] }) {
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

  return <section className="sleep-picture" aria-labelledby="eink-title">
    <h2 id="eink-title">{tr("Обновление E-Ink")}</h2>
    {settings && <>
      <label>{tr("Режим E-Ink")}
        <select disabled={busy} value={settings.mode} onChange={e => {
          const mode = Number(e.target.value);
          update({ mode, fullAfter: presets[mode] ?? settings.fullAfter });
        }}>
          <option value="0">{tr("Качество · 12")}</option>
          <option value="1">{tr("Баланс · 60")}</option>
          <option value="2">{tr("Мониторинг ПК · 300")}</option>
          <option value="3">{tr("Пользовательский")}</option>
        </select>
      </label>
      {settings.mode === 3 && <label>{tr("Быстрых обновлений до очистки")}
        <input type="number" min="12" max="300" disabled={busy} value={settings.fullAfter || ''}
          onChange={e => update({fullAfter: Number(e.target.value)})} />
      </label>}
      <label>{tr("Интервал показателей")}
        <select value={settings.intervalMs} disabled={busy} onChange={e => update({intervalMs: Number(e.target.value)})}>
          <option value="0">{tr("Из профиля")}</option>
          {[...new Set([1000, 2000, 3000, 5000, 10000, 15000, 30000, 60000, settings.intervalMs])]
            .filter(Boolean).sort((a,b) => a-b).map(ms => <option key={ms} value={ms}>{ms / 1000} {tr("с")}</option>)}
        </select>
      </label>
      <p>{tr("Лимит действует для всех панелей. При больших изменениях очистка возможна раньше.")}
        {settings.fullAfter > 60 && tr(" Экспериментальный интервал. Если остаются следы, очистите экран и уменьшите лимит.")}</p>
      <div className="device-actions">
        <button type="button" className="primary" onClick={() => void send(false)}
          disabled={busy || !Number.isInteger(settings.fullAfter) || settings.fullAfter < 12 || settings.fullAfter > 300}>{tr("Сохранить режим")}</button>
        <button type="button" className="quiet" disabled={busy} onClick={() => void send(true)}>{tr("Очистить экран")}</button>
      </div>
    </>}
    {error && <p className="error">{error}</p>}
    {!settings && error && <button type="button" className="quiet" onClick={() => setRevision(n => n + 1)}>{tr("Проверить ещё раз")}</button>}
    {notice && <p role="status">{notice}</p>}
  </section>;
}
