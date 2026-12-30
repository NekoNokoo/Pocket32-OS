import { tr } from './language';
import { Fragment } from 'react';
import { viewport, type Page, type Profile, type Widget, type WidgetKind } from '../../protocol/types';
import { mediaCommands, mediaButton } from './monitoringPresets';
import { widgetNames } from './profileEdit';

const groups: [string, WidgetKind[]][] = [
  [tr("Показатели"), ['metric', 'progress', 'gauge', 'history']],
  [tr("Управление"), ['action', 'page']],
  [tr("Оформление"), ['clock', 'text', 'image', 'separator', 'status']],
  [tr("Мультимедиа"), ['media']],
];
const outlines: Record<WidgetKind, string> = {
  metric: 'M3 17V9h4v8zm7 0V4h4v13zm7 0v-6h4v6z',
  progress: 'M3 12h10M3 10h10v4H3zM17 12h.2M21 12h.2',
  gauge: 'M12 3a9 9 0 1 0 9 9M12 3a9 9 0 0 1 9 9M12 12l4-4',
  history: 'M2 17l6-9 5 5 8-10M2 21h20',
  action: 'M5 4l14 7-6 2-2 6zM14 14l6 6',
  page: 'M3 12h18m-7-7 7 7-7 7',
  clock: 'M12 3a9 9 0 1 1-.01 0M12 7v5l4 2',
  text: 'M4 7V4h16v3M12 4v16M8 20h8',
  image: 'M3 4h18v16H3zM3 16l5-5 4 4 4-6 5 7M8 8h.2',
  separator: 'M3 12h18',
  status: 'M3 9q9-9 18 0M6 13q6-6 12 0M9 17q3-3 6 0M12 20h.1',
  media: 'M5 4v16l12-8zM20 5v14',
};

export function WidgetLibrary({ full, action, image, onAdd }: {
  full: boolean; action?: string; image?: string; onAdd(kind: WidgetKind, initial?: Partial<Widget>): void;
}) {
  return <>
    <div className="library">
      {groups.map(([name, kinds]) => <Fragment key={name}>
        <strong>{name}</strong>
        {kinds.map(kind => {
          const reason = kind === 'action' && !action ? tr("В Bridge нет доступных действий")
            : kind === 'image' && !image ? tr("Импортируйте изображение") : undefined;
          return <button type="button" key={kind} data-kind={kind} onClick={() => onAdd(kind)}
            title={reason} disabled={full || !!reason}>
            <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor"
              strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" aria-hidden="true"><path d={outlines[kind]} /></svg>
            <span>{widgetNames[kind]}</span>
          </button>;
        })}
      </Fragment>)}
    </div>
    <details>
      <summary>{tr("Медиакнопки Windows")}</summary>
      <div className="library">
        {mediaCommands.map(command => <button key={command[0]} type="button" disabled={full}
          onClick={() => onAdd('action', mediaButton(command))}>{command[1]}</button>)}
      </div>
    </details>
  </>;
}

export function PageStyle({ page, profile, onChange }: {
  page: Page; profile: Profile; onChange(patch: Partial<Page>): void;
}) {
  const indicators = page.indicators ?? 30;
  const top = page.island === 'full' ? 44 : page.island === 'compact' ? 32 : 0;
  const bottom = viewport(profile.orientation).height - (page.dots ? 32 : 0);
  return <>
    <label>{tr("Стиль страницы")}
      <select value={page.theme ?? 'outline'} onChange={event => onChange({ theme: event.target.value as Page['theme'] })}>
        <option value="outline">{tr("Контур")}</option><option value="plain">{tr("Без рамок")}</option><option value="black">{tr("Инверсия")}</option>
      </select>
    </label>
    <label>{tr("Островок")}
      <select value={page.island ?? 'hidden'} onChange={event => onChange({ island: event.target.value as Page['island'] })}>
        <option value="hidden">{tr("Скрыт")}</option><option value="full">{tr("Обычный")}</option><option value="compact">{tr("Компактный")}</option>
      </select>
    </label>
    {top > 0 && <details className="style-controls"><summary>{tr("Индикаторы")}</summary>
      <div className="style-fields">
        {['Wi-Fi', tr("Подключение к ПК"), tr("Заряд в процентах"), tr("Аккумулятор"), tr("Зарядка")].map((name, i) =>
          <label className="option" key={i}><input type="checkbox" checked={!!(indicators & (1 << i))}
            onChange={() => onChange({ indicators: indicators ^ (1 << i) })} />{name}</label>)}
      </div>
    </details>}
    <label className="option"><input type="checkbox" checked={page.dots ?? false}
      onChange={event => onChange({ dots: event.target.checked })} />{tr("Индикатор страниц")}</label>
    {page.widgets.some(w => w.y < top || w.y + w.h > bottom) &&
      <p className="warning">{tr("Виджеты занимают системную область. Оставьте сверху")} {top} {tr("px и снизу")} {page.dots ? 32 : 0} px.</p>}
  </>;
}
