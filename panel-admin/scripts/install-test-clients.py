#!/usr/bin/env python3
"""Install pinned official Linux amd64 clients for subscription regression tests."""
import argparse
import gzip
import hashlib
import io
import os
from pathlib import Path
import platform
import tarfile
import urllib.request
import zipfile

# Release asset digests published by each upstream repository. Upgrade version
# and digest together, then run both parser and real TCP/UDP compatibility tests.
ASSETS = [
    ('PANEL_TEST_MIHOMO', 'mihomo',
     'https://github.com/MetaCubeX/mihomo/releases/download/v1.19.33/mihomo-linux-amd64-v1-v1.19.33.gz',
     '8ec92e7b2fdc6b853ba00156bab7e4e965c8b0d843b8c4ac8ab98795f02ad524', 'gz'),
    ('PANEL_TEST_SINGBOX', 'sing-box',
     'https://github.com/SagerNet/sing-box/releases/download/v1.14.4/sing-box-1.14.4-linux-amd64.tar.gz',
     '699a1b510aa4396b2176d32d1181920399ebf1e267835da6f3b598d0f7c24968', 'tar'),
    ('PANEL_TEST_V2RAY', 'v2ray',
     'https://github.com/v2fly/v2ray-core/releases/download/v5.53.0/v2ray-linux-64.zip',
     '6bbb8aee65a57d0b12599b4b7c842b3ad0daca4436e661d94015c447cb31b4fa', 'zip'),
]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('directory', type=Path)
    args = parser.parse_args()
    if platform.system() != 'Linux' or platform.machine() not in ('x86_64', 'amd64'):
        parser.error('these fixtures require Linux amd64')
    directory = args.directory.resolve()
    directory.mkdir(parents=True, exist_ok=True)
    variables = []
    for variable, name, url, digest, archive in ASSETS:
        with urllib.request.urlopen(url, timeout=60) as response:
            data = response.read(200 * 1024 * 1024 + 1)
        if len(data) > 200 * 1024 * 1024 or hashlib.sha256(data).hexdigest() != digest:
            raise RuntimeError(f'upstream asset checksum mismatch: {name}')
        if archive == 'gz':
            binary = gzip.decompress(data)
        elif archive == 'zip':
            with zipfile.ZipFile(io.BytesIO(data)) as source:
                binary = source.read(name)
        else:
            with tarfile.open(fileobj=io.BytesIO(data), mode='r:gz') as source:
                members = [m for m in source.getmembers() if m.isfile() and Path(m.name).name == name]
                if len(members) != 1:
                    raise RuntimeError('ambiguous binary in upstream archive')
                binary = source.extractfile(members[0]).read()
        path = directory / name
        path.write_bytes(binary)
        path.chmod(0o755)
        variables.append(f'{variable}={path}\n')
        print(f'Installed SHA256-verified {name}')
    if os.getenv('GITHUB_ENV'):
        with open(os.environ['GITHUB_ENV'], 'a') as output:
            output.writelines(variables)
    else:
        print(''.join(variables), end='')


if __name__ == '__main__':
    main()
