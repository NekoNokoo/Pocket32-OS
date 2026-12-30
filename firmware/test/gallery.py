"""Export the host firmware's packed frames. Requires Pillow and the Studio profile exports."""
import json, os, subprocess, sys
from pathlib import Path
from PIL import Image,ImageDraw
exe, root = map(Path,sys.argv[1:3])
dest=root/'gallery'
dest.mkdir(exist_ok=True)
entries=[]
for src in sorted((root/'profiles').glob('*.json')):
    profile=json.loads(src.read_text())
    for i,page in enumerate(profile['pages']):
        name=f'{src.stem}-{i+1}'
        for mode in ['sample','offline','zero','max','long']:
            target=dest/f'{name}-{mode}.png'
            env=dict(os.environ)
            if mode!='offline':env['POCKET32_FIXTURE']=mode
            raw=target.with_suffix('.pbm')
            subprocess.run([exe,'--snapshot',src,raw,str(i)],env=env,check=True)
            with Image.open(raw) as image:
                assert image.size==((480,800) if profile['orientation']=='portrait' else (800,480))
                assert len(image.getcolors())==2
                image.save(target)
            raw.unlink()
        entries.append((name,page['title']))
for mode in ('sample','offline','long','zero','max'):
    sheet=Image.new('RGB',(6*206,((len(entries)+5)//6)*322),'#cccccc')
    draw=ImageDraw.Draw(sheet)
    for i,(name,_) in enumerate(entries):
        im=Image.open(dest/f'{name}-{mode}.png').convert('L')
        im.thumbnail((202,300))
        x,y=i%6*206,i//6*322
        sheet.paste(im,(x,y))
        draw.text((x,y+300),name,fill='black')
    sheet.save(root/f'{mode}.png')
print(len(entries),'pages rendered in 5 states')
# Keep the gallery usable without a server or external assets.
import html
with (dest/'index.html').open('w',encoding='utf-8') as out:
    out.write('''<!doctype html><html lang="ru"><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>Pocket32 · Dictello</title>
<style>body{margin:4vw auto;max-width:1160px;padding:0 20px;font:16px system-ui;color:#191918;background:#f4f3ef}
h1{font-size:clamp(28px,5vw,56px);letter-spacing:-.05em;margin-bottom:10px}p{max-width:700px}
nav{display:flex;flex-wrap:wrap;gap:12px;padding:18px 0;position:sticky;top:0;background:#f4f3ef}
select{appearance:auto;padding:12px 18px;font:inherit;color:inherit;border:1px solid;border-radius:22px;background:white}
main{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(345px,100%),1fr));gap:36px 22px}
figure{margin:0}figure[hidden]{display:none}figcaption{margin-bottom:10px;font-weight:650}
img{display:block;width:100%;max-width:480px;box-sizing:border-box;border:6px solid black;border-radius:18px}
main.wide img{max-width:800px}main.wide{grid-template-columns:repeat(auto-fit,minmax(min(490px,100%),1fr))}
</style><h1>Pocket32 · Dictello</h1>
<p>Кадры рендерера прошивки X4 Pro. Все показания и обложка здесь тестовые. Откройте кадр для просмотра в исходном разрешении.</p>
<nav><select aria-label="Ориентация" id="orientation"><option value="portrait">Портретная</option><option value="landscape">Альбомная</option></select>
<select aria-label="Данные" id="mode"><option value="sample">Тестовые показания</option><option value="long">Длинное название и обложка</option><option value="offline">Нет подключения и датчиков</option><option value="zero">Минимум · 0%</option><option value="max">Максимум · 100%</option></select>
<select aria-label="Профили" id="group"><option value="all">Полный комплект</option><option value="single">Отдельные профили</option><option value="monitoring">Прежние пресеты</option></select></nav><main>''')
    for name,title in entries:
        group=name.split('-')[0]
        if group not in ('all','monitoring'):group='single'
        title=html.escape(title)
        out.write(f'<figure data-name="{name}" data-group="{group}"><figcaption>{title}</figcaption><a><img alt="{title}"></a></figure>')
    out.write('''</main><script>
const [direction, mode, group]=document.querySelectorAll('select');
function refresh(){
  document.querySelector('main').className=direction.value==='landscape'?'wide':'';
  for(const f of document.querySelectorAll('figure')){
    f.hidden=!f.dataset.name.includes(direction.value)||f.dataset.group!==group.value;
    if(!f.hidden)f.querySelector('a').href=f.querySelector('img').src=f.dataset.name+'-'+mode.value+'.png';
  }
}
document.onchange=refresh;refresh();
</script></html>''')
