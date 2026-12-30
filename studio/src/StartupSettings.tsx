import { DesktopButton } from './DesktopButton';
import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import type { MetricKey, StartupSave, StartupState, SensorProbe, SensorProbeResult } from '../../protocol/types';
import type { BridgeConnection } from './connection';

const sensors: [MetricKey, string][] = [
  ['cpu.temperature.celsius', tr("Процессор")],
  ['gpu.radeon.temperature.celsius', 'Radeon'],
  ['disk.temperature.celsius', tr("Накопители")],
];

export function StartupSettings({ bridge }: { bridge: BridgeConnection }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [settings, setSettings] = useState<StartupState>();
  const [error, setError] = useState('');
  const [saved, setSaved] = useState(false);
  const [choose, setChoose] = useState(false);
  const [configured, setConfigured] = useState(false);
  const [probe, setProbe] = useState<boolean>();
  const [checking, setChecking] = useState(false);
  const [port, setPort] = useState('');
  const { request, status, generation, sample } = bridge;

  function load(value: StartupState) {
    setProbe(undefined);
    setSettings(value);
    setConfigured(value.monitor);
    setChoose(false);
    setPort(String(value.port || 8085));
  }

  useEffect(() => {
    if (!open) return;
    let active = true;
    setSettings(undefined);
    setSaved(false);
    setError('');
    if (status !== 'online') {
      setError(tr("Связь с Bridge прервана"));
      return;
    }
    request('startup.get', {}).then(reply => {
      if (active) load(reply.payload as StartupState);
    }).catch(reason => { if (active) setError(reason.message); });
    return () => { active = false; };
  }, [open, generation, request, status]);

  const pick = !!settings?.monitor && (!configured || choose);
  async function save() {
    if (!settings || busy) return;
    setBusy(true);
    setError('');
    setSaved(false);
    const payload: StartupSave = {
      login: settings.login, tray: settings.tray, monitor: settings.monitor,
      port: settings.port ? Number(port) : 0, choose: pick,
    };
    try {
      const reply = await request('startup.save', payload);
      if (reply.type !== 'startup.state') throw new Error(tr("Bridge не подтвердил настройки"));
      load(reply.payload as StartupState);
      setSaved(true);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : tr("Не удалось сохранить настройки"));
    } finally { setBusy(false); }
  }

  async function testSensors() {
    setChecking(true);
    setProbe(undefined);
    setError('');
    try {
      const payload: SensorProbe = { port: Number(port) };
      const reply = await request('startup.probe', payload);
      if (reply.type !== 'startup.probed') throw new Error(tr("Bridge не подтвердил запрос"));
      setProbe((reply.payload as SensorProbeResult).available);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : tr("Не удалось прочитать настройки датчиков"));
    } finally { setChecking(false); }
  }

  const metrics = sample && !sample.stale && status === 'online' ? sample.data.metrics : undefined;
  const readings = sensors.map(([key, name]) => {
    const reading = metrics?.[key];
    return { name, value: reading?.status === 'ok' ? reading.value : undefined };
  });
  const active = readings.some(item => item.value !== undefined);
  const close = () => dialog.current?.close();
  return <>
    <button className="quiet" type="button" disabled={status !== 'online'}
      onClick={() => { dialog.current?.showModal(); setOpen(true); }}>{tr("Запуск и мониторинг")}</button>
    <dialog className="panel device-dialog startup-dialog" ref={dialog} aria-labelledby="startup-title"
      onClose={() => setOpen(false)} onCancel={e => { if (busy || checking) e.preventDefault(); }}>
      <div className="panel-heading">
        <h2 id="startup-title">{tr("Запуск и мониторинг")}</h2>
        <button type="button" className="icon-button" disabled={busy || checking} aria-label={tr("Закрыть")} onClick={close}>×</button>
      </div>
      {!settings && !error && <p role="status">{tr("Читаем настройки Windows…")}</p>}
      {settings && <form onSubmit={e => { e.preventDefault(); void save(); }} onChange={() => { setSaved(false); setError(''); setProbe(undefined); }}>
        <fieldset className="panel-group" disabled={busy || checking}>
          <div className="sensor-readings">
            {readings.map(({ name, value }) => <div key={name}>{name}
              <strong>{value === undefined ? '—' : Math.round(value) + ' °C'}</strong>
            </div>)}
          </div>
          <div className="startup-group">
            <h3>Windows</h3>
            <label><input type="checkbox" checked={settings.login}
              onChange={e => setSettings({ ...settings, login: e.target.checked })} />{tr("Запускать Pocket32 при входе в Windows")}</label>
            <label><input type="checkbox" checked={settings.tray} disabled={!settings.login}
              onChange={e => setSettings({ ...settings, tray: e.target.checked })} />{tr("Сворачивать в трей при автозапуске")}</label>
          </div>
          <div className="startup-group">
            <h3>{tr("Датчики")} · LibreHardwareMonitor</h3>
            <p>{tr("Для температур и вентиляторов откройте LibreHardwareMonitor, включите Remote Web Server и проверьте порт. Загрузка CPU и RAM доступна отдельно.")}</p>
            <label><input type="checkbox" checked={!!settings.port} onChange={e =>
              setSettings({ ...settings, port: e.target.checked ? 8085 : 0, monitor: e.target.checked && settings.monitor })} />
              {tr("Получать показания с этого компьютера")}</label>
            {!!settings.port && <>
              <label><input type="checkbox" checked={settings.monitor}
                onChange={e => setSettings({ ...settings, monitor: e.target.checked })} />
                {tr("Запускать LibreHardwareMonitor вместе с Pocket32")}</label>
              {settings.monitor && configured && <label><input type="checkbox" checked={choose}
                onChange={e => setChoose(e.target.checked)} />{tr("Выбрать другой файл при сохранении")}</label>}
              {pick && <p>{tr("При сохранении Windows предложит выбрать LibreHardwareMonitor.exe. Может потребоваться разрешение администратора.")}</p>}
              <label>{tr("Порт LibreHardwareMonitor")}<input type="number" min={1} max={65535} required value={port}
                onChange={e => setPort(e.target.value)} /></label>
              <button type="button" className="quiet" onClick={() => void testSensors()}
                disabled={!Number.isInteger(Number(port)) || Number(port) < 1 || Number(port) > 65535}>
                {checking ? tr("Проверяем подключение…") : tr("Проверить датчики")}
              </button>
              {probe !== undefined && <div role="status" className={probe ? 'success' : 'warning'}>
                <strong>{probe ? tr("Датчики доступны") : tr("Нет показаний на этом порту")}</strong>
                <p>{probe ? tr("Нажмите «Сохранить», чтобы применить настройки.") :
                  tr("Убедитесь, что сервер запущен, порт совпадает и в LibreHardwareMonitor видны датчики.")}</p>
              </div>}
              {probe === undefined && !active && <p>{tr("Показаний пока нет. Проверьте, что в LibreHardwareMonitor включён Remote Web Server и совпадает порт.")}</p>}
              {probe === undefined && active && readings[0].value === undefined && <p>{tr("Проверьте раздел Temperatures у процессора в LibreHardwareMonitor.")}</p>}
            </>}
          </div>
          <div className="startup-actions">
            <button type="button" className="quiet" onClick={close}>{tr("Закрыть")}</button>
            <button type="submit" className="primary">{busy ? tr("Сохранение…") : pick ? tr("Выбрать EXE и сохранить") : tr("Сохранить")}</button>
          </div>
        </fieldset>
      </form>}
      <DesktopButton bridge={bridge} panel="updates" />
      {saved && <p role="status" className={settings?.warning ? 'warning' : 'success'}>{settings?.warning ?? tr("Настройки сохранены")}</p>}
      {error && <p role="alert" className="error">{error}</p>}
    </dialog>
  </>;
}
