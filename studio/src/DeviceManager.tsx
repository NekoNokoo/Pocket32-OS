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

const readerLabels = {
  disabled: tr("X4 Pro · LAN выключен"), unpaired: tr("X4 Pro · подключить"),
  paired: tr("X4 Pro · нет связи"), online: tr("X4 Pro · на связи"),
};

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

export function DeviceManager({ bridge, trigger }: { bridge: BridgeConnection; trigger: Ref<HTMLButtonElement> }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);

  const online = bridge.status === 'online';
  const request = bridge.request;
  const [status, setStatus] = useState<DeviceStatus>();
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

  const panel = <div className="device-panel">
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
    {online && typeof status?.mediaEnabled === 'boolean' &&
      <div className="startup-group media-access">
        <label>
          <input type="checkbox" checked={mediaPending ?? status.mediaEnabled} disabled={loading}
            onChange={event => void setMedia(event.target.checked)} />
          {tr("Управлять мультимедиа с ридера")}
        </label>
        <p role="status">{mediaPending !== undefined ? tr("Сохраняем…") : status.mediaEnabled
          ? tr("Разрешены медиакнопки опубликованного профиля. Перемотка зависит от плеера.")
          : tr("Включите для паузы, переключения треков, перемотки и громкости. Предпросмотр на ПК работает отдельно.")}</p>
      </div>}
    {(problem || (online && statusProblem)) && <p role="alert" className="error">{problem || statusProblem}</p>}
    {online && status?.state === 'online' && <EinkControls request={request} />}
    {online && status?.state === 'online' && <PowerControls request={request} />}
    {bridge.mode === 'windows' && status && status.state !== 'online' &&
      <DesktopButton bridge={bridge} panel="setup" />}
    <ClockHelp />
    <SleepPicture connected={online && status?.state === 'online'} request={request} />
  </div>;
  return <>
    <button ref={trigger} type="button" className="quiet reader-state" aria-label={tr("Устройства")} aria-describedby="reader-connection" data-state={online ? status?.state : undefined} onClick={() => {
      dialog.current?.showModal();
      setOpen(true);
    }}>{tr("Устройства")}{bridge.mode === 'windows' && <span id="reader-connection">
        {!online || !status ? 'X4 Pro · —' : readerLabels[status.state]}
      </span>}</button>
    <dialog className="panel device-dialog" ref={dialog} aria-labelledby="device-dialog-title" onClose={() => { setOpen(false); setConfirm(false); setCode(undefined); setProblem(''); }}>
      <div className="panel-heading">
        <h2 id="device-dialog-title">{tr("Устройства")}</h2>
        <button type="button" className="icon-button" aria-label={tr("Закрыть")} onClick={() => dialog.current?.close()}>×</button>
      </div>
      {open && panel}
    </dialog>
  </>;
}
