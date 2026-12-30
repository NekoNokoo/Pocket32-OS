import { tr } from './language';
import { type Ref, useEffect, useMemo, useRef, useState } from 'react';
import { viewport, type Orientation, type Page, type Profile, type Telemetry } from '../../protocol/types';
import { makeFrame, paintFrame } from '../../simulator/render';
import { defaultDeck, dictelloKeys, dictelloNames, dictelloProfile, monitoringPage, monitoringPresets, type MonitoringPreset } from './monitoringPresets';

function Thumbnail({ profile, minute, telemetry }: { profile: Profile; minute: string; telemetry?: Telemetry }) {
  const ref = useRef<HTMLCanvasElement>(null);
  const [index, setIndex] = useState(0);
  const size = viewport(profile.orientation);
  useEffect(() => {
    let cancelled = false;
    const context = ref.current?.getContext('2d');
    if (!context) return;
    void document.fonts.ready.then(() => {
      if (cancelled) return;
      const frame = makeFrame(viewport(profile.orientation), profile.pages[index], profile.assets,
        (index + 1) + ' / ' + profile.pages.length, {
          version: profile.version, minute, telemetry, online: !!telemetry, status: tr("Галерея"), actionsEnabled: true,
        });
      paintFrame(context, frame, { x: 0, y: 0, w: frame.width, h: frame.height });
    });
    return () => { cancelled = true; };
  }, [profile, minute, telemetry, index]);
  return <>
    <canvas ref={ref} {...size} aria-label={profile.pages[index].title} />
    {profile.pages.length > 1 && <button type="button" className="quiet"
      onClick={() => setIndex((index + 1) % profile.pages.length)}>{index + 1} / {profile.pages.length} {tr("· Далее →")}</button>}
  </>;
}

export function DictelloGallery({ trigger, current, minute, telemetry, mayCreate, onNew, onAppend }: {
  trigger: Ref<HTMLButtonElement>;
  current: Profile;
  minute: string;
  telemetry?: Telemetry;
  mayCreate: boolean;
  onNew(profile: Profile): void;
  onAppend(first: Page, ...rest: Page[]): void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [orientation, setOrientation] = useState<Orientation>(current.orientation);
  const [query, setQuery] = useState('');
  const [grid, setGrid] = useState(defaultDeck(current.orientation));
  const [snapshot, setSnapshot] = useState<{ sample?: Telemetry }>();
  const entries = useMemo(() => {
    if (!snapshot) return [];
    const templates = dictelloKeys.map(id => ({ id, name: dictelloNames[id],
      profile: dictelloProfile(id, orientation, current.refreshMs, grid) }));
    const previous = (Object.keys(monitoringPresets) as MonitoringPreset[]).map(id => ({
      id, name: tr("ПК · ") + monitoringPresets[id], profile: {
        ...dictelloProfile('home', orientation, current.refreshMs), title: tr("ПК · ") + monitoringPresets[id],
        pages: [monitoringPage(id, orientation, snapshot.sample)],
      },
    }));
    return [...templates, ...previous];
  }, [orientation, current.refreshMs, grid, snapshot]);
  const filtered = entries.filter(entry => entry.name.toLowerCase().includes(query.trim().toLowerCase()));
  function rotate(value: Orientation) {
    setOrientation(value);
    setGrid(defaultDeck(value));
  }
  return <>
    <button ref={trigger} className="quiet gallery-trigger" type="button" onClick={() => {
      setQuery('');
      rotate(current.orientation);
      setSnapshot({ sample: telemetry });
      dialog.current?.showModal();
    }}>{tr("Галерея Dictello")}</button>
    <dialog ref={dialog} className="panel device-dialog dictello-dialog" aria-label={tr("Галерея Dictello")}
      onClose={() => setSnapshot(undefined)}>
      <div className="panel-heading">
        <h2>{tr("Галерея Dictello")}</h2>
        <button type="button" className="quiet" onClick={() => dialog.current?.close()}>{tr("Закрыть")}</button>
      </div>
      <div className="deck-controls">
        <label>{tr("Формат")}
          <select value={orientation} onChange={event => rotate(event.currentTarget.value as Orientation)}>
            <option value="portrait">{tr("Портретный")}</option><option value="landscape">{tr("Альбомный")}</option>
          </select>
        </label>
        <label>{tr("Поиск шаблона")}
          <input type="search" value={query} onChange={event => setQuery(event.target.value)} />
        </label>
      </div>
      <p>{tr("«Создать профиль» сохранит старый макет. «В текущий профиль» добавит страницы в конец. Чтобы отправить изменения на ридер, нажмите «Отправить на ридер».")}</p>
      {current.orientation !== orientation && <p>{tr("Для добавления страниц выберите ориентацию текущего профиля.")}</p>}
      {!mayCreate && <p>{tr("Для нового профиля нужен свободный слот в библиотеке и сохранённый текущий профиль.")}</p>}
      <div className="dictello-gallery">
        {!filtered.length && <p role="status">{tr("Шаблоны не найдены. Измените запрос.")}</p>}
        {filtered.map(({ id, name, profile }) => <article key={id}>
          <strong>{name}{profile.pages.length > 1 && <small> · {profile.pages.length} {tr("стр.")}</small>}</strong>
          <Thumbnail profile={profile} minute={minute} telemetry={snapshot?.sample} />
          {id === 'deck' && <details className="deck-options">
            <summary>{tr("Сетка")} · {grid.rows} × {grid.columns}</summary>
            <div className="deck-controls">
              <label>{tr("Stream Deck · ряды")}
                <select value={grid.rows} onChange={event => setGrid({ ...grid, rows: Number(event.target.value) })}>
                  {Array.from({ length: orientation === 'portrait' ? 8 : 5 }, (_, i) =>
                    <option key={i} disabled={(i + 1) * grid.columns > 28}>{i + 1}</option>)}
                </select>
              </label>
              <label>{tr("Колонки")}
                <select value={grid.columns} onChange={event => setGrid({ ...grid, columns: Number(event.target.value) })}>
                  {Array.from({ length: 7 }, (_, i) => <option key={i} disabled={(i + 1) * grid.rows > 28}>{i + 1}</option>)}
                </select>
              </label>
            </div>
          </details>}
          <div className="profile-tools">
            <button type="button" className="primary" disabled={!mayCreate} onClick={() => {
              onNew(profile);
              dialog.current?.close();
            }}>{tr("Создать профиль")}</button>
            <button type="button" className="quiet"
              disabled={current.orientation !== orientation || current.pages.length + profile.pages.length > 12}
              onClick={() => {
                onAppend(profile.pages[0], ...profile.pages.slice(1));
                dialog.current?.close();
              }}>{tr("В текущий профиль")}</button>
          </div>
        </article>)}
      </div>
    </dialog>
  </>;
}
