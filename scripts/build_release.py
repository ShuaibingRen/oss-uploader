"""Build and sign a Windows release. The signing seed is read only by Go."""
from pathlib import Path
import argparse,hashlib,json,os,shutil,subprocess,zipfile
from fetch_tools import ROOT,binary
p=argparse.ArgumentParser();p.add_argument('--version',required=True);a=p.parse_args();version=a.version
import re
if not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+',version):raise ValueError('Invalid version')
out=ROOT/'.build/release';out.mkdir(parents=True,exist_ok=True)
exe=out/'OssUploader.exe'
env=os.environ.copy();env.update(GOOS='windows',GOARCH='amd64',CGO_ENABLED='0')
subprocess.run(['go','build','-buildvcs=false','-trimpath','-ldflags','-s -w -H windowsgui -X main.appVersion='+version,'-o',str(exe),'.'],cwd=ROOT/'src',env=env,check=True)
subprocess.run(['go','run','-buildvcs=false','./cmd/release',version,str(exe)],cwd=ROOT/'src',check=True)
for name in ['latest.json','OssUploader-'+version+'.exe','HuabioUploader-'+version+'.exe']:
 shutil.copyfile(ROOT/'src/admin-release'/name,out/name)
zipname='OssUploader-'+version+'-Windows-x64.zip'
with zipfile.ZipFile(out/zipname,'w',zipfile.ZIP_DEFLATED) as z:
 z.write(exe,'OssUploader.exe')
 z.writestr('ossutil.exe',binary('windows'))
 z.write(ROOT/'INSTALL.md','使用说明.md')
 for path in sorted((ROOT/'src').rglob('*')):
  rel=path.relative_to(ROOT/'src')
  if path.is_file() and (path.suffix=='.go' or rel.as_posix() in ['go.mod','signing.pub']):z.write(path,'src/'+rel.as_posix())
with zipfile.ZipFile(out/zipname) as z:
 assert z.testzip() is None
 assert 'HuabioUploader.exe' not in z.namelist()
 assert [name for name in z.namelist() if Path(name).name.lower() == 'ossutil.exe'] == ['ossutil.exe']
 assert not any('admin-private' in n or n.endswith('.key') or 'account.dat' in n for n in z.namelist())
names=['OssUploader-'+version+'.exe','HuabioUploader-'+version+'.exe',zipname,'latest.json']
(out/'SHA256SUMS.txt').write_text(''.join(hashlib.sha256((out/name).read_bytes()).hexdigest()+'  '+name+'\n' for name in names))
print('Built and signed Oss Uploader '+version)
