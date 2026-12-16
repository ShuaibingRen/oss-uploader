"""Verify the real Pages endpoint after deployment, including the old-client alias."""
from pathlib import Path
import hashlib,json,subprocess,sys,tempfile,time,urllib.request,os
root=Path(__file__).resolve().parents[1]
base=sys.argv[1].rstrip('/')+'/updates/'
expected=sys.argv[2]
local=json.loads((root/'.build/release/latest.json').read_text())
for attempt in range(12):
 try:
  with urllib.request.urlopen(base+'latest.json',timeout=30) as r:doc=json.load(r)
  if doc==local and doc['version']==expected:break
 except Exception:
  if attempt==11:raise
 time.sleep(10)
else:raise RuntimeError('Pages has not published the expected signed manifest')
for product in ['OssUploader','HuabioUploader']:
 with urllib.request.urlopen(base+product+'-'+expected+'.exe',timeout=90) as r:data=r.read()
 assert data[:2]==b'MZ' and hashlib.sha256(data).hexdigest()==doc['sha256'],'Online executable mismatch'
with tempfile.TemporaryDirectory() as directory:
 p=Path(directory)
 (p/'message').write_bytes(('HuabioUploader/windows-amd64\n'+expected+'\n'+doc['sha256']+'\n').encode())
 (p/'signature').write_bytes(bytes.fromhex(doc['signature']))
 # Standard Ed25519 SubjectPublicKeyInfo DER, encoded without third-party Python dependencies.
 import base64
 der=bytes.fromhex('302a300506032b6570032100')+bytes.fromhex((root/'src/signing.pub').read_text().strip())
 (p/'public.pem').write_text('-----BEGIN PUBLIC KEY-----\n'+base64.b64encode(der).decode()+'\n-----END PUBLIC KEY-----\n')
 subprocess.run(['openssl','pkeyutl','-verify','-rawin','-pubin','-inkey',str(p/'public.pem'),'-in',str(p/'message'),'-sigfile',str(p/'signature')],check=True)
print('Live Pages update and legacy-client compatibility verified for '+expected)

env=os.environ.copy()
env.update(OSS_UPLOADER_LIVE_UPDATE_URL=base,OSS_UPLOADER_LIVE_VERSION=expected,GOFLAGS='-buildvcs=false')
subprocess.run(['go','test','-count=1','-v','-run','^TestLiveHTTPSUpdate$','-timeout','180s','.'],cwd=root/'src',env=env,check=True)
print('Legacy Go updater compatibility verified for live version '+expected)
with urllib.request.urlopen(base.removesuffix('updates/'),timeout=30) as response:page=response.read().decode()
assert 'updates/OssUploader-'+expected+'.exe' in page and '下载完整安装包' in page, 'Live download page missing release links'
print('Browser download page verified for '+expected)
