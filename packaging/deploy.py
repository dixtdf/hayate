"""Assemble the offline Compose bundle from docker buildx single-platform exports."""
from hashlib import sha256
from pathlib import Path
from zipfile import ZIP_DEFLATED, ZipFile
import re

root = Path(__file__).resolve().parents[1]
out = root / 'out'


def package():
    version_go = (root / 'internal/protocol/types.go').read_text(encoding='utf-8')
    version = re.search(r'^const Version = "([0-9.]+)"$', version_go, re.M)[1]
    docs = (root / 'README.md').read_text(encoding='utf-8')
    instructions = docs[docs.index('使用本地验收产物时'):docs.index('## 接入 OpenWrt')]
    files = {
        'docker-compose.yml': (root / 'docker-compose.yml').read_bytes().replace(b'\r\n', b'\n'),
        'DEPLOY.md': f'# Hayate {version}\n\n{instructions}'.encode(),
    }
    for arch in ('amd64', 'arm64'):
        name = f'hayate-docker-{arch}.tar'
        files[name] = (out / name).read_bytes()
    checksums = ''.join(f'{sha256(data).hexdigest()}  {name}\n' for name, data in files.items())
    files['SHA256SUMS'] = checksums.encode()
    bundle = out / f'hayate-deploy-{version}.zip'
    with ZipFile(bundle, 'w', compression=ZIP_DEFLATED, compresslevel=2) as archive:
        for name, data in files.items():
            archive.writestr(name, data)
    with ZipFile(bundle) as archive:
        for line in archive.read('SHA256SUMS').decode().splitlines():
            expected, name = line.split('  ')
            if sha256(archive.read(name)).hexdigest() != expected:
                raise ValueError(f'Checksum failed for {name}')
    print(bundle)


if __name__ == '__main__':
    package()
