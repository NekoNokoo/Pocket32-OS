import { tr } from './language';
import type { Page, Widget } from '../../protocol/types';

export function LayerPanel({ page, selected, marked, locked, onSelect, onMark, onGroup, onUngroup }: {
  page: Page;
  selected?: Widget;
  marked: ReadonlySet<string>;
  locked: boolean;
  onSelect(id: string): void;
  onMark(id: string, checked: boolean): void;
  onGroup(): void;
  onUngroup(id: string): void;
}) {
  const groups = [...new Set(page.widgets.flatMap(item => item.group ? [item.group] : []))];
  return (
    <section id="layers" className="panel widgets-list">
      <h2>{tr("Слои")}</h2>
      {page.widgets.length === 0 && <p className="secondary">{tr("Страница пуста")}</p>}
      <div className="list" role="group" aria-label={tr("Слои страницы")}>
        {[...page.widgets].reverse().map(item => {
          const label = item.label || tr("Без подписи");
          return (
            <div className="layer-entry" key={item.id}>
              <input type="checkbox" aria-label={tr("Выбрать слой ") + label}
                checked={marked.has(item.id)} disabled={locked} onChange={event => onMark(item.id, event.target.checked)} />
              <button type="button" aria-pressed={item.id === selected?.id}
                disabled={locked} onClick={() => onSelect(item.id)}>{label}</button>
              {item.group && <span className="layer-group-label">
                {groups.length < 2 ? tr("Группа") : tr("Группа ") + (groups.indexOf(item.group) + 1)}
              </span>}
            </div>
          );
        })}
      </div>
      {page.widgets.length > 1 && (
        <div className="profile-tools">
          <button className="quiet" type="button" disabled={locked || marked.size < 2} onClick={onGroup}>{tr("Сгруппировать")}</button>
          {selected?.group && <button className="quiet" type="button" disabled={locked}
            onClick={() => onUngroup(selected.id)}>{tr("Разгруппировать")}</button>}
        </div>
      )}
    </section>
  );
}
