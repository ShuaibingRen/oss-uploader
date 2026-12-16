"""Download pinned official ossutil builds and verify the original archives."""
from pathlib import Path
import argparse,hashlib,os,time,urllib.request,zipfile
VERSIONS={
 'win1':('https://gosspublic.alicdn.com/ossutil/1.7.19/ossutil-v1.7.19-windows-amd64.zip','8e9176aedc87d230ccd97dc7236b16564f2a068609ed301acdc73dc27faf7e77'),
 'win2':('https://gosspublic.alicdn.com/ossutil/v2/2.4.1/ossutil-2.4.1-windows-amd64.zip','06ebec1680ce68b1807393e65a1e3f5f99c3b69c9b47c40578a80187da4462c3'),
 'linux1':('https://gosspublic.alicdn.com/ossutil/1.7.19/ossutil-v1.7.19-linux-amd64.zip','dcc512e4a893e16bbee63bc769339d8e56b21744fd83c8212a9d8baf28767343'),
 'linux2':('https://gosspublic.alicdn.com/ossutil/v2/2.4.1/ossutil-2.4.1-linux-amd64.zip','57ee4c56796a40144acd6b0b96b53b4ba75e5cec09c01d8d0313c09a5524022f'),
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
  name=next(n for n in z.namelist() if n.endswith('/ossutil.exe' if key.startswith('win') else '/ossutil'))
  return z.read(name)
if __name__=='__main__':
 parser=argparse.ArgumentParser();parser.add_argument('platform',choices=['windows','linux']);args=parser.parse_args()
 windows=args.platform=='windows';folder=ROOT/'.build/tools';folder.mkdir(parents=True,exist_ok=True)
 for version in ['1','2']:
  filename=('ossutil1' if version=='1' else 'ossutil')+('.exe' if windows else '')
  path=folder/filename;path.write_bytes(binary(('win' if windows else 'linux')+version));path.chmod(0o755)
 print(str(folder))
