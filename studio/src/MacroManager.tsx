import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import type { MacroCancel, MacroCatalog, MacroProgress, MacroRun, MacroStep, StudioMacro } from '../../protocol/types';
import { BridgeError, type BridgeConnection } from './connection';

type Notice = { text: string; error?: boolean };
type Run = { id: string; cancelling: boolean };

export function MacroManager({ bridge }: { bridge: BridgeConnection }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const [catalog, setCatalog] = useState<MacroCatalog>();
  const [draft, setDraft] = useState<StudioMacro>();
  const [notice, setNotice] = useState<Notice>();
  const [busy, setBusy] = useState(false);
  const [reload, setReload] = useState(0);
  const [conflict, setConflict] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [run, setRun] = useState<Run>();
  const [progress, setProgress] = useState<MacroProgress>();
  const online = bridge.status === 'online';
  const request = bridge.request;
  const saved = catalog?.macros.find(macro => macro.id === draft?.id);
  const dirty = draft !== saved;
  const locked = busy || !online || !!run;
  const leaves = bridge.actions.filter(action => action.kind !== 'macro' && action.kind !== 'shortcut');

  useEffect(() => {
    if (!open || !online || catalog) return;
    let live = true;
    void request('macro.list', {}).then(message => {
      if (live) {
        setCatalog(message.payload as MacroCatalog);
        setNotice(undefined);
      }
    }).catch(error => {
      if (live) setNotice({ text: error.message, error: true });
    });
    return () => { live = false; };
  }, [open, online, catalog, reload, request]);

  function choose(macro?: StudioMacro) {
    setDraft(macro);
    setConfirmDelete(false);
    setNotice(undefined);
    setProgress(undefined);
  }

  function startDraft() {
    choose({ id: 'macro.' + crypto.randomUUID(), label: '', onError: 'stop', steps: [] });
  }

  function updateSteps(steps: MacroStep[]) {
    if (draft) setDraft({ ...draft, steps });
  }

  function moveStep(index: number, direction: -1 | 1) {
    if (!draft) return;
    const steps = draft.steps.slice();
    const other = index + direction;
    [steps[index], steps[other]] = [steps[other], steps[index]];
    updateSteps(steps);
  }

  function report(error: unknown) {
    setNotice({ text: error instanceof Error ? error.message : tr("Bridge не подтвердил запрос"), error: true });
    if (error instanceof BridgeError && error.code === 'conflict') setConflict(true);
  }

  async function save(remove = false) {
    if (!catalog || !draft || locked || conflict) return;
    setBusy(true);
    setNotice(undefined);
    setProgress(undefined);
    let macros = catalog.macros;
    if (remove) macros = macros.filter(macro => macro.id !== draft.id);
    else if (saved) macros = macros.map(macro => macro.id === draft.id ? draft : macro);
    else macros = [...macros, draft];
    try {
      const response = await request('macro.save', { revision: catalog.revision, macros });
      const updated = response.payload as MacroCatalog;
      choose(updated.macros.find(macro => macro.id === draft.id));
      setCatalog(updated);
      setNotice({ text: remove ? tr("Макрос удалён") : tr("Макрос сохранён") });
    } catch (error) {
      report(error);
    } finally {
      setBusy(false);
    }
  }

  async function runMacro() {
    if (!catalog || !saved || locked || dirty || conflict) return;
    const id = crypto.randomUUID();
    const initial = { processed: 0, total: saved.steps.length, failed: 0 };
    setNotice(undefined);
    setProgress(initial);
    setRun({ id, cancelling: false });
    try {
      const response = await request('macro.run', { id: saved.id, revision: catalog.revision } satisfies MacroRun, {
        requestId: id,
        onProgress: setProgress,
      });
      setNotice({
        text: (response.payload as { message: string }).message,
        error: response.type === 'action.failed',
      });
    } catch (error) {
      report(error);
    } finally {
      setRun(undefined);
    }
  }

  async function cancelRun() {
    if (!run || run.cancelling || !online) return;
    const id = run.id;
    setRun({ ...run, cancelling: true });
    try {
      await request('macro.cancel', { requestId: id } satisfies MacroCancel);
    } catch (error) {
      if (error instanceof BridgeError && error.code === 'action_finished') return;
      setRun(previous => previous?.id === id ? { ...previous, cancelling: false } : previous);
      report(error);
    }
  }

  return <>
    <button type="button" className="quiet" onClick={() => {
      dialog.current?.showModal();
      setOpen(true);
    }}>{tr("Макросы")}</button>
    <dialog className="panel device-dialog macro-dialog" ref={dialog} aria-labelledby="macro-dialog-title"
      onClose={() => setOpen(false)}>
      <div className="panel-heading">
        <h2 id="macro-dialog-title">{tr("Макросы")}</h2>
        <button type="button" className="icon-button" aria-label={tr("Закрыть")} onClick={() => dialog.current?.close()}>×</button>
      </div>
      {!online && <p className="secondary" role="status">{tr("Bridge недоступен")}</p>}
      {online && !catalog && !notice && <p className="secondary" role="status">{tr("Загружаем макросы…")}</p>}
      {catalog && <>
        <div className="macro-picker">
          <label>{tr("Сохранённые макросы")}
            <select value={saved?.id ?? ''} disabled={locked || dirty || conflict} onChange={event =>
              choose(catalog.macros.find(macro => macro.id === event.target.value))}>
              <option value="">{tr("Выберите макрос")}</option>
              {catalog.macros.map(macro => <option key={macro.id} value={macro.id}>{macro.label}</option>)}
            </select>
          </label>
          <button type="button" className="quiet" onClick={startDraft}
            disabled={locked || dirty || conflict || catalog.macros.length >= 24}>{tr("Новый макрос")}</button>
        </div>
        {draft && <form className="macro-form" onSubmit={event => { event.preventDefault(); void save(); }}>
          <fieldset className="macro-form" disabled={locked || conflict}>
            <div className="macro-fields">
              <label>{tr("Название макроса")}
                <input required maxLength={80} value={draft.label}
                  onChange={event => setDraft({ ...draft, label: event.target.value })} />
              </label>
              <label>{tr("При ошибке")}
                <select value={draft.onError}
                  onChange={event => setDraft({ ...draft, onError: event.target.value as StudioMacro['onError'] })}>
                  <option value="stop">{tr("Остановить")}</option>
                  <option value="continue">{tr("Продолжить")}</option>
                </select>
              </label>
            </div>
            <ol className="macro-steps" aria-label={tr("Последовательность")}>
              {draft.steps.map((step, index) => <li className="macro-step" key={index}>
                {'action' in step ? <label>{tr("Действие шага")} {index + 1}
                  <select value={step.action} onChange={event =>
                    updateSteps(draft.steps.map((item, i) => i === index ? { action: event.target.value } : item))}>
                    {!leaves.some(leaf => leaf.id === step.action) && <option value={step.action}>{tr("Недоступно ·")} {step.action}</option>}
                    {leaves.map(leaf => <option key={leaf.id} value={leaf.id}>{leaf.label}</option>)}
                  </select>
                </label> : <label>{tr("Задержка шага")} {index + 1}{tr(", мс")}
                  <input type="number" required min={1} max={5000} value={step.delayMs || ''}
                    onChange={event => updateSteps(draft.steps.map((item, i) =>
                      i === index ? { delayMs: Number(event.target.value) } : item))} />
                </label>}
                <div className="macro-step-controls">
                  <button type="button" className="icon-button" aria-label={`${tr("Переместить шаг ")}${index + 1}${tr(" вверх")}`}
                    disabled={index === 0} onClick={() => moveStep(index, -1)}>↑</button>
                  <button type="button" className="icon-button" aria-label={`${tr("Переместить шаг ")}${index + 1}${tr(" вниз")}`}
                    disabled={index + 1 === draft.steps.length} onClick={() => moveStep(index, 1)}>↓</button>
                  <button type="button" className="icon-button" aria-label={`${tr("Удалить шаг ")}${index + 1}`}
                    onClick={() => updateSteps(draft.steps.filter((_, i) => i !== index))}>×</button>
                </div>
              </li>)}
            </ol>
            <div className="device-actions">
              <button className="quiet" type="button" disabled={leaves.length === 0 || draft.steps.length >= 8}
                onClick={() => updateSteps([...draft.steps, { action: leaves[0].id }])}>{tr("Добавить действие")}</button>
              <button className="quiet" type="button" disabled={draft.steps.length >= 8}
                onClick={() => updateSteps([...draft.steps, { delayMs: 1000 }])}>{tr("Добавить задержку")}</button>
            </div>
            <div className="macro-footer device-actions">
              <button type="submit" className="primary" disabled={!dirty || !draft.label.trim() || !draft.steps.length}>{tr("Сохранить")}</button>
              {dirty && <button type="button" className="quiet" onClick={() => choose(saved)}>{tr("Сбросить правки")}</button>}
              {saved && !dirty && <>
                <button type="button" className="quiet" onClick={() => void runMacro()}>{tr("Тестовый запуск")}</button>
                <button type="button" className="quiet" onClick={() => setConfirmDelete(true)}>{tr("Удалить макрос")}</button>
              </>}
            </div>
            {confirmDelete && <div className="macro-delete">
              <p>{tr("Кнопки, которым назначен этот макрос, перестанут его запускать.")}</p>
              <div className="device-actions">
                <button type="button" className="quiet" onClick={() => setConfirmDelete(false)}>{tr("Отмена")}</button>
                <button type="button" className="primary" onClick={() => void save(true)}>{tr("Подтвердить удаление")}</button>
              </div>
            </div>}
          </fieldset>
        </form>}
        {progress && <div className="macro-progress">
          <progress value={progress.processed} max={progress.total} aria-label={tr("Шаги макроса")} />
          <span>{progress.processed} {tr("из")} {progress.total}{progress.failed > 0 && `${tr(" · ошибок ")}${progress.failed}`}</span>
          {run && <button className="quiet" type="button" onClick={() => void cancelRun()} disabled={!online || run.cancelling}>
            {run.cancelling ? tr("Останавливаем…") : tr("Остановить макрос")}
          </button>}
        </div>}
      </>}
      {notice && <p className={notice.error ? 'error' : 'success'} role={notice.error ? 'alert' : 'status'}>{notice.text}</p>}
      {conflict && <button type="button" className="quiet" onClick={() => {
        choose();
        setCatalog(undefined);
        setConflict(false);
      }}>{tr("Загрузить каталог")}</button>}
      {!catalog && online && notice?.error && <button className="quiet" type="button" onClick={() => {
        setNotice(undefined);
        setReload(value => value + 1);
      }}>{tr("Повторить загрузку")}</button>}
    </dialog>
  </>;
}
