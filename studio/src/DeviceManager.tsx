import './reader-settings.css';
import { DesktopButton } from './DesktopButton';
import { tr } from './language';
import { PowerControls } from './PowerControls';
import { EinkControls } from './EinkControls';
import { SleepPicture } from './SleepPicture';
import { type Ref, useEffect, useRef, useState } from 'react';
import type { DeviceMediaPermission, DevicePairingCode, DeviceStatus } from '../../protocol/types';
import type { BridgeConnection } from './connection';

const deviceLabels: Record<DeviceStatus['state'], string> = {
  disabled: tr("LAN-вход выключен"),
  unpaired: tr("Ожидает сопряжения"),
  paired: tr("Сопряжено · нет связи"),
  online: tr("Устройство на связи"),
};

const sections = {
  general: [tr("Общие"), 'M4 6h16M4 12h16M4 18h16M8 4v4M16 10v4M10 16v4'],
  eink: [tr("Экран E-Ink"), 'M2 4h20v13H2zM12 17v4M8 21h8'],
  power: [tr("Сон и питание"), 'M6 4h12v18H6zM10 2h4M13 8l-3 5h4l-3 5'],
  picture: [tr("Заставка"), 'M3 3h18v18H3zM3 18l6-6 4 4 3-3 5 5M16 7v1'],
  media: [tr("Мультимедиа"), 'M3 9h4l5-5v16l-5-5H3zM16 8q4 4 0 8M19 5q6 7 0 14'],
};
type Section = keyof typeof sections;

function ClockHelp() {
  const [stamp, setStamp] = useState('');
  const [expanded, setExpanded] = useState(false);
  useEffect(() => {
    if (!expanded) return;
    let timer: number;
    function tick() {
      const now = new Date();
      setStamp(now.toISOString().replace(/[-T:]/g, '').slice(0, 12));
      timer = window.setTimeout(tick, 60_000 - (now.getTime() % 60_000));
    }
    tick();
    return () => window.clearTimeout(timer);
  }, [expanded]);

  return <details className="clock-help" onToggle={event => setExpanded(event.currentTarget.open)}>
    <summary>{tr("Настроить часы ридера")}</summary>
    <p>{tr("Откройте на ридере «О системе» → «Часы UTC» и введите эти 12 цифр.")}</p>
    <output aria-label={tr("Время для ввода на ридере")}>{stamp}</output>
    <p>{tr("Это текущее время UTC по часам компьютера. Часовой пояс Windows учитывается отдельно. Прибавлять часы вручную не нужно.")}</p>
  </details>;
}

export function DeviceManager({ bridge, trigger, onStatus }: {
  bridge: BridgeConnection;
  trigger: Ref<HTMLButtonElement>;
  onStatus?: (state?: DeviceStatus['state']) => void;
}) {
  const [section, setSection] = useState<Section | 'pair'>('pair');
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);

  const online = bridge.status === 'online';
  const request = bridge.request;
  const [status, setStatus] = useState<DeviceStatus>();
  useEffect(() => onStatus?.(online ? status?.state : undefined), [onStatus, online, status?.state]);
  const [code, setCode] = useState<DevicePairingCode>();
  const [loading, setLoading] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [problem, setProblem] = useState('');
  const [mediaPending, setMediaPending] = useState<boolean>();
  const [statusProblem, setStatusProblem] = useState('');

  useEffect(() => {
    if (!online) {
      setStatus(undefined);
      setCode(undefined);
      setConfirm(false);
      return;
    }
    if (mediaPending !== undefined || (!open && bridge.mode !== 'windows')) return;
    let live = true;
    let pending = false;
    const refresh = async () => {
      if (pending || (!open && document.hidden)) return;
      pending = true;
      try {
        const response = await request('device.status', {});
        if (!live) return;
        const next = response.payload as DeviceStatus;
        setStatus(next);
        setStatusProblem('');
        setCode(previous => previous && next.codeAvailable &&
          previous.revision === next.codeRevision ? previous : undefined);
      } catch (error) {
        if (live) {
          setStatus(undefined);
          setCode(undefined);
          setStatusProblem(error instanceof Error ? error.message : tr("Не удалось обновить состояние устройства"));
        }
      } finally {
        pending = false;
      }
    };
    void refresh();
    const timer = window.setInterval(() => void refresh(), open ? 2000 : 10000);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [online, request, open, bridge.mode, mediaPending]);

  useEffect(() => {
    if (!code) return;
    const timer = window.setTimeout(() => setCode(undefined), Math.max(0, Date.parse(code.expiresAt) - Date.now()));
    return () => window.clearTimeout(timer);
  }, [code]);

  async function setMedia(enabled: boolean) {
    setMediaPending(enabled);
    setLoading(true);
    setProblem('');
    try {
      const payload: DeviceMediaPermission = { enabled };
      const reply = await request('device.media.set', payload);
      const next = reply.payload as DeviceStatus;
      if (reply.type !== 'device.status' || next.mediaEnabled !== enabled)
        throw new Error(tr("Bridge не подтвердил настройки"));
      setStatus(next);
    } catch (reason) {
      setProblem(reason instanceof Error ? reason.message : tr("Не удалось сохранить разрешения"));
    } finally { setMediaPending(undefined); setLoading(false); }
  }

  async function manage(kind: 'device.pairing.renew' | 'device.revoke') {
    setLoading(true);
    setProblem('');
    setCode(undefined);
    try {
      const response = await request(kind, {});
      if (kind === 'device.pairing.renew') {
        const next = response.payload as DevicePairingCode;
        setCode(next);
        setStatus(previous => previous && { ...previous, codeAvailable: true, codeRevision: next.revision });
      } else {
        setStatus(response.payload as DeviceStatus);
      }
      setConfirm(false);
    } catch (error) {
      setProblem(error instanceof Error ? error.message : tr("Bridge не подтвердил запрос"));
    } finally {
      setLoading(false);
    }
  }

  const pairing = <div className="device-panel reader-card">
    <div className="device-summary">
      <span className="device-name">{tr("LAN-устройство")}</span>
      <span role="status" aria-label={tr("Состояние LAN")}>{!online ? tr("Bridge недоступен") : status ? deviceLabels[status.state] : statusProblem ? tr("Статус недоступен") : tr("Проверяем подключение…")}</span>
      {online && status?.address && <code className="device-address">{status.address}</code>}
    </div>
    {online && (status?.state === 'disabled' ? <div className="setup-note">
        <strong>{tr("Как подключить X4 Pro")}</strong>
        <p>{bridge.mode === 'windows' ? tr("Вставьте microSD в компьютер. Мастер поможет выбрать сеть и карту. После перезапуска Bridge вернитесь сюда за кодом.") :
          tr("В Mock Mode используйте Pocket Simulator и код симулятора из терминала.")}</p>
      </div>
      : status && <>
        {code && <div className="device-code">
          <span>{tr("Введите код на X4 Pro")}</span>
          <output aria-label={tr("Код LAN")}>{code.code}</output>
        </div>}
        {confirm ? <div className="device-confirm">
          <p>{tr("Bridge отключит устройство и аннулирует выданный код.")}</p>
          <div className="device-actions">
            <button className="quiet" type="button" onClick={() => setConfirm(false)} disabled={loading}>{tr("Отмена")}</button>
            <button className="primary" type="button" onClick={() => void manage('device.revoke')} disabled={loading}>{tr("Подтвердить отзыв")}</button>
          </div>
        </div> : <div className="device-actions">
          <button className="primary" type="button" onClick={() => void manage('device.pairing.renew')} disabled={loading}>{tr("Новый код")}</button>
          <button className="quiet" type="button" onClick={() => setConfirm(true)}
            disabled={loading || (status.state === 'unpaired' && !status.codeAvailable)}>{tr("Отозвать доступ")}</button>
        </div>}
      </>)}
    {bridge.mode === 'windows' && status && status.state !== 'online' &&
      <DesktopButton bridge={bridge} panel="setup" />}
    <ClockHelp />
  </div>;

  const media = online && typeof status?.mediaEnabled === 'boolean' &&
      <div className="startup-group media-access">
        <label>
          <input type="checkbox" checked={mediaPending ?? status.mediaEnabled} disabled={loading}
            onChange={event => void setMedia(event.target.checked)} />
          {tr("Управлять мультимедиа с ридера")}
        </label>
        <p role="status">{mediaPending !== undefined ? tr("Сохраняем…") : status.mediaEnabled
          ? tr("Разрешены медиакнопки опубликованного профиля. Перемотка зависит от плеера.")
          : tr("Включите для паузы, переключения треков, перемотки и громкости. Предпросмотр на ПК работает отдельно.")}</p>
      </div>;

  const connected = online && status?.state === 'online';
  function show(next: Section | 'pair') {
    setSection(next);
    setOpen(true);
    dialog.current?.showModal();
  }
  const title = section === 'pair' ? tr("Устройства") : tr("Настройки");
  return <>
    <button ref={trigger} type="button" className="quiet reader-state" aria-describedby="reader-connection"
      data-state={online ? status?.state : undefined} onClick={() => show('pair')}>
      <svg aria-hidden="true" width="21" height="21" viewBox="0 0 24 24" fill="none" stroke="currentColor"
        strokeWidth="1.7" strokeLinejoin="round" strokeLinecap="round"><path d="M4 3h16v13H4zM8 21h8M12 16v5"/></svg>
      {tr("Устройства")}
    </button>
    <button type="button" className="quiet reader-settings" onClick={() => show('eink')}>
      <svg aria-hidden="true" width="21" height="21" viewBox="0 0 24 24" fill="none" stroke="currentColor"
        strokeWidth="1.7" strokeLinejoin="round" strokeLinecap="round"><path d="M9 3l1-2h4l1 2 3 2 2 0 2 4-2 2v3l2 2-2 4-3-1-2 2-1 2h-4l-1-2-3-2-2 1-2-4 2-2v-3L2 9l2-4h2zM16 12a4 4 0 1 1-8 0 4 4 0 1 1 8 0"/></svg>
      {tr("Настройки")}
    </button>
    <dialog className="reader-dialog" ref={dialog} aria-labelledby="device-dialog-title"
      onClose={() => { setOpen(false); setConfirm(false); setCode(undefined); setProblem(''); }}>
      {open && <>
        <header className="reader-bar">
          <strong>Pocket32 Studio</strong>
          <span data-online={connected}>{connected ? tr("X4 Pro подключён") : tr("Ридер не подключён")}</span>
          <button type="button" onClick={() => dialog.current?.close()}>← {tr("В редактор")}</button>
        </header>
        <div className="reader-body">
          <nav>
            <h2 id="device-dialog-title">{title}</h2>
            {section === 'pair' ? <ol>
              <li aria-current={status?.state === 'disabled' ? 'step' : undefined}>{tr("Сеть и карта")}</li>
              <li>{tr("Настройка ридера")}</li>
              <li aria-current={status && status.state !== 'disabled' ? 'step' : undefined}>{tr("Сопряжение")}</li>
            </ol> : (Object.keys(sections) as Section[]).map(key =>
              <button type="button" key={key} aria-current={section === key ? 'page' : undefined} onClick={() => setSection(key)}>
                <svg aria-hidden="true" viewBox="0 0 24 24"><path d={sections[key][1]} /></svg>{sections[key][0]}
              </button>)}
          </nav>
          <div className="reader-content">
            <h2>{section === 'pair' ? tr("Подключение") : sections[section][0]}</h2>
            {section === 'pair' ? pairing : <>
              {section === 'general' && <div className="reader-card"><ClockHelp /></div>}
              {connected ? <>
                <div hidden={section !== 'eink'}><EinkControls request={request} profileMs={bridge.record?.profile.refreshMs} /></div>
                <div hidden={section !== 'power'} className="reader-card"><PowerControls request={request} /></div>
              </> : (section === 'eink' || section === 'power') &&
                <div className="reader-card">
                  <p>{tr("Для изменения настроек подключите ридер.")}</p>
                  <button type="button" className="primary" onClick={() => setSection('pair')}>{tr("Подключение")}</button>
                </div>}
              <div hidden={section !== 'picture'} className="reader-card">
                <SleepPicture connected={connected} request={request} />
              </div>
              {section === 'media' && <div className="reader-card">{media || tr("Управление мультимедиа недоступно")}</div>}
            </>}
            {(problem || (online && statusProblem)) && <p role="alert" className="error">{problem || statusProblem}</p>}
          </div>
        </div>
      </>}
    </dialog>
  </>;
}
