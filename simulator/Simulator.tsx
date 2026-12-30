import { tr } from '../studio/src/language';
import { useState } from 'react';
import { viewport } from '../protocol/types';
import { ConnectionGate, Shell } from '../studio/src/Shell';
import { useBridge } from '../studio/src/connection';
import { EInkScreen } from './EInkScreen';
import { DeviceKeys } from './DeviceKeys';
import { useDeviceControls } from './deviceControls';
import { makeFrame } from './render';
import { useDeviceClock } from './deviceClock';
import { TelemetryReadings } from './TelemetryReadings';

export function Simulator() {
  const [connected, setConnected] = useState(true);
  const bridge = useBridge('device', connected);
  const minute = useDeviceClock();
  const [battery, setBattery] = useState(82);
  const [latency, setLatency] = useState(60);
  const [reset, setReset] = useState(0);
  const [result, setResult] = useState('');
  const [pending, setPending] = useState(false);

  const profile = bridge.record?.profile;
  const online = connected && bridge.status === 'online';
  const execute = async (id: string) => {
    if (!online || pending) return;
    setPending(true);
    setResult(tr("Выполняется…"));
    try {
      const response = await bridge.request('action.execute', { id });
      setResult((response.payload as { message: string }).message);
    } catch (error) {
      setResult((error as Error).message);
    } finally {
      setPending(false);
    }
  };
  const controls = useDeviceControls(profile, id => void execute(id));
  if (!profile || bridge.status === 'idle' || bridge.status === 'connecting') {
    return <Shell role="device" bridge={bridge}><ConnectionGate bridge={bridge} /></Shell>;
  }
  const { position, sleeping } = controls;
  const page = profile.pages[position];
  const size = viewport(profile.orientation);
  const sample = bridge.sample;
  const stale = !!sample && (!online || sample.stale);
  const hostStatus = bridge.mode === 'mock' ? 'Bridge · Mock Mode' : 'Bridge · Windows';
  const staleStatus = stale ? tr("Устарело · ") + new Date(sample.at).toLocaleTimeString('ru-RU', {
    hour: '2-digit', minute: '2-digit', timeZone: 'UTC',
  }) + ' UTC' + (sample.data.mode === 'mock' ? ' · Mock Mode' : '') : '';
  const frame = makeFrame(size, page, profile.assets, (position + 1) + ' / ' + profile.pages.length, {
    version: profile.version,
    status: stale ? staleStatus : (online ? hostStatus : tr("Нет связи")),
    online, minute, battery, telemetry: sample?.data, asleep: sleeping,
  });

  return (
    <Shell role="device" bridge={bridge}>
      <div className="simulator-layout">
        <div className="stage simulator-stage">
          <div className="stage-header">
            <span>{profile.title}</span>
            <span className="frame-spec">{size.width} × {size.height}</span>
          </div>
          <div className={'device-frame ' + profile.orientation}>
            <EInkScreen frame={frame} page={page} blocked={!online || pending} asleep={sleeping}
              refreshMs={profile.refreshMs} latency={latency} reset={reset} onWidget={controls.press} onSwipe={controls.navigate} />
          </div>
          <DeviceKeys sleeping={sleeping} onGesture={controls.gesture} onPower={controls.togglePower} />
        </div>

        <aside className="sim-controls">
          <section className="panel">
            <h2>{tr("Устройство")}</h2>
            <div className="slider">
              <label htmlFor="battery">{tr("Заряд")}</label><output htmlFor="battery">{battery}%</output>
              <input id="battery" type="range" min="0" max="100" value={battery} onChange={event => setBattery(event.target.valueAsNumber)} />
            </div>
            <div className="slider">
              <label htmlFor="latency">{tr("Задержка E‑Ink")}</label><output htmlFor="latency">{latency} {tr("мс")}</output>
              <input id="latency" type="range" min="0" max="600" step="20" value={latency} onChange={event => setLatency(event.target.valueAsNumber)} />
            </div>
            <button className="quiet" type="button" onClick={() => setReset(reset + 1)}>{tr("Полное обновление")}</button>
          </section>
          <section className="panel">
            <h2>{tr("Связь")}</h2>
            {stale && <p role="status" className="warning">{tr("Телеметрия устарела")}</p>}
            <TelemetryReadings telemetry={bridge.sample?.data} timestamp={bridge.sample?.at} showTimestamp />
            <button className="quiet" type="button" onClick={() => setConnected(!connected)}>
              {connected ? tr("Разорвать связь") : tr("Восстановить связь")}
            </button>
          </section>
          <section className="panel">
            <h2>{tr("Последнее действие")}</h2>
            <p className="action-result" role="status">{result || tr("Действий ещё не было")}</p>
          </section>
        </aside>
      </div>
    </Shell>
  );
}
