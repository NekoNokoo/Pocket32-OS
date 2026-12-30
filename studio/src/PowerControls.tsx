import { tr } from './language';
import { useEffect, useState } from 'react';
import type { PowerSettings } from '../../protocol/types';
import type { BridgeConnection } from './connection';

const durations = new Map([
  [1, tr("1 минута")], [5, tr("5 минут")], [10, tr("10 минут")], [30, tr("30 минут")],
  [60, tr("1 час")], [180, tr("3 часа")], [0, tr("Никогда")],
]);

export function PowerControls({ request }: { request: BridgeConnection['request'] }) {
  const [settings, setSettings] = useState<PowerSettings>();
  const [custom, setCustom] = useState(false);
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    let active = true;
    setError('');
    request('power.get', {}).then(reply => {
      if (!active) return;
      if (reply.type !== 'power.settings') throw new Error(tr("Не удалось получить настройки сна"));
      const value = reply.payload as PowerSettings;
      setCustom(!durations.has(value.minutes));
      setSettings(value);
    }).catch(reason => { if (active) setError(reason.message); });
    return () => { active = false; };
  }, [request, revision]);

  function update(change: Partial<PowerSettings>) {
    if (settings) setSettings({ ...settings, ...change });
    setSaved(false);
    setError('');
  }

  async function save() {
    setBusy(true);
    setSaved(false);
    setError('');
    try {
      const reply = await request('power.set', settings);
      if (reply.type !== 'power.saved') throw new Error(tr("Нет подтверждения от ридера"));
      setSaved(true);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : tr("Не удалось сохранить настройки сна"));
    } finally { setBusy(false); }
  }

  const never = !custom && settings?.minutes === 0;
  const invalid = custom && (!Number.isInteger(settings?.minutes) || !settings?.minutes ||
    settings.minutes < 1 || settings.minutes > 1440);
  return <section className="sleep-picture" aria-labelledby="power-title">
    <h2 id="power-title">{tr("Питание и сон")}</h2>
    {settings && <fieldset className="panel-group" disabled={busy}>
      <label>{tr("Автосон через")}
        <select value={custom ? 'custom' : settings.minutes} onChange={event => {
          const value = event.target.value;
          setCustom(value === 'custom');
          update({ minutes: value === 'custom' ? settings.minutes || 5 : Number(value) });
        }}>
          {Array.from(durations, ([minutes, name]) => <option key={minutes} value={minutes}>{name}</option>)}
          <option value="custom">{tr("Свой интервал")}</option>
        </select>
      </label>
      {custom && <label>{tr("Количество минут")}
        <input type="number" min={1} max={1440} required value={settings.minutes || ''}
          onChange={event => update({ minutes: Number(event.target.value) })} />
        {invalid && <span className="error">{tr("Укажите целое число от 1 до 1440.")}</span>}
      </label>}
      {never ? <p>{tr("Автосон отключён. Для сна нажмите Power на ридере.")}</p> : <>
        <label className="shortcut-permission"><input type="checkbox" checked={settings.keepOnline}
          onChange={e => update({ keepOnline: e.target.checked })} />{tr("Не засыпать при связи с ПК")}</label>
        {settings.keepOnline && <label className="shortcut-permission"><input type="checkbox" checked={settings.afterDisconnect}
          onChange={e => update({ afterDisconnect: e.target.checked })} />{tr("Включать таймер после потери связи")}</label>}
        <label className="shortcut-permission"><input type="checkbox" checked={settings.keepCharging}
          onChange={e => update({ keepCharging: e.target.checked })} />{tr("Не засыпать при зарядке")}</label>
        <p>{!settings.keepOnline ? tr("Отсчёт идёт с последнего нажатия или касания, даже если компьютер на связи.")
          : settings.afterDisconnect ? tr("После отключения от Bridge отсчёт начнётся заново. При восстановлении связи таймер остановится.")
          : tr("После потери связи ридер останется активным до ручного сна.")}</p>
      </>}
      <button type="button" className="primary" disabled={invalid} onClick={() => void save()}>
        {busy ? tr("Сохранение…") : tr("Сохранить настройки сна")}
      </button>
    </fieldset>}
    {error && <p role="alert" className="error">{error}</p>}
    {!settings && error && <button type="button" className="quiet" onClick={() => setRevision(n => n + 1)}>{tr("Проверить настройки сна")}</button>}
    {saved && <p role="status" className="success">{tr("Настройки сна сохранены на microSD")}</p>}
  </section>;
}
