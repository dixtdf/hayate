"""Download the pinned OpenWrt host tools with bounded, retryable ranges."""
import concurrent.futures
import hashlib
from pathlib import Path
import subprocess
import sys
import tempfile

URL = 'https://downloads.openwrt.org/releases/25.12.0/targets/x86/64/openwrt-imagebuilder-25.12.0-x86-64.Linux-x86_64.tar.zst'
SIZE = 42676630
SHA = '9e37b624ee695cd19606ae9f1f4a34bdf5146e352289babe815c32d896035104'
STEP = 1024*1024

def fetch(start):
    end = min(start+STEP, SIZE)-1
    dest = folder/str(start)
    for i in range(4):
        result = subprocess.run(['curl','-fsSL','--http1.1','--connect-timeout','12','--max-time','55',
                                 '-r',f'{start}-{end}',URL,'-o',dest])
        if not result.returncode and dest.stat().st_size == end-start+1:
            return dest.read_bytes()
    raise RuntimeError(f'Download failed at {start}')

with tempfile.TemporaryDirectory() as work:
    folder = Path(work)
    with concurrent.futures.ThreadPoolExecutor(8) as pool:
        data = b''.join(pool.map(fetch, range(0,SIZE,STEP)))
    if hashlib.sha256(data).hexdigest()!=SHA:
        raise SystemExit('OpenWrt SDK checksum mismatch')
    Path(sys.argv[1]).write_bytes(data)
