from pathlib import Path
import json,shutil
root=Path(__file__).resolve().parents[1];out=root/'.build/release'
doc=json.loads((out/'latest.json').read_text());v=doc['version']
updates=root/'docs/updates';updates.mkdir(parents=True,exist_ok=True)
# Preserve older versioned executables for cached manifests and legacy clients.
for name in ['OssUploader-'+v+'.exe','HuabioUploader-'+v+'.exe','latest.json']:
 shutil.copyfile(out/name,updates/name)
index=(root/'scripts/index.html').read_text().replace('VERSION_PLACEHOLDER',v)
(root/'docs/index.html').write_text(index)
(root/'docs/.nojekyll').touch()
