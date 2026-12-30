"""Validate shared phrases and build separate, data-only English downloads."""
import json
from pathlib import Path
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED

root = Path(__file__).resolve().parents[1]
source = root / 'languages' / 'en'
dest = root / 'out' / 'en'
dest.mkdir(exist_ok=True, parents=True)
pc = source / 'Pocket32.en.json'
reader = source / 'P32EN.TXT'
data = json.loads(pc.read_text(encoding='utf8'))
lines = reader.read_bytes().decode('utf8').split('\n')
if (data['version'], data['locale']) != (1, 'en') or lines[0] != 'Pocket32/en/1' or lines[-1]:
    raise ValueError('Wrong catalog version or missing final newline')
pairs = dict(line.split('\t') for line in lines[1:-1])
if len(pairs) != 252 or len(lines) != 254 or reader.stat().st_size > 32768:
    raise ValueError('Reader pack size or entry count mismatch')
for key, value in pairs.items():
    if not value or data['strings'].get(key) != value:
        raise ValueError('Inconsistent phrase ' + key)
for target, path in [('PC', pc), ('Reader', reader)]:
    with ZipFile(dest / f'Pocket32-English-{target}.zip', 'w') as archive:
        archive.writestr(ZipInfo(path.name), path.read_bytes(), compress_type=ZIP_DEFLATED)
print(len(data['strings']), 'PC phrases,', len(pairs), 'reader phrases')
