import { useRef } from 'react';
import { tr } from './language';

export function WorkspaceHelp({ windows, openGallery, openDevices }: {
  windows: boolean; openGallery: () => void; openDevices: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  function open(next: () => void) {
    ref.current?.close();
    next();
  }
  return <>
    <button className="quiet" type="button" onClick={() => ref.current?.showModal()}>{tr("Как начать")}</button>
    <dialog className="panel device-dialog start-guide" ref={ref} aria-labelledby="guide-title">
      <div className="panel-heading">
        <h2 id="guide-title">{tr("Первая панель")}</h2>
        <button type="button" className="icon-button" aria-label={tr("Закрыть")} onClick={() => ref.current?.close()}>×</button>
      </div>
      <ol>
        <li><strong>{tr("Выберите макет")}</strong>
          <p>{tr("В галерее нажмите «Создать профиль». Текущая панель останется в библиотеке.")}</p>
          <button type="button" className="primary" onClick={() => open(openGallery)}>{tr("Выбрать шаблон")}</button>
        </li>
        <li><strong>{tr("Настройте страницу")}</strong>
          <p>{tr("Перетаскивайте виджеты на экране. Нажмите на виджет, чтобы изменить его свойства справа.")}</p>
          <p>{windows ? tr("В разделе «Свободные плитки» выберите название и назначьте приложение или ярлык Windows.") :
            tr("В Mock Mode используются тестовые данные. Назначать приложения можно в Windows.")}</p>
        </li>
        <li><strong>{tr("Проверьте и опубликуйте")}</strong>
          <p>{tr("Откройте «Предпросмотр», затем вернитесь и нажмите «Отправить на ридер». Bridge сохранит профиль и передаст его подключённому ридеру.")}</p>
          {windows && <button className="quiet" type="button" onClick={() => open(openDevices)}>{tr("Проверить ридер")}</button>}
        </li>
      </ol>
    </dialog>
  </>;
}
