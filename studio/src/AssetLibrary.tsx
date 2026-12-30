import { tr } from './language';
import { useRef, useState } from 'react';
import { MAX_ASSETS, type ActionSummary, type Profile } from '../../protocol/types';
import { imageIsUsed } from './profileEdit';

export function AssetLibrary({ profile, disabled, applications, iconAvailable, onImportIcon, onImport, onRemove }: {
  profile: Profile;
  disabled: boolean;
  applications: readonly ActionSummary[];
  iconAvailable: boolean;
  onImportIcon(id: string): void;
  onImport(file: File): void;
  onRemove(id: string): void;
}) {
  const input = useRef<HTMLInputElement>(null);
  const [applicationId, setApplicationId] = useState('');
  const application = applications.find(action => action.id === applicationId) ?? applications[0];
  const assets = Object.entries(profile.assets ?? {});
  const full = assets.length >= MAX_ASSETS;
  return (
    <fieldset className="panel" disabled={disabled}>
      <h2>{tr("Изображения")}</h2>
      <div className="asset-list">
        {assets.map(([id, asset]) => (
          <div className="asset-row" key={id}>
            <div className="asset-caption">
              <span>{asset.name}</span>
              <small className="secondary">{asset.width} × {asset.height}</small>
            </div>
            <button className="icon-button" type="button" aria-label={tr("Удалить ресурс ") + asset.name}
              title={imageIsUsed(profile, id) ? tr("Ресурс используется в виджете") : tr("Удалить ресурс")}
              disabled={imageIsUsed(profile, id)} onClick={() => onRemove(id)}>×</button>
          </div>
        ))}
      </div>
      <button className="quiet" type="button" disabled={full} onClick={() => input.current?.click()}>{tr("Импорт изображения")}</button>
      <input ref={input} type="file" accept="image/png,image/jpeg,.png,.jpg,.jpeg" aria-label={tr("Импорт изображения")}
        disabled={full} hidden onChange={event => {
          const file = event.target.files?.[0];
          event.target.value = '';
          if (file) onImport(file);
        }} />
      {application && <>
        <label>{tr("Приложение для иконки")}
          <select value={application.id} disabled={full || !iconAvailable}
            onChange={event => setApplicationId(event.target.value)}>
            {applications.map(action => <option value={action.id} key={action.id}>{action.label}</option>)}
          </select>
        </label>
        <button className="quiet" type="button" disabled={full || !iconAvailable}
          onClick={() => onImportIcon(application.id)}>{tr("Импорт иконки")}</button>
      </>}
    </fieldset>
  );
}
