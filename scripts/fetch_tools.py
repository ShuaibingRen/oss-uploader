"""Download pinned official ossutil builds and verify the original archives."""
from pathlib import Path
import argparse,hashlib,time,urllib.request,zipfile
VERSIONS={
 'windows':('https://gosspublic.alicdn.com/ossutil/v2/2.4.1/ossutil-2.4.1-windows-amd64.zip','06ebec1680ce68b1807393e65a1e3f5f99c3b69c9b47c40578a80187da4462c3'),
 'linux':('https://gosspublic.alicdn.com/ossutil/v2/2.4.1/ossutil-2.4.1-linux-amd64.zip','57ee4c56796a40144acd6b0b96b53b4ba75e5cec09c01d8d0313c09a5524022f'),
}
ROOT=Path(__file__).resolve().parents[1]
CACHE=ROOT/'.build/cache'
def archive(key):
 url,digest=VERSIONS[key];CACHE.mkdir(parents=True,exist_ok=True)
 target=CACHE/Path(url).name
 for attempt in range(3):
  if target.exists() and hashlib.sha256(target.read_bytes()).hexdigest()==digest:return target
  try:
   with urllib.request.urlopen(url,timeout=90) as r:target.write_bytes(r.read())
  except Exception:
   if attempt==2:raise
   time.sleep(2**attempt)
 if hashlib.sha256(target.read_bytes()).hexdigest()!=digest:raise ValueError('Official archive SHA-256 mismatch: '+key)
 return target

def binary(key):
 with zipfile.ZipFile(archive(key)) as z:
  name=next(n for n in z.namelist() if n.endswith('/ossutil.exe' if key == 'windows' else '/ossutil'))
  return z.read(name)
if __name__=='__main__':
 parser=argparse.ArgumentParser();parser.add_argument('platform',choices=['windows','linux']);args=parser.parse_args()
 platform=args.platform;folder=ROOT/'.build/tools';folder.mkdir(parents=True,exist_ok=True)
 filename='ossutil.exe' if platform == 'windows' else 'ossutil'
 path=folder/filename;path.write_bytes(binary(platform));path.chmod(0o755)
 print(str(folder))
