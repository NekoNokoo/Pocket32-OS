import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import type { ApplicationPreview, ApplicationSave, MonoAsset, Profile, Widget } from '../../protocol/types';
import { makeFrame, paintFrame } from '../../simulator/render';
import { addAppTile } from './applicationTile';
import { importMonoImage } from './monoImport';

interface Props {
  profile: Profile;
  app: ApplicationPreview;
  adding: boolean;
  slot?: Widget;
  busy: boolean;
  onSave: (settings: ApplicationSave) => void;
  onPick: () => void;
  onCancel: () => void;
}

function TilePreview({ profile, label, icon, slot }: { profile: Profile; slot?: Widget; label: string; icon?: MonoAsset }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [omitted, setOmitted] = useState(false);
  useEffect(() => {
    const node = canvas.current;
    const context = node?.getContext('2d');
    if (!node || !context) return;
    const page = { id: 'preview', title: '', widgets: slot ? [slot] : [] };
    const tile = addAppTile({ ...profile, pages: [page] }, page.id, { id: 'preview', label }, icon, slot?.id);
    setOmitted(!!icon && !tile.widget.icon);
    node.width = tile.widget.w;
    node.height = tile.widget.h;
    const widget = { ...tile.widget, x: 0, y: 0 };
    const frame = makeFrame(node, { ...page, widgets: [widget] }, tile.profile.assets, '',
      { version: profile.version, online: true, status: '', minute: '' });
    // The preview contains only the tile, without the simulator's system bars.
    paintFrame(context, { ...frame, items: frame.items.filter(item => item.id === 'widget:' + widget.id) }, widget);
  }, [profile, label, icon, slot]);

  return <>
    <canvas ref={canvas} aria-label={tr("Предпросмотр плитки «") + label + '»'} />
    {omitted && <p className="warning">{tr("В профиле нет места для значка. Плитка будет только с названием.")}</p>}
  </>;
}

export function ApplicationEditor({ profile, app, adding, slot, busy, onSave, onPick, onCancel }: Props) {
  const file = useRef<HTMLInputElement>(null);
  const [strict, setStrict] = useState(!!app.strict);
  const [name, setName] = useState(app.label);
  const [icon, setIcon] = useState(app.icon);
  const [imageError, setImageError] = useState('');
  const [loading, setLoading] = useState(false);
  const [args, setArgs] = useState(app.args);
  const [workingDir, setWorkingDir] = useState(app.workingDir ?? '');
  const label = name.trim();
  const invalidArgs = args.length > 16 || args.some(arg => Array.from(arg).length > 256);
  const disabled = busy || loading;
  const original = app.originalIcon ?? (!app.saved ? app.icon : undefined);

  async function replaceIcon(image: File) {
    setImageError('');
    setLoading(true);
    try {
      setIcon(await importMonoImage(image, { width: 128, height: 128 }));
    } catch (error) {
      setImageError((error as Error).message);
    } finally {
      setLoading(false);
    }
  }

  return <div className="device-panel app-editor">
    {app.changed && <p className="warning">{tr("Файл изменился или недоступен. Проверьте путь и параметры перед повторным разрешением. Если файл перемещён, выберите его заново.")}</p>}
    {adding && app.saved && <p>{tr("Приложение уже есть в каталоге. При сохранении обновится существующая запись.")}</p>}
    <div><strong>{tr("Программа")}</strong> <bdi>{app.path}</bdi></div>
    {app.shortcut && <div><strong>{tr("Ярлык")}</strong> <bdi>{app.shortcut}</bdi></div>}
    <div className="inventory-search">
      <label>{tr("Название приложения")}<input autoFocus disabled={disabled} value={name}
        onChange={event => setName(Array.from(event.target.value).slice(0, 60).join(''))} /></label>
      <TilePreview profile={profile} slot={slot} label={label} icon={icon} />
    </div>
    <div className="device-actions">
      <input hidden ref={file} type="file" accept="image/png,image/jpeg" aria-label={tr("Изображение значка")}
        disabled={disabled} onChange={event => {
          const image = event.target.files?.[0];
          event.target.value = '';
          if (image) void replaceIcon(image);
        }} />
      <button className="quiet" type="button" disabled={disabled} onClick={() => file.current?.click()}>{tr("Своя картинка")}</button>
      {original && icon !== original && <button className="quiet" type="button" disabled={disabled}
        onClick={() => { setIcon(original); setImageError(''); }}>{tr("Значок программы")}</button>}
      {icon && <button className="quiet" type="button" disabled={disabled}
        onClick={() => { setIcon(undefined); setImageError(''); }}>{tr("Без значка")}</button>}
    </div>
    {imageError && <p role="alert" className="warning">{imageError}</p>}
    {app.signed ? <label className="app-trust">
      <input type="checkbox" checked={!strict} disabled={disabled}
        onChange={event => setStrict(!event.target.checked)} />
      {tr("Принимать обновления с тем же ключом издателя")}
    </label> : <p className="muted">{tr("Подпись Windows не подтверждена. После изменения EXE потребуется повторное разрешение.")}</p>}
    <details open={!!app.args.length || !!app.changed || !!app.shortcut}>
      <summary>{tr("Параметры запуска")}</summary>
      <div className="device-panel">
        <label>{tr("Аргументы запуска")}<textarea disabled={disabled} rows={3} value={args.join('\n')}
          placeholder={tr("Один аргумент в строке")} onChange={event => setArgs(event.target.value ? event.target.value.split('\n') : [])} /></label>
        <p className={invalidArgs ? 'warning' : 'muted'}>{tr("Аргументов")} {args.length} {tr("из 16, до 256 символов каждый. Пустая строка означает пустой аргумент. Кавычки для путей не нужны.")}</p>
        <label>{tr("Рабочая папка")}<input disabled={disabled} value={workingDir} maxLength={259}
          onChange={event => setWorkingDir(event.target.value)} /></label>
        <button className="quiet" type="button" disabled={disabled} onClick={onPick}>{tr("Выбрать другой файл")}</button>
      </div>
    </details>
    <p>{slot ? tr("После назначения опубликуйте профиль.") : adding ? tr("Разрешите запуск с ридера и опубликуйте профиль, чтобы добавить плитку.") :
      tr("Разрешение действует для всех назначений программы. Подписи и значки уже размещённых плиток сохранятся.")}</p>
    <div className="device-actions">
      <button className="primary" type="button" disabled={disabled || !label || invalidArgs}
        onClick={() => onSave({ token: app.token, label, args, workingDir, icon, strict: strict || undefined })}>
        {slot ? tr("Разрешить и назначить") : adding ? tr("Разрешить и добавить") : tr("Разрешить и сохранить")}
      </button>
      <button className="quiet" type="button" disabled={disabled} onClick={onCancel}>{tr("Отмена")}</button>
    </div>
  </div>;
}
