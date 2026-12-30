import { useRef, useState, type PointerEvent } from 'react';
import { tr } from './language';
import { clamp, curveTable, straight, type Tone, type Point } from './photoTone';

export function Slider({name,value,min,max,step=1,unit='',set}: {
  name:string; value:number; min:number; max:number; step?:number; unit?:string; set(v:number):void;
}) {
  const text=Number(value.toFixed(2))+unit;
  return <label className="photo-slider">{name}
    <input type="range" min={min} max={max} step={step} value={value}
      aria-label={name} aria-valuetext={text} onChange={e=>set(e.target.valueAsNumber)}/>
    <span>{text}</span>
  </label>;
}

export function Light({tone,set}:{tone:Tone; set(v:Tone):void}) {
  const rows: [keyof Tone,string,number,number,number?,string?][] = [
    ['exposure',tr("Экспозиция"),-3,3,.05,' EV'],
    ['brightness',tr("Яркость"),-100,100],
    ['contrast',tr("Контраст"),0,200,1,'%'],
    ['gamma',tr("Гамма"),.2,3,.01],
    ['shadows',tr("Тени"),-100,100],
    ['highlights',tr("Светлые области"),-100,100],
    ['black',tr("Точка чёрного"),0,tone.white-1],
    ['white',tr("Точка белого"),tone.black+1,255],
    ['sharpness',tr("Резкость"),0,100,1,'%'],
    ['noise',tr("Шумоподавление"),0,100,1,'%'],
  ];
  return <>{rows.map(([key,name,min,max,step,unit])=>
    <Slider key={key} {...{name,min,max,step,unit}} value={tone[key]} set={v=>set({...tone,[key]:v})}/>)}</>;
}

export function Curve({points,set,disabled}:{points:Point[];set(p:Point[]):void;disabled:boolean}) {
  const [selected,select]=useState(0);
  const index=Math.min(selected,points.length-1);
  const point=points[index];
  const inner=index>0 && index<points.length-1;
  const dragging=useRef<number | undefined>(undefined);
  const low=inner ? points[index-1].x+1 : point.x;
  const high=inner ? points[index+1].x-1 : point.x;
  function edit(x:number,y:number) {
    set(points.map((p,i)=> i===index ? {x:Math.min(high,Math.max(low,Math.round(x))),y:clamp(Math.round(y))} : p));
  }
  function position(e:PointerEvent<SVGSVGElement>) {
    const rect=e.currentTarget.getBoundingClientRect();
    return {x:clamp(Math.round(255*(e.clientX-rect.left)/rect.width)),
      y:clamp(Math.round(255*(rect.bottom-e.clientY)/rect.height))};
  }
  function remove() {
    if (!inner || disabled) return;
    set(points.filter((_,i)=>i!==index));
    select(index-1);
  }
  return <div className="photo-curve">
    <svg viewBox="0 0 255 255" role="group" aria-label={tr("Кривая яркости")}
      onPointerDown={e=>{
        if (disabled || e.button!==0 || !e.isPrimary) return;
        const p=position(e);
        let hit=points.findIndex(q=>Math.hypot(p.x-q.x,p.y-q.y)<10);
        if (hit<0) hit=points.findIndex(q=>q.x===p.x);
        if (hit<0) {
          if (points.length>=16) return;
          hit=points.findIndex(q=>q.x>p.x);
          set([...points.slice(0,hit),p,...points.slice(hit)]);
        }
        select(hit);
        dragging.current=e.pointerId;
        e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove={e=>{
        if (disabled || dragging.current!==e.pointerId) return;
        const p=position(e);
        edit(p.x,p.y);
      }}
      onLostPointerCapture={()=>{dragging.current=undefined;}}>
      <path d="M0 255L255 0" stroke="#afb7c4" strokeDasharray="4 4"/>
      <polyline stroke="#0067ed" strokeWidth="2" points={Array.from(curveTable(points),(v,i)=>i+','+(255-v)).join(' ')}/>
      {points.map((p,i)=><circle key={i} cx={p.x} cy={255-p.y} r="5" stroke="#0067ed"
        fill={i===index?'#0067ed':'white'}/>)}
    </svg>
    <p>{tr("Щёлкните на графике и перетащите точку. Выше — светлее, ниже — темнее.")}</p>
    <div className="curve-values">
      <label>{tr("Точка")}<select value={index} onChange={e=>select(Number(e.target.value))}>
        {points.map((_,i)=><option key={i} value={i}>{i+1}</option>)}
      </select></label>
      {(['x','y'] as const).map(axis=><label key={axis}>{axis==='x'?tr("Вход"):tr("Выход")}
        <input key={index+'-'+axis} type="number" min={axis==='x'?low:0} max={axis==='x'?high:255}
          disabled={axis==='x'&&!inner} value={point[axis]} onChange={e=>{
            const v=e.target.valueAsNumber;
            if (Number.isFinite(v)) edit(axis==='x'?v:point.x,axis==='y'?v:point.y);
          }}/>
      </label>)}
    </div>
    <div className="device-actions">
      <button type="button" className="quiet" disabled={!inner} onClick={remove}>{tr("Удалить точку")}</button>
      <button type="button" className="quiet" onClick={()=>{set(straight);select(0);}}>{tr("Сбросить кривую")}</button>
    </div>
  </div>;
}
