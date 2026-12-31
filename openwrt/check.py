"""Offline checks for the packaged IPK payloads and the negative APK signing path."""
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
from unittest.mock import patch
sys.path.insert(0,str(Path(__file__).resolve().parent))
from package import ARCHES, ROOT, REFERENCE, PIN, fingerprint, verify

def unpack(source):
    with tarfile.open(fileobj=io.BytesIO(source), mode='r:gz') as tar:
        parents = {'.'}
        for entry in tar.getmembers():
            path = Path(entry.name)
            assert path.parent.as_posix() in parents, f'missing parent for {entry.name}'
            if entry.isdir():
                parents.add(path.as_posix())
        return {member.name.removeprefix('./'): (tar.extractfile(member).read(), member.mode)
                for member in tar.getmembers() if member.isfile()}

def main():
    folders = [p for p in Path(sys.argv[1]).iterdir() if p.is_dir()]
    assert folders
    for folder in folders:
        assert folder.name in ARCHES
        files = sorted(folder.glob('*.ipk'))
        assert len(files)==2
        for pkg in files:
            parts = unpack(pkg.read_bytes())
            assert list(parts)==['debian-binary','control.tar.gz','data.tar.gz']
            assert parts['debian-binary'][0] == b'2.0\n'
            ctl = unpack(parts['control.tar.gz'][0])
            assert ctl['postinst'][1]==0o755 and ctl['prerm'][1]==0o755
            assert 'Architecture: '+folder.name in ctl['control'][0].decode()
            data = unpack(parts['data.tar.gz'][0])
            if pkg.name.startswith('luci'):
                assert b'Depends: hayate-agent, luci-base, rpcd, jshn' in ctl['control'][0]
                assert data['usr/libexec/rpcd/hayate'][1]==0o755
                assert len(json.loads(data['www/luci-static/resources/hayate/nodes.json'][0]))==596
                for path, (content, mode) in data.items():
                    if path.endswith('.json'):
                        json.loads(content)
            else:
                assert ctl['conffiles'][0].strip()==b'/etc/config/hayate'
                assert b'/etc/init.d/hayate start\n' in ctl['postinst'][0]
                assert data['etc/init.d/hayate'][1]==0o755
                agent, mode = data['usr/bin/hayate-agent']
                assert mode==0o755 and agent[:4]==b'\x7fELF'
                endian = 'little' if agent[5]==1 else 'big'
                arch = ARCHES[folder.name]
                assert int.from_bytes(agent[18:20],endian)=={'amd64':62,'arm64':183,'arm':40,'mips':8,'mipsle':8}[arch]
                assert (endian=='big')==(arch=='mips')
        print('IPK OK',folder.name)
    assert fingerprint(REFERENCE,True)==PIN
    env = os.environ.copy()
    env.pop('FRP_ADMIN_APK_KEY_FILE',None)
    env.pop('OPENWRT_APK_KEY_FILE',None)
    r = subprocess.run([sys.executable,ROOT/'package.py','apk'],env=env,capture_output=True)
    assert r.returncode!=0 and b'Missing FRP_ADMIN_APK_KEY_FILE' in r.stderr
    # Test the rejection branches without generating or reading any private key.
    for values, expected in [(['0'*64], 'reference fingerprint mismatch'),
                             ([PIN, '0'*64], 'Key does not match')]:
        with patch('package.fingerprint', side_effect=values):
            try:
                verify(REFERENCE)
            except SystemExit as error:
                assert expected in str(error)
            else:
                raise AssertionError('Mismatched fingerprint accepted')
    print('APK lock OK')

if __name__=='__main__':
    main()
