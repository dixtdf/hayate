"""Package prebuilt static Hayate binaries. No key generation or trust overrides."""
import argparse
import hashlib
import io
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parent
REFERENCE = ROOT / 'frp-admin.pub'
# Shared by frp-admin and Hayate. SHA-256 of SubjectPublicKeyInfo.
PIN = '4ef2852cf0c7993d1c07e92ebfa46f5cdc2d9d748e49b7bf17e270a55a387a14'
ARCHES = {'x86_64': 'amd64', 'aarch64_generic': 'arm64', 'aarch64_cortex-a53': 'arm64',
          'aarch64_cortex-a72': 'arm64', 'aarch64_cortex-a76': 'arm64',
          'aarch64_armv8-a': 'arm64', 'aarch64_cortex-a55': 'arm64',
          'mipsel_24kc': 'mipsle', 'mips_24kc': 'mips', 'arm_cortex-a7_neon-vfpv4': 'arm'}
VERSION = '0.1.0-r1'

def fingerprint(path, public):
    flags = ['-pubin'] if public else ['-passin', 'pass:']
    der = subprocess.check_output(['openssl', 'pkey', *flags, '-in', str(path),
                                   '-pubout', '-outform', 'DER'], stdin=subprocess.DEVNULL)
    return hashlib.sha256(der).hexdigest()

def verify(private):
    if fingerprint(REFERENCE, True) != PIN:
        raise SystemExit('frp-admin reference fingerprint mismatch')
    if not private or not Path(private).is_file():
        raise SystemExit('Missing FRP_ADMIN_APK_KEY_FILE. Refusing APK build.')
    if fingerprint(private, False) != PIN:
        raise SystemExit('Key does not match shared frp-admin identity. Refusing APK build.')

def archive(files):
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode='w:gz', format=tarfile.GNU_FORMAT) as tar:
        # opkg extracts in entry order and does not create missing parents.
        dirs = {p.as_posix() for name in files for p in Path(name).parents if p != Path('.')}
        for directory in sorted(dirs):
            entry = tarfile.TarInfo('./' + directory + '/')
            entry.type = tarfile.DIRTYPE
            entry.mode = 0o755
            tar.addfile(entry)
        for name, (payload, mode) in sorted(files.items()):
            info = tarfile.TarInfo('./' + name)
            info.mode = mode
            info.size = len(payload)
            tar.addfile(info, io.BytesIO(payload))
    return buf.getvalue()

def files_for(gui, binary):
    src = ROOT / ('luci' if gui else 'agent')
    files = {}
    for path in src.rglob('*'):
        if path.is_file():
            rel = path.relative_to(src).as_posix()
            executable = rel.startswith(('usr/libexec/', 'etc/init.d/'))
            files[rel] = (path.read_bytes().replace(b'\r\n', b'\n'), 0o755 if executable else 0o644)
    if gui:
        data = ROOT.parent / 'internal/catalog/cnspeed_nodes.json'
        files['www/luci-static/resources/hayate/nodes.json'] = (data.read_bytes(), 0o644)
    else:
        files['usr/bin/hayate-agent'] = (binary.read_bytes(), 0o755)
    return files

def scripts(gui):
    head = '#!/bin/sh\n[ -z "$IPKG_INSTROOT" ] || exit 0\n'
    post = head + ('rm -f /tmp/luci-indexcache*\n/etc/init.d/rpcd restart\n' if gui else
                   '/etc/init.d/hayate enable\n/etc/init.d/hayate start\n')
    pre = head if gui else head + '/etc/init.d/hayate stop || true\n/etc/init.d/hayate disable || true\n'
    return {'postinst': (post.encode(), 0o755), 'prerm': ((pre+'exit 0\n').encode(), 0o755)}

def pack_ipk(dest, name, arch, deps, files, gui):
    ctl = (f'Package: {name}\nVersion: {VERSION}\nArchitecture: {arch}\nSection: net\n'
           f'Maintainer: dixtdf\nDescription: Hayate network measurement\n')
    if deps:
        ctl += 'Depends: ' + ', '.join(deps) + '\n'
    meta = scripts(gui)
    meta['control'] = (ctl.encode(), 0o644)
    if not gui:
        meta['conffiles'] = (b'/etc/config/hayate\n', 0o644)
    payload = {'debian-binary': (b'2.0\n', 0o644),
               'control.tar.gz': (archive(meta), 0o644), 'data.tar.gz': (archive(files), 0o644)}
    # opkg expects debian-binary first.
    with tarfile.open(dest, 'w:gz', format=tarfile.GNU_FORMAT) as tar:
        for entry, (body, mode) in payload.items():
            obj = tarfile.TarInfo('./' + entry)
            obj.size, obj.mode = len(body), mode
            tar.addfile(obj, io.BytesIO(body))

def pack_apk(dest, name, arch, deps, files, gui, private, tool):
    verify(private)
    with tempfile.TemporaryDirectory() as work:
        tmp = Path(work)
        root = tmp/'root'
        trusted = tmp/'keys'
        trusted.mkdir()
        shutil.copyfile(REFERENCE, trusted/'frp-admin.pem')
        if not gui:
            conf = 'etc/config/hayate'
            digest = hashlib.sha256(files[conf][0]).hexdigest()
            files['lib/apk/packages/hayate-agent.conffiles'] = (f'/{conf}\n'.encode(), 0o644)
            files['lib/apk/packages/hayate-agent.conffiles_static'] = (f'/{conf} {digest}\n'.encode(), 0o644)
        for path, (body, mode) in files.items():
            target = root/path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(body)
            target.chmod(mode)
        meta = dict(name=name, version=VERSION, arch=arch, origin=name, maintainer='dixtdf',
                    description='Hayate network measurement', depends=' '.join(deps))
        args = []
        for field, value in meta.items():
            if value:
                args.extend(['--info', field+':'+value])
        for path, (body, mode) in scripts(gui).items():
            (tmp/path).write_bytes(body)
            (tmp/path).chmod(mode)
        for event, path in [('post-install','postinst'), ('post-upgrade','postinst'), ('pre-deinstall','prerm')]:
            args.extend(['--script', event+':'+str(tmp/path)])
        output = tmp/dest.name
        subprocess.run([tool, 'mkpkg', *args, '--files', root, '--sign', private, '--output', output], check=True)
        subprocess.run([tool, 'verify', '--keys-dir', trusted, output], check=True)
        shutil.copyfile(output, dest)

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('kind', choices=['ipk','apk','check-key'])
    parser.add_argument('--arch', choices=ARCHES, default='x86_64')
    parser.add_argument('--output', type=Path, default=Path('out'))
    parser.add_argument('--bin', type=Path)
    args = parser.parse_args()
    private = os.environ.get('OPENWRT_APK_KEY_FILE') or os.environ.get('FRP_ADMIN_APK_KEY_FILE')
    if args.kind != 'ipk':
        verify(private)
        if args.kind == 'check-key':
            print('Matched frp-admin signing key')
            return
        if not hasattr(os, 'geteuid') or os.geteuid() != 0:
            raise SystemExit('Run packaging under fakeroot for root ownership')
    arch = ARCHES[args.arch]
    binary = args.bin or args.output / 'bin' / ('hayate-agent-'+arch)
    if not args.bin:
        binary.parent.mkdir(parents=True,exist_ok=True)
        env = dict(os.environ, GOOS='linux', GOARCH=arch, CGO_ENABLED='0', GOMIPS='softfloat', GOARM='7')
        subprocess.run(['go','build','-trimpath','-ldflags=-s -w','-o',binary,'./cmd/hayate-agent'],env=env,check=True)
    if binary.read_bytes()[:4] != b'\x7fELF':
        raise SystemExit('A Linux ELF agent is required')
    folder = args.output / args.kind / args.arch
    folder.mkdir(parents=True, exist_ok=True)
    for gui in [False, True]:
        files = files_for(gui, binary)
        if not gui:
            platform = f'{args.arch} {args.kind} {VERSION}\n'
            files['usr/share/hayate/platform'] = (platform.encode(), 0o644)
        else:
            files['usr/share/hayate/luci.version'] = ((VERSION+'\n').encode(), 0o644)
        name = 'luci-app-hayate' if gui else 'hayate-agent'
        deps = ['hayate-agent','luci-base','rpcd','jshn'] if gui else []
        if args.kind == 'ipk':
            dest = folder/f'{name}_{VERSION}_{args.arch}.ipk'
            pack_ipk(dest,name,args.arch,deps,files,gui)
        else:
            dest = folder/f'{name}-{VERSION}.apk'
            pack_apk(dest,name,args.arch,deps,files,gui,private,os.environ.get('APK_TOOL','apk'))
        print(dest)

if __name__ == '__main__':
    main()
