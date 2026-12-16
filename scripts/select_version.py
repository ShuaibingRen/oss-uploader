from pathlib import Path
import json,os,re,subprocess
root=Path(__file__).resolve().parents[1]
base=(root/'VERSION').read_text().strip()
def parse(v):
 if not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+',v):raise ValueError('Invalid version')
 return tuple(map(int,v.split('.')))
repo=os.environ['GITHUB_REPOSITORY']
result=subprocess.run(['gh','api',f'repos/{repo}/releases/latest'],capture_output=True,text=True)
if result.returncode:
 if '404' not in result.stderr:raise RuntimeError('Cannot determine latest release; version selection stopped')
 next_version=parse(base)
else:
 release=json.loads(result.stdout)
 latest=parse(release['tag_name'].removeprefix('v'))
 if release.get('target_commitish')==os.environ.get('GITHUB_SHA') and latest>=parse(base):
  next_version=latest
 else:
  next_version=parse(base) if parse(base)>latest else (latest[0],latest[1],latest[2]+1)
version='.'.join(map(str,next_version))
with open(os.environ['GITHUB_OUTPUT'],'a') as f:f.write('version='+version+'\n')
print('Release version '+version)
