"""Build signed OpenWrt bundles, explicitly publish them, and verify anonymous downloads."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess as sp
import sys
import tempfile
import zipfile
from urllib.parse import urlparse

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0,str(ROOT/'openwrt'))
from package import ARCHES, VERSION, REFERENCE, verify
ORIGIN = os.getenv('RELEASEHUB_URL','https://unraid.111808.xyz:8098').rstrip('/')
SLUG = 'hayate'
OUT = ROOT/'out'
DIST = OUT/'releasehub'
VER = re.search(r'const Version = "([0-9.]+)"',(ROOT/'internal/protocol/types.go').read_text(encoding='utf-8'))[1]
NOTES = (ROOT/'RELEASE.md').read_text(encoding='utf-8').strip()
assert VERSION.startswith(VER+'-r') and VER in NOTES
if urlparse(ORIGIN).scheme!='https' or urlparse(ORIGIN).path or urlparse(ORIGIN).username:
    raise SystemExit('HTTPS origin required')

def sha(data):
    return hashlib.sha256(data).hexdigest()

def request(path,*args,raw=False):
    if not path.startswith('/api/') or '\\' in path:
        raise ValueError('Invalid download path')
    with tempfile.TemporaryDirectory() as work:
        result=Path(work)/'response'
        cmd=['curl','-sS','--connect-timeout','15','--max-time','360','--retry','2','--retry-delay','2','-o',str(result),'-w','%{http_code}',*args,ORIGIN+path]
        status=int(sp.check_output(cmd))
        data=result.read_bytes()
        if raw and status==200:
            return data
        if status not in (200,201):
            raise SystemExit(f'HTTP {status}: '+data[:500].decode('utf-8','replace'))
        return json.loads(data.decode('utf-8'))

def build():
    key=os.environ.get('OPENWRT_APK_KEY_FILE')
    verify(key)
    DIST.mkdir(exist_ok=True,parents=True)
    for arch in ARCHES:
        for fmt in ('ipk','apk'):
            folder=OUT/fmt/arch
            entries={}
            for role in ('hayate-agent','luci-app-hayate'):
                filename=f'{role}_{VERSION}_{arch}.ipk' if fmt=='ipk' else f'{role}-{VERSION}.apk'
                entries[role+'.'+fmt]=(folder/filename).read_bytes()
            info=dict(arch=arch,version=VER,format=fmt,files={n:sha(b) for n,b in entries.items()})
            raw=json.dumps(info,sort_keys=True,separators=(',',':')).encode()
            name=DIST/f'hayate-{arch}-{fmt}.zip'
            # Avoid generating a new signature when re-publishing identical packages.
            if name.exists():
                with zipfile.ZipFile(name) as prev:
                    if prev.read('manifest.json')==raw and all(prev.read(n)==b for n,b in entries.items()):
                        continue
            signature=sp.check_output(['openssl','dgst','-sha256','-sign',key],input=raw)
            with zipfile.ZipFile(name,'w') as z:
                z.writestr('manifest.json',raw)
                z.writestr('manifest.sig',signature)
                for n,b in entries.items():
                    z.writestr(n,b)
    print('Signed',len(ARCHES)*2,'bundles')

def collect():
    files=[]
    for arch in ARCHES:
        for fmt in ('ipk','apk'):
            name=DIST/f'hayate-{arch}-{fmt}.zip'
            with zipfile.ZipFile(name) as z, tempfile.TemporaryDirectory() as tmp:
                raw=z.read('manifest.json')
                sig=Path(tmp)/'sig'
                sig.write_bytes(z.read('manifest.sig'))
                sp.run(['openssl','dgst','-sha256','-verify',REFERENCE,'-signature',sig],input=raw,stdout=sp.DEVNULL,check=True)
                m=json.loads(raw)
                if (m['arch'],m['format'],m['version'])!=(arch,fmt,VER) or len(m['files'])!=2:
                    raise ValueError('Wrong bundle '+str(name))
                for role in ('hayate-agent','luci-app-hayate'):
                    n=role+'.'+fmt
                    if sha(z.read(n))!=m['files'][n]:
                        raise ValueError(n)
            files.append((name,dict(os='openwrt',arch=arch,package='zip',variant=fmt)))
    files.append((REFERENCE,dict(os='openwrt',arch='all',package='pub',variant='signing')))
    # Never publish the LAN-specific compose configuration and instructions.
    public = DIST/f'hayate-deploy-{VER}.zip'
    with zipfile.ZipFile(OUT/public.name) as src:
        contents={n:src.read(n) for n in ('hayate-docker-amd64.tar','hayate-docker-arm64.tar')}
        compose=src.read('docker-compose.yml').decode('utf-8')
        compose=re.sub(r'HAYATE_BIND:-[0-9.]+','HAYATE_BIND:-127.0.0.1',compose)
        contents['docker-compose.yml']=compose.encode()
        contents['DEPLOY.md']=('按主机架构选择一份镜像执行 docker load -i hayate-docker-amd64.tar 或 docker load -i hayate-docker-arm64.tar。\n'
                              '默认仅发布到本机。如需内网访问，请在 .env 设置 HAYATE_BIND 为服务器内网 IPv4，然后执行 docker compose up -d --no-build --pull never。\n').encode()
    contents['SHA256SUMS']=''.join(f'{sha(data)}  {n}\n' for n,data in contents.items()).encode()
    with zipfile.ZipFile(public,'w') as archive:
        for n,b in contents.items():
            archive.writestr(zipfile.ZipInfo(n),b)
    files.append((public,dict(os='linux',arch='multi',package='zip',variant='docker')))
    return files

def publish(files):
    args=['--form-string',f'version={VER}','--form-string','channel=stable','--form-string','publish=true','--form-string','overwrite=true','--form-string','mode=merge','--form-string','notes='+NOTES,'--form-string','metadata='+json.dumps([m for _,m in files])]
    for f,_ in files:
        args+=['-F','files=@'+f.as_posix()]
    r=request('/api/v1/apps/'+SLUG+'/publish',*args)
    if not r['published'] or r['channel']!='stable' or r['release']['version']!=VER:
        raise SystemExit('Channel not published')
    print(VER,'revision',r['release']['revision'],'changed',r['changed'])
    (OUT/'publish.json').write_text(json.dumps(r,ensure_ascii=False,indent=2),encoding='utf-8')

def check(files):
    for file,metadata in files:
        def query(**local):
            payload=dict(**metadata,channel='stable',**local)
            return request('/api/v1/apps/'+SLUG+'/update-check','-H','Content-Type: application/json','--data-binary',json.dumps(payload))
        r=query()
        a=r['artifact']
        if not r['update_available'] or a['filename']!=file.name or r['version']!=VER or r['notes'].strip()!=NOTES:
            raise ValueError('Check failed '+file.name)
        data=request(a['download_url'],raw=True)
        if len(data)!=a['size'] or sha(data)!=a['sha256'] or data!=file.read_bytes():
            raise ValueError('Download mismatch '+file.name)
        if metadata['arch']=='x86_64':
            same=query(version=VER,sha256=a['sha256'])
            changed=query(version=VER,sha256='0'*64)
            if same['update_available'] or same['reason']!='up_to_date' or not changed['update_available'] or changed['reason']!='content_changed':
                raise ValueError('Content change detection failed')
        print('Verified',file.name,a['size'],flush=True)

if __name__=='__main__':
    p=argparse.ArgumentParser()
    p.add_argument('action',choices=['bundle','publish','verify'])
    args=p.parse_args()
    if args.action=='bundle':
        build()
    else:
        files=collect()
        if args.action=='publish':
            publish(files)
        check(files)
