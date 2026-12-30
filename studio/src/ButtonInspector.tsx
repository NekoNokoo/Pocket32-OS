import { tr } from './language';
import { useState } from 'react';
import type { ActionSummary, Binding, ButtonEvent, Profile } from '../../protocol/types';

const keys = { left: tr("Левая"), right: tr("Правая"), home: 'Home' };
const gestures = { short: tr("короткое"), long: tr("длительное"), double: tr("двойное") };

export function ButtonInspector({ profile, actions = [], onChange }: {
  profile: Profile;
  actions?: readonly ActionSummary[];
  onChange(buttons: Profile['buttons']): void;
}) {
  const [control, setControl] = useState<ButtonEvent>('right.short');
  const binding = profile.buttons?.[control];
  const assignedAction = binding?.kind === 'action' ? binding.target : undefined;
  const value = binding?.kind === 'action' || binding?.kind === 'page'
    ? binding.kind + ':' + binding.target : (binding?.kind ?? '');
  const change = (next: string) => {
    const buttons = { ...profile.buttons };
    if (next === '') {
      delete buttons[control];
    } else if (next.startsWith('action:')) {
      buttons[control] = { kind: 'action', target: next.slice(7) };
    } else if (next.startsWith('page:')) {
      buttons[control] = { kind: 'page', target: next.slice(5) };
    } else {
      buttons[control] = { kind: next as Binding['kind'] };
    }
    onChange(buttons);
  };
  return (
    <section className="panel">
      <h2>{tr("Кнопки X4 Pro")}</h2>
      <label>{tr("Нажатие")}
        <select value={control} onChange={event => setControl(event.target.value as ButtonEvent)}>
          {Object.entries(keys).flatMap(([key, name]) => Object.entries(gestures).map(([kind, title]) => (
            <option key={key + '.' + kind} value={key + '.' + kind}>{name} · {title}</option>
          )))}
        </select>
      </label>
      <label>{tr("Назначение")}
        <select value={value} onChange={event => change(event.target.value)}>
          <option value="">{tr("Без назначения")}</option>
          <option value="home">{tr("Первая страница")}</option>
          <option value="previous">{tr("Предыдущая страница")}</option>
          <option value="next">{tr("Следующая страница")}</option>
          {assignedAction && !actions.some(action => action.id === assignedAction) && (
            <option value={'action:' + assignedAction}>{tr("Недоступно ·")} {assignedAction}</option>
          )}
          {actions.map(action => <option key={action.id} value={'action:' + action.id}>{action.label}</option>)}
          {profile.pages.map(page => <option key={page.id} value={'page:' + page.id}>{page.title}</option>)}
        </select>
      </label>
    </section>
  );
}
