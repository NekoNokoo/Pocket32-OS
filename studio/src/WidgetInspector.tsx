import { tr } from './language';
import './widget-inspector.css';
import { symbol } from '../../simulator/symbols';
import { paintBitmap } from '../../simulator/monoBitmap';
import type { usePreviewAction } from './StudioPreview';
import { useState, useId } from 'react';
import { logicalCPU, MAX_WIDGET_FONT_SIZE, MIN_WIDGET_FONT_SIZE, viewport, type ActionSummary, type MetricKey, type Profile, type Telemetry, type Widget, type WidgetStyle } from '../../protocol/types';
import { alignWidget, clamp, widgetNames } from './profileEdit';

const dimensions = [
  ['x', 'X'], ['y', 'Y'], ['w', tr("Ширина")], ['h', tr("Высота")],
] as const;

const alignments = [
  { axis: 'x', label: tr("По горизонтали"), options: [
    ['start', tr("Слева"), tr("Слева, к левому краю")], ['center', tr("Центр"), tr("Центр по горизонтали")], ['end', tr("Справа"), tr("Справа, к правому краю")],
  ] },
  { axis: 'y', label: tr("По вертикали"), options: [
    ['start', tr("Сверху"), tr("Сверху, к верхнему краю")], ['center', tr("Центр"), tr("Центр по вертикали")], ['end', tr("Снизу"), tr("Снизу, к нижнему краю")],
  ] },
] as const;

function NumericField({ value, min, max, placeholder, onCommit, onClear }: {
  value?: number;
  min: number;
  max: number;
  placeholder?: string;
  onCommit(value: number): void;
  onClear?(): void;
}) {
  const [draft, setDraft] = useState<string>();
  return <input className="numeric" type="number" min={min} max={max} value={draft ?? value ?? ''} placeholder={placeholder}
    onChange={event => setDraft(event.currentTarget.value)}
    onKeyDown={event => {
      if (event.key === 'Enter') event.currentTarget.blur();
      if (event.key === 'Escape') setDraft(undefined);
    }}
    onBlur={event => {
      if (draft === undefined) return;
      setDraft(undefined);
      const { valueAsNumber, validity } = event.currentTarget;
      if (Number.isFinite(valueAsNumber)) onCommit(clamp(Math.round(valueAsNumber), min, max));
      else if (!draft && !validity.badInput) onClear?.();
    }} />;
}

type Execution = ReturnType<typeof usePreviewAction>;

function TestLaunch({ execution, revision, id }: { execution?: Execution; revision?: number; id?: string }) {
  const [submitted, setSubmitted] = useState(false);
  const result = submitted && execution?.result;
  return <>
    <button className="inspect-test" type="button" disabled={!execution || execution.running || !id || revision === undefined}
      onClick={() => {
        if (!execution || !id || revision === undefined) return;
        setSubmitted(true);
        void execution.run(id, revision);
      }}>
      <svg width="22" height="22" viewBox="0 0 24 24" aria-hidden="true">
        <path d="M5 3 21 12 5 21Z" fill="none" stroke="currentColor" strokeLinejoin="round" strokeWidth="2"/>
      </svg>{tr("Проверить запуск")}
    </button>
    {id && revision === undefined && <small className="secondary">{tr("Для проверки опубликуйте профиль.")}</small>}
    {result && <span role={result.failed ? 'alert' : 'status'}>{result.message}</span>}
  </>;
}

export function WidgetInspector({ widget, profile, actions, telemetry, windows, execution, revision, onAssign, onChange, onDelete, onDuplicate, onLayerBack, onLayerForward }: {
  widget: Widget;
  profile: Profile;
  actions: readonly ActionSummary[];
  telemetry?: Telemetry;
  windows?: boolean;
  execution?: Execution;
  revision?: number;
  onChange(patch: Partial<Widget>): void;
  onAssign?(): void;
  onDelete(): void;
  onDuplicate?(): void;
  onLayerBack?(): void;
  onLayerForward?(): void;
}) {
  const { width, height } = viewport(profile.orientation);
  const cpuSources = new Set(Object.keys(telemetry?.metrics ?? {}).filter(source => logicalCPU(source)));
  if (widget.source && logicalCPU(widget.source)) cpuSources.add(widget.source);
  const limits = {
    x: [0, width - widget.w], y: [0, height - widget.h],
    w: [48, width - widget.x], h: [40, height - widget.y],
  };
  const [appearance, setAppearance] = useState(false);
  const tabId = useId();
  const current = actions.find(action => action.id === widget.target);
  const launch = windows && widget.kind === 'action' && (current?.kind === 'application' ||
    widget.target?.startsWith('winapp.') || widget.target?.startsWith('unassigned.'));
  const asset = widget.icon && profile.assets?.[widget.icon];
  const tools = <>
      <div className="editor-inspector-tools" role="group" aria-label={tr("Выравнивание на экране")}>
        <span className="secondary">{tr("Выравнивание")}</span>
        {alignments.map(({ axis, label, options }) => (
          <div className="editor-tool-row align" role="group" aria-label={label} key={axis}>
            {options.map(([value, text, name]) => (
              <button className="quiet" type="button" aria-label={name} title={name} key={value}
                onClick={() => onChange(alignWidget(widget, profile, axis, value))}>{text}</button>
            ))}
          </div>
        ))}
      </div>
      <div className="editor-inspector-tools" role="group" aria-label={tr("Порядок слоёв")}>
        <span className="secondary">{tr("Порядок слоёв")}</span>
        <div className="editor-tool-row">
          <button className="quiet" type="button" aria-label={tr("На слой назад")} title={tr("На слой назад")}
            onClick={onLayerBack} disabled={!onLayerBack}>{tr("Назад")}</button>
          <button className="quiet" type="button" aria-label={tr("На слой вперёд")} title={tr("На слой вперёд")}
            onClick={onLayerForward} disabled={!onLayerForward}>{tr("Вперёд")}</button>
        </div>
      </div>
      <div className="editor-tool-row">
        <button className="quiet" type="button" aria-label={tr("Дублировать виджет")} title={tr("Дублировать виджет")}
          aria-keyshortcuts="Control+D Meta+D" onClick={onDuplicate} disabled={!onDuplicate}>{tr("Дублировать")}</button>
        <button className="quiet" type="button" aria-label={tr("Удалить виджет")} aria-keyshortcuts="Delete Backspace"
          onClick={onDelete}>{tr("Удалить")}</button>
      </div>
  </>;
  return (
    <section className="panel widget-inspector">
      <h2>{launch ? tr("Кнопка запуска") : widgetNames[widget.kind]}</h2>
      {launch && <div className="inspect-tabs" role="tablist" aria-label={tr("Кнопка запуска")}>
        {[tr("Действие"), tr("Вид")].map((name, i) =>
          <button type="button" role="tab" id={tabId+i} aria-selected={appearance === !!i} key={i}
            tabIndex={appearance === !!i ? 0 : -1} aria-controls={tabId+'panel'+i}
            onKeyDown={event => {
              if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
                event.preventDefault();
                setAppearance(!appearance);
                document.getElementById(tabId+(1-i))?.focus();
              }
            }}
            onClick={() => setAppearance(!!i)}>{name}</button>)}
      </div>}
      <div className="inspect-fields" hidden={launch && appearance}
        role={launch ? 'tabpanel' : undefined} aria-labelledby={launch ? tabId+0 : undefined} id={tabId+'panel0'}>
      {widget.kind === 'action' && (
        <label>{launch ? tr("Приложение") : tr("Действие")}
          <span className={launch ? 'inspect-application' : undefined}>
            {launch && <canvas width={80} height={80} aria-hidden="true" ref={canvas => {
              const ctx = canvas?.getContext('2d');
              if (!ctx) return;
              ctx.clearRect(0, 0, 80, 80);
              if (asset) paintBitmap(ctx, asset, { x: 0, y: 0, w: 80, h: 80 });
              else symbol(ctx, widget.style?.symbol ?? 'app', 40, 40, 80, false);
            }} />}
          <select aria-label={tr("Действие")} value={widget.target ?? ''} onChange={event => onChange({ target: event.target.value })}>
            {!actions.some(action => action.id === widget.target) && (
              <option value={widget.target ?? ''}>{widget.target?.startsWith('unassigned.') ? tr("Приложение не назначено") : widget.target ? `${widget.target}${tr(" (недоступно)")}` : tr("Выберите действие")}</option>
            )}
            {actions.map(action => <option key={action.id} value={action.id}>{action.label}</option>)}
          </select>
          </span>
        </label>
      )}
      {widget.kind === 'action' && onAssign && !widget.target?.startsWith('media.') &&
        <button type="button" className="primary assign-application" onClick={onAssign}>
          {widget.target?.startsWith('unassigned.') ? tr("Назначить приложение") : tr("Сменить приложение")}
        </button>}
      {launch && <TestLaunch key={widget.target + '-' + revision} execution={execution} revision={revision}
        id={current?.kind === 'application' ? current.id : undefined} />}
      {launch && <hr />}
      <label>{launch ? tr("Подпись") : tr("Подпись виджета")}
        <input aria-label={tr("Подпись виджета")} value={widget.label} maxLength={80} placeholder={widget.icon ? tr("Без подписи") : undefined} onChange={event => onChange({ label: event.target.value })} />
      </label>
      {launch && <>
        <label className="inspect-switch">{tr("Показывать подпись")}
          <input type="checkbox" role="switch" checked={widget.style?.title !== false && widget.style?.layout !== 'icon' && !!widget.label}
            onChange={event => {
              const show = event.target.checked;
              const layout = widget.style?.layout;
              onChange({
                label: widget.label || current?.label || tr("Приложение"),
                style: { ...widget.style, title: show, layout: (show && layout === 'icon') || (!show && layout === 'text') ? 'tile' : layout },
              });
            }}/>
        </label>
        <details className="inspect-more"><summary>{tr("Дополнительно")}</summary>{tools}</details>
      </>}
      </div>
      <div className="inspect-fields" hidden={launch && !appearance}
        role={launch ? 'tabpanel' : undefined} aria-labelledby={launch ? tabId+1 : undefined} id={tabId+'panel1'}>
      {widget.kind !== 'image' && widget.kind !== 'separator' && (
        <label>{tr("Размер шрифта, px")}
          <NumericField min={MIN_WIDGET_FONT_SIZE} max={MAX_WIDGET_FONT_SIZE} value={widget.fontSize} placeholder={tr("Авто")}
            onCommit={fontSize => onChange({ fontSize })} onClear={() => onChange({ fontSize: undefined })} />
        </label>
      )}
      <div className="field-grid">
        {dimensions.map(([key, name]) => {
          const [min, max] = limits[key];
          return <label key={key}>{name}
            <NumericField min={min} max={max} value={widget[key]} onCommit={value => onChange({ [key]: value })} />
          </label>;
        })}
      </div>
      {(widget.kind === 'metric' || widget.kind === 'progress' || widget.kind === 'gauge' || widget.kind === 'history') && (
        <label>{tr("Источник данных")}
          <select value={widget.source} onChange={event => onChange({ source: event.target.value as MetricKey })}>
            <option value="cpu.percent">{tr("Загрузка CPU")}</option>
            {[...cpuSources].sort((a, b) => a.localeCompare(b, undefined, { numeric: true })).map(source => {
              const [, first, second] = logicalCPU(source)!;
              return <option key={source} value={source}>{tr("Логический CPU")} {first},{second}</option>;
            })}
            <option value="ram.percent">{tr("Использование RAM")}</option>
            <option value="gpu.percent">{tr("Загрузка GPU")}</option>
            <option value="gpu.vram.percent">{tr("Видеопамять")}</option>
            <option value="system.battery.percent">{tr("Заряд ПК")}</option>
            <option value="reader.battery.percent">{tr("Заряд ридера")}</option>
            <option value="audio.volume.percent">{tr("Громкость Windows")}</option>
            <option value="disk.system.used.percent">{tr("Системный диск · занято")}</option>
              <option value="cpu.frequency.mhz">{tr("Частота CPU")}</option>
              <option value="cpu.temperature.celsius">{tr("Температура CPU")}</option>
              <option value="cpu.package.watts">{tr("Мощность пакета CPU")}</option>
              <option value="gpu.radeon.temperature.celsius">{tr("Температура Radeon")}</option>
              <option value="gpu.radeon.hotspot.celsius">Radeon Hot Spot</option>
              <option value="gpu.radeon.frequency.mhz">{tr("Частота Radeon")}</option>
              <option value="gpu.radeon.package.watts">{tr("Мощность пакета Radeon")}</option>
              <option value="gpu.radeon.fan.rpm">{tr("Вентилятор Radeon")}</option>
              <option value="ram.total.gib">{tr("Всего RAM")}</option>
              <option value="ram.used.gib">{tr("Занято RAM")}</option>
              <option value="ram.available.gib">{tr("Доступно RAM")}</option>
              <option value="disk.system.total.gib">{tr("Системный диск · всего")}</option>
              <option value="disk.system.free.gib">{tr("Системный диск · свободно")}</option>
              <option value="disk.system.temperature.celsius">{tr("Температура системного диска")}</option>
              <option value="disk.temperature.celsius">{tr("Макс. температура накопителей")}</option>
              <option value="disk.system.read.mibps">{tr("Чтение системного диска")}</option>
              <option value="disk.system.write.mibps">{tr("Запись системного диска")}</option>
              <option value="network.recv.mibps">{tr("Приём по сети")}</option>
              <option value="network.send.mibps">{tr("Передача по сети")}</option>
              {widget.kind === 'metric' && <option value="network.link">{tr("Физическая сеть ПК")}</option>}
              <option value="system.uptime.min">{tr("Время работы ПК")}</option>
              {widget.kind === 'metric' && <option value="system.power.state">{tr("Питание ПК")}</option>}
          </select>
        </label>
      )}
      {widget.kind === 'page' && (
        <label>{tr("Целевая страница")}
          <select value={widget.target} onChange={event => onChange({ target: event.target.value })}>
            {profile.pages.map(page => <option key={page.id} value={page.id}>{page.title}</option>)}
          </select>
        </label>
      )}
      {widget.kind === 'action' && Object.keys(profile.assets ?? {}).length > 0 && (
        <label>{tr("Иконка действия")}
          <select value={widget.icon ?? ''} onChange={event => {
            const icon = event.target.value || undefined;
            const label = !icon && !widget.label && widget.icon ? profile.assets?.[widget.icon]?.name ?? tr("Действие") : widget.label;
            onChange({ icon, label, style: icon && widget.style ? { ...widget.style, symbol: undefined } : widget.style });
          }}>
            <option value="">{tr("Без иконки")}</option>
            {Object.entries(profile.assets ?? {}).map(([id, asset]) => <option key={id} value={id}>{asset.name}</option>)}
          </select>
        </label>
      )}
      {widget.kind === 'image' && (
        <label>{tr("Изображение из профиля")}
          <select value={widget.target} onChange={event => {
            const target = event.target.value;
            const previous = widget.target && profile.assets?.[widget.target];
            const next = profile.assets?.[target];
            onChange({ target, label: next && previous && widget.label === previous.name ? next.name : widget.label });
          }}>
            {Object.entries(profile.assets ?? {}).map(([id, asset]) => (
              <option key={id} value={id}>{asset.name} · {asset.width} × {asset.height}</option>
            ))}
          </select>
        </label>
      )}
      {widget.kind === 'action' && widget.target?.startsWith('media.volume.') &&
        <label>{tr("Уровень громкости, %")}
          <NumericField min={0} max={100} value={Number(widget.target.split('.').at(-1))}
            onCommit={value => onChange({ target: 'media.volume.' + value, label: tr("Громкость ") + value + '%' })} />
        </label>}
      {!launch && widget.kind === 'action' && widget.target?.startsWith('unassigned.') &&
        <p>{tr("Выберите приложение Windows или другое действие из списка.")}</p>}
      {widget.kind !== 'image' && widget.kind !== 'separator' && <StyleInspector widget={widget} onChange={onChange} />}
      {!launch && tools}
      </div>
    </section>
  );
}

const symbolLabels = {
  app: tr("Программа"), browser: tr("Браузер"), folder: tr("Папка"), game: tr("Игры"), discord: 'Discord', steam: 'Steam',
  music: tr("Музыка"), cpu: tr("Процессор"), gpu: tr("Видеокарта"), ram: tr("Память"), thermometer: tr("Температура"),
  clock: tr("Часы"), battery: tr("Заряд"), pc: tr("Компьютер"), wifi: 'Wi-Fi', volume: tr("Громкость"),
  mute: tr("Без звука"), play: tr("Воспроизвести"), pause: tr("Пауза"), prev: tr("Предыдущий"), next: tr("Следующий"),
  up: tr("Громче"), down: tr("Тише"), back: tr("Назад"), forward: tr("Вперёд"),
};
const layouts = {
  clock: { time: tr("Только время"), date: tr("Только дата"), right: tr("Дата справа"), below: tr("Дата снизу") },
  progress: { dots: tr("Точки"), solid: tr("Сплошная"), segments: tr("Сегменты"), absolute: tr("Объём"), both: tr("Объём и процент") },
  action: { tile: tr("Плитка"), horizontal: tr("Горизонтальная"), icon: tr("Только иконка"), text: tr("Только текст") },
};

function StyleInspector({ widget, onChange }: { widget: Widget; onChange(patch: Partial<Widget>): void }) {
  const style = widget.style ?? {};
  const update = (patch: WidgetStyle) => onChange({ style: { ...style, ...patch } });
  const metric = !!widget.source && widget.source !== 'network.link' && widget.source !== 'system.power.state';
  const variants = widget.kind === 'page' ? layouts.action :
    widget.kind === 'clock' || widget.kind === 'action' || widget.kind === 'progress' ? layouts[widget.kind] : undefined;
  const numbers = (key: 'stroke' | 'radius' | 'min' | 'max' | 'interval', label: string, min: number, max: number) =>
    <label>{label}
      <NumericField min={min} max={max} value={style[key]} placeholder={tr("Авто")}
        onCommit={value => update({ [key]: value })}
        onClear={() => update(key === 'max' && (style.min ?? 0) >= 100 ? { min: undefined, max: undefined } : { [key]: undefined })} />
    </label>;
  return <details className="style-controls" open>
    <summary>{tr("Оформление Dictello")}</summary>
    <div className="style-fields">
      {metric && <label>{tr("Визуализация")}
        <select value={widget.kind} onChange={event => onChange({
          kind: event.target.value as Widget['kind'], style: { ...style, layout: undefined },
        })}>
          <option value="metric">{tr("Число")}</option><option value="gauge">{tr("Круг")}</option>
          <option value="progress">{tr("Шкала")}</option><option value="history">{tr("История")}</option>
        </select>
      </label>}
      {variants && <label>{tr("Компоновка")}
        <select value={style.layout ?? 'auto'} onChange={event => update({
          layout: event.target.value as WidgetStyle['layout'],
          ...(widget.kind === 'action' ? { title: undefined } : {}),
        })}>
          <option value="auto">{tr("Авто")}</option>
          {Object.entries(variants).map(([id, name]) => <option key={id} value={id}>{name}</option>)}
        </select>
      </label>}
      <label>{tr("Карточка")}
        <select value={style.card ?? ''} onChange={event => update({ card: (event.target.value || undefined) as WidgetStyle['card'] })}>
          <option value="">{tr("Как на странице")}</option><option value="plain">{tr("Без рамки")}</option>
          <option value="outline">{tr("Контур")}</option><option value="black">{tr("Инверсия")}</option><option value="pill">{tr("Капсула")}</option>
        </select>
      </label>
      <div className="field-grid">
        {numbers('radius', tr("Радиус, px"), 0, 100)}
        {numbers('stroke', tr("Обводка, px"), 0, 6)}
      </div>
      <label>{tr("Плотность")}
        <select value={style.density ?? 'normal'} onChange={event => update({ density: event.target.value as WidgetStyle['density'] })}>
          <option value="compact">{tr("Плотно")}</option><option value="normal">{tr("Обычно")}</option><option value="airy">{tr("Свободно")}</option>
        </select>
      </label>
      <label>{tr("Положение текста")}
        <select value={style.align ?? 'center'} onChange={event => update({ align: event.target.value as WidgetStyle['align'] })}>
          <option value="left">{tr("Слева")}</option><option value="center">{tr("По центру")}</option><option value="right">{tr("Справа")}</option>
        </select>
      </label>
      {(widget.kind === 'action' || widget.kind === 'page' || metric) && <label>{tr("Встроенная иконка")}
        <select value={style.symbol ?? ''} onChange={event => {
          const symbol = event.target.value || undefined;
          onChange({ icon: symbol ? undefined : widget.icon, style: { ...style, symbol },
            label: widget.label || (widget.icon && symbol ? widgetNames[widget.kind] : widget.label) });
        }}>
          <option value="">{tr("Авто")}</option>
          {Object.entries(symbolLabels).map(([id, name]) => <option key={id} value={id}>{name}</option>)}
        </select>
      </label>}
      {metric && <>
        <label className="option"><input type="checkbox" checked={style.title ?? true}
          onChange={event => update({ title: event.target.checked })} />{tr("Заголовок")}</label>
        <label className="option"><input type="checkbox" checked={style.units ?? true}
          onChange={event => update({ units: event.target.checked })} />{tr("Единицы измерения")}</label>
        {widget.kind !== 'metric' && <div className="field-grid">
          {numbers('min', tr("Минимум"), 0, (style.max ?? 100) - 1)}
          {numbers('max', tr("Максимум"), (style.min ?? 0) + 1, 1000000)}
        </div>}
      </>}
      {(metric || widget.kind === 'media') && numbers('interval', tr("Интервал обновления, мс"), 250, 60000)}
      <button type="button" className="quiet" onClick={() => onChange({ style: undefined, fontSize: undefined })}>
        {tr("Сбросить оформление")}
      </button>
    </div>
  </details>;
}
