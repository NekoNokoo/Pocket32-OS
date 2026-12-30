import { tr } from './language';
import { useRef, useState } from 'react';
import type { Orientation, Profile, ProfileCatalog } from '../../protocol/types';
import { monitoringTitle } from './monitoringPresets';

export function ProfileLibrary({ catalog, revision, profile, disabled, dirty, onNew, onMonitoring, onCopy, onImport, onChoose }: {
  catalog: ProfileCatalog | undefined;
  revision: number;
  profile: Profile;
  disabled: boolean;
  dirty: boolean;
  onNew(): void;
  onMonitoring(orientation: Orientation): void;
  onCopy(): void;
  onImport(file: File): void;
  onChoose(kind: 'profile.activate' | 'profile.delete', id: string): void;
}) {
  const importInput = useRef<HTMLInputElement>(null);
  const [choice, setChoice] = useState('');
  const [confirm, setConfirm] = useState<string>();
  const [monitoringOrientation, setMonitoringOrientation] = useState<Orientation>();
  const profiles = catalog?.profiles ?? [];
  const selected = profiles.some(entry => entry.id === choice) ? choice : (catalog?.activeId ?? '');
  const ready = !!catalog && catalog.revision === revision;
  const mayChange = ready && !dirty && !!selected && selected !== catalog?.activeId;
  const libraryFull = profiles.length >= 16;
  const mayCreate = ready && !libraryFull && !dirty;
  const showConfirm = confirm === selected && mayChange;

  return (
    <fieldset id="profiles" className="panel" disabled={disabled}>
      <h2>{tr("Профили")}</h2>
      <label>{tr("Сохранённый профиль")}
        <select value={selected} disabled={!ready || dirty} onChange={event => {
          setChoice(event.target.value);
          setConfirm(undefined);
        }}>
          {ready ? profiles.map(entry => <option key={entry.id} value={entry.id}>{entry.title}</option>)
            : <option value="">{tr("Загрузка…")}</option>}
        </select>
      </label>
      <div className="profile-tools">
        <button className="quiet" type="button" disabled={!mayChange}
          onClick={() => { setConfirm(undefined); onChoose('profile.activate', selected); }}>{tr("Активировать")}</button>
        <button className="quiet" type="button" disabled={!mayChange || showConfirm}
          onClick={() => setConfirm(selected)}>{tr("Удалить из библиотеки")}</button>
      </div>
      {showConfirm && (
        <div className="profile-tools" role="group" aria-label={tr("Подтверждение удаления профиля")}>
          <button className="quiet" type="button" onClick={() => setConfirm(undefined)}>{tr("Отмена")}</button>
          <button className="quiet" type="button" onClick={() => {
            setConfirm(undefined);
            onChoose('profile.delete', selected);
          }}>{tr("Подтвердить удаление")}</button>
        </div>
      )}
      <div className="profile-tools">
        <button className="quiet" type="button" disabled={!mayCreate} onClick={onNew}>{tr("Новый профиль")}</button>
        <button className="quiet" type="button" disabled={!ready || libraryFull} onClick={onCopy}>{tr("Копировать профиль")}</button>
        <button className="quiet" type="button" onClick={() => exportProfile(profile)}>{tr("Экспорт JSON")}</button>
        <button className="quiet" type="button" disabled={!mayCreate}
          onClick={() => importInput.current?.click()}>{tr("Импорт JSON")}</button>
        <input ref={importInput} type="file" accept=".json,application/json" aria-label={tr("Импорт JSON")} hidden
          disabled={!mayCreate} onChange={event => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (file) onImport(file);
          }} />
      </div>
      <label>{tr("Формат страниц мониторинга")}
        <select value={monitoringOrientation ?? profile.orientation} disabled={!mayCreate}
          onChange={event => setMonitoringOrientation(event.target.value as Orientation)}>
          <option value="portrait">{tr("Портретная")}</option>
          <option value="landscape">{tr("Альбомная")}</option>
        </select>
      </label>
      <button className="quiet" type="button" disabled={!mayCreate}
        onClick={() => onMonitoring(monitoringOrientation ?? profile.orientation)}>{tr("Профиль «")}{monitoringTitle}»</button>
    </fieldset>
  );
}

function exportProfile(profile: Profile) {
  const blob = new Blob([JSON.stringify(profile) + '\n'], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = profile.id + '.pocket32.json';
  anchor.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
