import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import { viewport, type ActionCancelRequest, type Profile, type ScriptReport } from '../../protocol/types';
import { DeviceKeys } from '../../simulator/DeviceKeys';
import { EInkScreen } from '../../simulator/EInkScreen';
import { useDeviceControls } from '../../simulator/deviceControls';
import { makeFrame } from '../../simulator/render';
import { TelemetryReadings } from '../../simulator/TelemetryReadings';
import type { BridgeConnection } from './connection';

type Approval = { id: string; label: string; revision: number; generation: number };
type Result = { message: string; failed?: boolean; script?: ScriptReport; generation?: number };
type PreviewRun = { requestId: string; generation: number; script: boolean; stopping: boolean };

// Studio owns this state so an accepted request outlives the preview pane.
export function usePreviewAction(bridge: BridgeConnection) {
  const [result, setResult] = useState<Result>();
  const [active, setActive] = useState<PreviewRun>();
  const [cancelError, setCancelError] = useState<string>();
  const submitted = useRef<PreviewRun>(undefined);

  const remember = (execution?: PreviewRun) => {
    submitted.current = execution;
    setActive(execution);
  };

  const run = async (id: string, revision: number) => {
    if (submitted.current || bridge.status !== 'online' || bridge.record?.revision !== revision) return;
    const execution: PreviewRun = {
      requestId: crypto.randomUUID(), generation: bridge.generation,
      script: bridge.actions.some(action => action.id === id && action.kind === 'script'), stopping: false,
    };
    remember(execution);
    setCancelError(undefined);
    setResult({ message: tr("Выполняется…") });
    try {
      const response = await bridge.request('action.preview', { id, revision }, { requestId: execution.requestId });
      const { message, script } = response.payload as { message: string; script?: ScriptReport };
      setResult({ message, script, failed: response.type === 'action.failed', generation: bridge.generation });
    } catch (error) {
      setResult({ message: (error as Error).message, failed: true });
    } finally {
      remember();
      setCancelError(undefined);
    }
  };

  const cancel = async () => {
    const execution = submitted.current;
    if (!execution?.script || execution.stopping || bridge.status !== 'online' || execution.generation !== bridge.generation) return;
    const stopping = { ...execution, stopping: true };
    remember(stopping);
    setCancelError(undefined);
    try {
      const payload: ActionCancelRequest = { requestId: execution.requestId };
      await bridge.request('script.cancel', payload);
    } catch (error) {
      if (submitted.current === stopping) {
        remember(execution);
        setCancelError(error instanceof Error ? error.message : tr("Не удалось остановить сценарий"));
      }
    }
  };
  const canStop = !!active?.script && bridge.status === 'online' && active.generation === bridge.generation;
  return { running: !!active, result, run, cancel, canStop, stopping: active?.stopping, cancelError };
}

export function StudioPreview({ profile, initialPage, revision, minute, bridge, execution, onAssign, onExit }: {
  profile: Profile;
  initialPage: string;
  revision?: number;
  minute: string;
  bridge: BridgeConnection;
  execution: ReturnType<typeof usePreviewAction>;
  onAssign?(pageId: string, widgetId: string): void;
  onExit(): void;
}) {
  const [approval, setApproval] = useState<Approval>();
  const [unavailable, setUnavailable] = useState(false);
  const { result, running } = execution;
  const online = bridge.status === 'online';
  const report = online && result?.generation === bridge.generation ? result.script : undefined;
  useEffect(() => {
    setApproval(undefined);
    setUnavailable(false);
  }, [revision, bridge.generation, online]);
  const canLaunch = revision !== undefined && online;
  const currentApproval = approval?.revision === revision && approval?.generation === bridge.generation && online
    ? approval : undefined;

  const prepare = (id: string) => {
    if (!canLaunch || running || currentApproval) return;
    const action = bridge.actions.find(action => action.id === id);
    if (!action) {
      setUnavailable(true);
      return;
    }
    setUnavailable(false);
    setApproval({ id, label: action.label, revision, generation: bridge.generation });
  };

  const controls = useDeviceControls(profile, prepare, initialPage);
  const page = profile.pages[controls.position];
  const size = viewport(profile.orientation);
  const sample = bridge.sample;
  const telemetry = sample?.data;
  const telemetryStale = !!sample && (!online || sample.stale);
  const frame = makeFrame(size, page, profile.assets, (controls.position + 1) + ' / ' + profile.pages.length, {
    version: profile.version,
    telemetry, status: tr("Предпросмотр"), minute, online, actionsEnabled: canLaunch, asleep: controls.sleeping,
  });

  const confirm = () => {
    if (!currentApproval || running) return;
    setApproval(undefined);
    void execution.run(currentApproval.id, currentApproval.revision);
  };

  return (
    <>
      <div className="publish-bar">
        <span className="file-label">{tr("Предпросмотр")}</span>
        <span className="revision">{revision === undefined ? tr("Черновик") : tr("Ревизия ") + revision}</span>
        <button className="quiet publish" type="button" autoFocus onClick={onExit}>{tr("Вернуться к редактору")}</button>
      </div>
      <div className="simulator-layout studio-preview">
        <div className="stage simulator-stage">
          <div className="stage-header">
            <span>{profile.title || tr("Профиль без названия")}</span>
            <span className="frame-spec">{size.width} × {size.height}</span>
          </div>
          <div className={'device-frame ' + profile.orientation}>
            <EInkScreen frame={frame} page={page} asleep={controls.sleeping}
              blocked={!canLaunch || running || !!currentApproval} refreshMs={profile.refreshMs}
              onAssign={onAssign && !running && !currentApproval ? widget => onAssign(page.id, widget.id) : undefined}
              onWidget={controls.press} onSwipe={controls.navigate} />
          </div>
          <DeviceKeys sleeping={controls.sleeping} onGesture={controls.gesture}
            onPower={() => { setApproval(undefined); controls.togglePower(); }} />
        </div>
        <aside className="sim-controls">
          <section className="panel">
            <h2>{tr("Телеметрия")}</h2>
            {telemetryStale && <p className="warning" role="status">{tr("Телеметрия устарела")}</p>}
            <TelemetryReadings telemetry={telemetry} timestamp={sample?.at} showTimestamp />
          </section>
          <section className="panel">
            <h2>{tr("Действия")}</h2>
            {onAssign && page.widgets.some(w => w.target?.startsWith('unassigned.')) &&
              <p>{tr("Нажмите свободную плитку, чтобы назначить ей приложение Windows.")}</p>}
            {revision === undefined
              ? <p>{tr("Опубликуйте профиль, чтобы запускать действия из предпросмотра.")}</p>
              : !online
                ? <p>{tr("Для запуска действий подключите Bridge.")}</p>
                : !currentApproval && !result && <p>{tr("Выберите действие на экране или назначенной кнопкой.")}</p>}
            {currentApproval && (
              <div className="preview-approval" role="group" aria-label={tr("Подтверждение запуска")}>
                <p>{tr("Запустить «")}{currentApproval.label}»?</p>
                <div className="profile-tools">
                  <button className="quiet" type="button" onClick={() => setApproval(undefined)}>{tr("Отмена")}</button>
                  <button className="primary" type="button" onClick={confirm}>{tr("Запустить")}</button>
                </div>
              </div>
            )}
            {unavailable && <p className="error" role="alert">{tr("Действие отсутствует в локальном каталоге Bridge.")}</p>}
            {result && !currentApproval && !unavailable && (
              <>
                <p className={result.failed ? 'error' : undefined} role={result.failed ? 'alert' : 'status'}>{result.message}</p>
                {report && <details className="script-output" open aria-label={tr("Вывод сценария")}>
                  <summary>{tr("Вывод сценария")}</summary>
                  {report.exitCode !== undefined && <p>{tr("Код завершения")} {report.exitCode}</p>}
                  {report.truncated && <p className="warning">{tr("Показана часть вывода")}</p>}
                  <h3>stdout</h3>
                  <pre tabIndex={0}>{report.stdout || tr("Пусто")}</pre>
                  <h3>stderr</h3>
                  <pre tabIndex={0}>{report.stderr || tr("Пусто")}</pre>
                </details>}
              </>
            )}
            {execution.canStop && (
              <>
                <button className="quiet" type="button" disabled={execution.stopping} onClick={() => void execution.cancel()}>
                  {execution.stopping ? tr("Останавливается…") : tr("Остановить сценарий")}
                </button>
                {execution.cancelError && <p className="error" role="alert">{execution.cancelError}</p>}
              </>
            )}
          </section>
        </aside>
      </div>
    </>
  );
}
