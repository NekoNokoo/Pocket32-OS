import { tr } from '../studio/src/language';
import { Fragment, useEffect, useEffectEvent, useRef, useState, type PointerEvent } from 'react';
import { inkTokens } from '../design-system/generated/eink';
import type { Page, Widget } from '../protocol/types';
import { mediaControls } from './mediaControls';
import { dirtyRegion, paintFrame, type Frame } from './render';

type ScreenActions = {
  onWidget(widget: Widget): void;
  onAssign?(widget: Widget): void;
  onMove?(widget: Widget, x: number, y: number): void;
  onMoveStart?(widget: Widget): void;
  onMoveEnd?(widget: Widget, cancel?: boolean): void;
  onResize?(widget: Widget, handle: ResizeHandle, dx: number, dy: number): void;
  onSwipe?(direction: 'previous' | 'next'): void;
};

const resizeHandles = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w'] as const;
export type ResizeHandle = typeof resizeHandles[number];

function resizeHandlePosition(start: number, length: number, extent: number, side: 'start' | 'center' | 'end') {
  const grip = 'var(--resize-handle-size)';
  const inset = `calc(${grip} / 2)`;
  // Keep the side handle a full hit area away from either corner after clamping.
  const centerInset = `calc(${grip} * 1.5)`;
  const center = `clamp(${centerInset}, ${100 * (start + length / 2) / extent}%, calc(100% - ${centerInset}))`;
  if (side === 'center') return center;
  const edge = side === 'start'
    ? `min(${100 * start / extent}%, calc(${center} - ${grip}))`
    : `max(${100 * (start + length) / extent}%, calc(${center} + ${grip}))`;
  return `clamp(${inset}, ${edge}, calc(100% - ${inset}))`;
}

type Props = {
  frame: Frame;
  page: Page;
  editing?: boolean;
  guides?: { x: number[]; y: number[] };
  selected?: string;
  blocked?: boolean;
  asleep?: boolean;
  refreshMs: number;
  latency?: number;
  reset?: number;
} & ScreenActions;

function useDisplay(frame: Frame, refreshMs: number, latency: number, reset: number) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [presented, setPresented] = useState<string>();
  const latest = useRef(frame);
  const schedule = useRef<() => void>(() => {});

  useEffect(() => {
    latest.current = frame;
    schedule.current();
  }, [frame]);

  useEffect(() => {
    const target = canvas.current!;
    const ctx = target.getContext('2d', { alpha: false, willReadFrequently: true })!;
    let previous: Frame | undefined;
    let partials = 0;
    let lastPaint = 0;
    let timer: number | undefined;
    let waitingForLayout = false;
    let disposed = false;
    let fontsReady = false;
    target.removeAttribute('data-refresh');

    const draw = () => {
      timer = undefined;
      const next = latest.current;
      const update = dirtyRegion(previous, next);
      if (!update) return;
      const full = update.full || partials >= inkTokens.fullAfter;
      const rect = full ? { x: 0, y: 0, w: next.width, h: next.height } : update.rect;
      paintFrame(ctx, next, rect);
      partials = full ? 0 : partials + 1;
      previous = next;
      setPresented(next.layout);
      lastPaint = performance.now();
      target.dataset.refresh = full ? 'full' : 'partial';
      target.dataset.dirty = [rect.x, rect.y, rect.w, rect.h].join(',');
    };

    schedule.current = () => {
      if (!fontsReady) return;
      const next = latest.current;
      const layoutChanged = previous?.layout !== next.layout;
      if (timer !== undefined) {
        if (!layoutChanged || waitingForLayout) return;
        window.clearTimeout(timer);
        timer = undefined;
      }
      if (!dirtyRegion(previous, next)) return;
      const wait = layoutChanged ? 0 : Math.max(0, refreshMs - (performance.now() - lastPaint));
      waitingForLayout = layoutChanged;
      timer = window.setTimeout(draw, wait + latency);
    };
    void Promise.all([
      document.fonts.load('800 32px Manrope', tr("Кириллица")),
      document.fonts.load('600 48px "JetBrains Mono"', '0123456789'),
    ]).catch(() => {}).then(() => {
      if (!disposed) {
        fontsReady = true;
        schedule.current();
      }
    });
    return () => {
      disposed = true;
      window.clearTimeout(timer);
      schedule.current = () => {};
    };
  }, [frame.width, frame.height, refreshMs, latency, reset]);
  return { canvas, presented };
}

export function EInkScreen({
  frame, page, editing, guides, selected, blocked, asleep, refreshMs, latency = 0, reset = 0,
  onWidget, onAssign, onMove, onMoveStart, onMoveEnd, onResize, onSwipe,
}: Props) {
  const { canvas, presented } = useDisplay(frame, refreshMs, latency, reset);
  const changingPage = !editing && presented !== frame.layout;
  const swipe = useRef<number | undefined>(undefined);
  const drag = useRef<{
    widget: Widget;
    pointerId: number;
    screenX: number;
    screenY: number;
    lastX: number;
    lastY: number;
    moved: boolean;
    handle?: ResizeHandle;
    captureTarget: HTMLElement;
  } | undefined>(undefined);
  const screen = useRef<HTMLDivElement>(null);

  const cancelResize = useEffectEvent(() => {
    const origin = drag.current;
    if (!origin?.handle) return false;
    drag.current = undefined;
    if (origin.captureTarget.hasPointerCapture(origin.pointerId)) {
      origin.captureTarget.releasePointerCapture(origin.pointerId);
    }
    onMoveEnd?.(origin.widget, true);
    return true;
  });
  useEffect(() => {
    if (!editing) return;
    const onBlur = () => cancelResize();
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && cancelResize()) event.preventDefault();
    };
    window.addEventListener('blur', onBlur);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('blur', onBlur);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [editing]);

  const move = (event: PointerEvent<HTMLElement>) => {
    const origin = drag.current;
    const bounds = screen.current?.getBoundingClientRect();
    if (!origin || event.pointerId !== origin.pointerId || !bounds?.width || !bounds.height) return;
    const scaleX = bounds.width / frame.width;
    const scaleY = bounds.height / frame.height;
    const dx = event.clientX - bounds.left - origin.screenX * scaleX;
    const dy = event.clientY - bounds.top - origin.screenY * scaleY;
    if (!origin.moved && Math.hypot(dx, dy) < 2) return;

    const x = Math.round(dx / scaleX);
    const y = Math.round(dy / scaleY);
    if (x === origin.lastX && y === origin.lastY) return;
    origin.moved = true;
    origin.lastX = x;
    origin.lastY = y;
    if (origin.handle) {
      onResize?.(origin.widget, origin.handle, x, y);
    } else {
      const widget = page.widgets.find(item => item.id === origin.widget.id);
      if (widget) onMove?.(widget, origin.widget.x + x, origin.widget.y + y);
    }
  };

  const startMove = (event: PointerEvent<HTMLElement>, widget: Widget, handle?: ResizeHandle) => {
    if (event.button !== 0 || drag.current || (handle ? !onResize : !onMove)) return;
    const bounds = screen.current?.getBoundingClientRect();
    if (!bounds?.width || !bounds.height) return;
    event.currentTarget.setPointerCapture(event.pointerId);
    drag.current = {
      widget, pointerId: event.pointerId,
      screenX: (event.clientX - bounds.left) * frame.width / bounds.width,
      screenY: (event.clientY - bounds.top) * frame.height / bounds.height,
      lastX: 0, lastY: 0, moved: false, handle, captureTarget: event.currentTarget,
    };
    if (!handle) onWidget(widget);
    onMoveStart?.(widget);
  };

  const finishMove = (event: PointerEvent<HTMLElement>, applyFinalPosition: boolean) => {
    const origin = drag.current;
    if (!origin || event.pointerId !== origin.pointerId) return;
    if (applyFinalPosition) move(event);
    drag.current = undefined;
    onMoveEnd?.(origin.widget, !!origin.handle && !applyFinalPosition);
  };

  const resizeTarget = editing && onResize ? page.widgets.find(widget => widget.id === selected) : undefined;

  return (
    <div className={'screen ' + (editing ? 'editing' : '')} role="region" aria-label={tr("Экран X4 Pro")}
      ref={screen} style={{ aspectRatio: frame.width + ' / ' + frame.height }}
      onPointerDown={event => {
        if (onSwipe && !asleep && !changingPage && event.target === event.currentTarget) {
          swipe.current = event.clientX;
          event.currentTarget.setPointerCapture(event.pointerId);
        }
      }}
      onPointerUp={event => {
        const start = swipe.current;
        swipe.current = undefined;
        if (start !== undefined && Math.abs(event.clientX - start) > 38) {
          onSwipe?.(event.clientX > start ? 'previous' : 'next');
        }
      }}
      onPointerCancel={() => { swipe.current = undefined; }}>
      <canvas aria-hidden="true" ref={canvas} width={frame.width} height={frame.height} />
      <span className="sr-only">{asleep ? tr("Устройство спит") : page.title}</span>
      {!asleep && page.widgets.map(widget => {
        if (!editing && widget.kind === 'media') {
          const reading = frame.items.find(item => item.id === 'widget:' + widget.id)?.reading;
          return <div key={widget.id}>
            <span className="sr-only">{reading}</span>
            {mediaControls(widget).map(control => (
              <button key={control.target} type="button" className="hit" aria-label={control.label}
                disabled={changingPage || blocked}
                style={{
                  left: 100 * control.x / frame.width + '%', top: 100 * control.y / frame.height + '%',
                  width: 100 * control.w / frame.width + '%', height: 100 * control.h / frame.height + '%',
                }}
                onClick={() => onWidget({ ...widget, kind: 'action', target: control.target })} />
            ))}
          </div>;
        }
        const actionable = widget.kind === 'page' || widget.kind === 'action';
        if (!editing && !actionable) {
          if (widget.kind === 'separator') return null;
          const reading = frame.items.find(item => item.id === 'widget:' + widget.id)?.reading;
          return <span key={widget.id} className="sr-only">{widget.label}{reading ? ': ' + reading : ''}</span>;
        }
        const assign = onAssign && widget.kind === 'action' && widget.target?.startsWith('unassigned.')
          ? () => onAssign(widget) : undefined;
        const name = widget.label || frame.items.find(item => item.id === 'widget:' + widget.id)?.asset?.name || tr("Виджет");
        return (
          <Fragment key={widget.id}>
          <button type="button" className="hit" aria-label={name}
            title={assign ? tr("Назначить приложение для «") + name + '»' : undefined}
            aria-pressed={editing ? selected === widget.id : undefined}
            disabled={changingPage || (!editing && !assign && blocked && widget.kind === 'action')}
            style={{
              left: 100 * widget.x / frame.width + '%', top: 100 * widget.y / frame.height + '%',
              width: 100 * widget.w / frame.width + '%', height: 100 * widget.h / frame.height + '%',
            }}
            onClick={!editing && assign ? assign : () => onWidget(widget)}
            onPointerDown={event => startMove(event, widget)}
            onPointerMove={move}
            onPointerUp={event => finishMove(event, true)}
            onPointerCancel={event => finishMove(event, false)}
            onLostPointerCapture={event => finishMove(event, false)} />
          {editing && assign && <button type="button" className="assign-tile"
            aria-label={tr("Назначить приложение для «") + name + '»'} title={tr("Назначить приложение")}
            style={{right: 100 * (frame.width - widget.x - widget.w) / frame.width + '%', top: 100 * widget.y / frame.height + '%'}}
            onClick={assign}>+</button>}
          </Fragment>
        );
      })}
      {resizeTarget && resizeHandles.map(handle =>
        <span key={handle} className="resize-handle" data-resize-handle={handle} aria-hidden="true"
          style={{
            left: resizeHandlePosition(resizeTarget.x, resizeTarget.w, frame.width,
              handle.includes('w') ? 'start' : handle.includes('e') ? 'end' : 'center'),
            top: resizeHandlePosition(resizeTarget.y, resizeTarget.h, frame.height,
              handle.includes('n') ? 'start' : handle.includes('s') ? 'end' : 'center'),
          }}
          onPointerDown={event => startMove(event, resizeTarget, handle)}
          onPointerMove={move}
          onPointerUp={event => finishMove(event, true)}
          onPointerCancel={event => finishMove(event, false)}
          onLostPointerCapture={event => finishMove(event, false)} />)}
      {resizeTarget && onMove && <span className="move-handle" data-move-handle="" aria-hidden="true"
        title={tr("Переместить виджет")}
        style={{
          left: resizeHandlePosition(resizeTarget.x, resizeTarget.w, frame.width, 'center'),
          top: resizeHandlePosition(resizeTarget.y, resizeTarget.h, frame.height, 'center'),
          width: `clamp(0px, calc(var(--resize-handle-size) * 3 - ${100 * resizeTarget.w / frame.width}%), var(--resize-handle-size))`,
          height: `clamp(0px, calc(var(--resize-handle-size) * 3 - ${100 * resizeTarget.h / frame.height}%), var(--resize-handle-size))`,
        }}
        onPointerDown={event => startMove(event, resizeTarget)}
        onPointerMove={move}
        onPointerUp={event => finishMove(event, true)}
        onPointerCancel={event => finishMove(event, false)}
        onLostPointerCapture={event => finishMove(event, false)} />}
      {editing && guides && <div className="editor-guides" aria-hidden="true">
        {guides.x.map(pos => <i key={pos} data-guide-axis="x" data-guide-position={pos}
          style={{ left: `min(${100 * pos / frame.width}%, calc(100% - 1px))` }} />)}
        {guides.y.map(pos => <i key={pos} data-guide-axis="y" data-guide-position={pos}
          style={{ top: `min(${100 * pos / frame.height}%, calc(100% - 1px))` }} />)}
      </div>}
    </div>
  );
}
