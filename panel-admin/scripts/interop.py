#!/usr/bin/env python3
"""Exercise an isolated test panel with the current XrayR and Xray client.
Creates and soft-deletes test nodes/users. Never point this at production.
Requires PANEL_TEST_ADMIN_PASSWORD, XrayR / xray binaries and openssl.
"""
import argparse
import contextlib
import http.cookiejar
import json
import os
from pathlib import Path
import socket
import socketserver
import struct
import subprocess
import tempfile
import threading
import time
import urllib.request


def free_port():
    with socket.socket() as s:
        s.bind(('127.0.0.1', 0))
        return s.getsockname()[1]


def wait_port(port, process):
    for _ in range(100):
        if process.poll() is not None:
            raise RuntimeError('Xray process exited; inspect temporary test logs')
        try:
            with socket.create_connection(('127.0.0.1', port), 0.2):
                return
        except OSError:
            time.sleep(0.1)
    raise RuntimeError('Xray listener did not become ready')


def receive(s, count):
    result = b''
    while len(result) < count:
        chunk = s.recv(count - len(result))
        if not chunk:
            raise RuntimeError('unexpected end of proxy stream')
        result += chunk
    return result


class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        while True:
            data = self.request.recv(65536)
            if not data:
                return
            self.request.sendall(data)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--panel-url', required=True)
    parser.add_argument('--xrayr', required=True, type=Path)
    parser.add_argument('--client', required=True, type=Path)
    args = parser.parse_args()
    if 'PANEL_TEST_ADMIN_PASSWORD' not in os.environ:
        parser.error('PANEL_TEST_ADMIN_PASSWORD is required; use an isolated test panel')
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    csrf = ''

    def api(path, method='GET', data=None):
        request = urllib.request.Request(args.panel_url.rstrip('/') + '/api/admin' + path, method=method,
            data=json.dumps(data).encode() if data is not None else None,
            headers={'Content-Type': 'application/json', 'X-CSRF-Token': csrf})
        with opener.open(request, timeout=10) as response:
            return json.load(response)

    csrf = api('/login', 'POST', {'name': os.getenv('PANEL_TEST_ADMIN_NAME', 'admin'), 'password': os.environ['PANEL_TEST_ADMIN_PASSWORD']})['csrf_token']
    nodes, processes, logs = [], [], []
    user_id = None
    with tempfile.TemporaryDirectory(prefix='panel-interop-') as folder:
        work = Path(folder)
        try:
            cases = [('vmess', 'tcp', ''), ('vmess', 'ws', ''), ('vmess', 'grpc', ''), ('vmess', 'httpupgrade', ''), ('trojan', 'tcp', ''), ('ss2022', 'tcp', '2022-blake3-aes-128-gcm'), ('ss2022', 'tcp', '2022-blake3-aes-256-gcm')]
            config = ['Nodes:']
            for kind, transport, method in cases:
                port = free_port()
                settings = {'port': port, 'transport': transport, 'security': 'tls' if kind == 'trojan' else 'none', 'server_name': 'localhost', 'path': '/ray', 'service_name': 'panel-test', 'method': method}
                node_id = api('/nodes', 'POST', {'name': f'Interop {kind} {transport} {method}', 'address': '127.0.0.1', 'protocol': kind, 'enabled': True, 'traffic_rate': 1, 'settings': settings})['id']
                nodes.append((node_id, port))
                key = api(f'/nodes/{node_id}')['api_key']
                config += [f'  - ApiHost: {args.panel_url}', f'    ApiKey: {key}', f'    NodeID: {node_id}']
                if kind == 'trojan':
                    cert = work/'certs'/str(node_id)
                    cert.mkdir(parents=True)
                    subprocess.run(['openssl','req','-x509','-newkey','rsa:2048','-nodes','-keyout',str(cert/'privkey.pem'),'-out',str(cert/'fullchain.pem'),'-days','1','-subj','/CN=localhost','-addext','subjectAltName=DNS:localhost'], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            user_id = api('/users', 'POST', {'name': 'Interop test user', 'enabled': True, 'quota': 0, 'ip_limit': 2, 'node_ids': [i for i, _ in nodes]})['id']
            config += ['Backend:', '  ListenIP: 127.0.0.1', '  AllowPrivateIP: true', '  UpdatePeriodic: 1']
            (work/'config.yml').write_text('\n'.join(config)+'\n')
            server_log = open(work/'server.log', 'w+');logs.append(server_log)
            server = subprocess.Popen([str(args.xrayr.resolve()), '-c', str(work/'config.yml')], cwd=work, stdout=server_log, stderr=subprocess.STDOUT)
            processes.append(server)
            for _, port in nodes:
                wait_port(port, server)
            clients = api(f'/users/{user_id}/connections')['items']
            with socketserver.ThreadingTCPServer(('127.0.0.1', 0), Echo) as echo:
                threading.Thread(target=echo.serve_forever, daemon=True).start()
                for i, item in enumerate(clients):
                    socks = free_port()
                    client_config = item['config']
                    # Self-signed certificate is trusted only in this test process.
                    stream = client_config['outbounds'][0]['streamSettings']
                    if stream.get('security') == 'tls':
                        stream['tlsSettings']['certificates'] = [{'certificateFile':str(work/'certs'/str(item['node_id'])/'fullchain.pem'),'usage':'verify'}]
                    client_config['inbounds'] = [{'listen':'127.0.0.1','port':socks,'protocol':'socks','settings':{'auth':'noauth','udp':False}}]
                    cfgfile = work/f'client-{i}.json';cfgfile.write_text(json.dumps(client_config))
                    log = open(work/f'client-{i}.log', 'w+');logs.append(log)
                    client = subprocess.Popen([str(args.client.resolve()), 'run', '-c', str(cfgfile)], stdout=log, stderr=subprocess.STDOUT)
                    processes.append(client)
                    wait_port(socks, client)
                    with socket.create_connection(('127.0.0.1', socks), 5) as tunnel:
                        tunnel.settimeout(10)
                        tunnel.sendall(b'\x05\x01\x00')
                        if receive(tunnel, 2) != b'\x05\x00':
                            raise RuntimeError('SOCKS authentication negotiation failed')
                        tunnel.sendall(b'\x05\x01\x00\x01'+socket.inet_aton('127.0.0.1')+struct.pack('!H', echo.server_address[1]))
                        reply = receive(tunnel, 4)
                        if reply[1] != 0 or reply[3] != 1:
                            raise RuntimeError('SOCKS connect rejected')
                        receive(tunnel, 6)
                        payload = b'panel-admin-integration\n'*1024
                        tunnel.sendall(payload)
                        if receive(tunnel, len(payload)) != payload:
                            raise RuntimeError('forwarded data mismatch')
                    client.terminate();client.wait(10);processes.remove(client)
                    print('PASS', item['name'], flush=True)
                echo.shutdown()
            for _ in range(50):
                row = api('/users?q=Interop%20test%20user')['items'][0]
                reported = [api(f'/nodes/{node_id}')['node'] for node_id, _ in nodes]
                if row['upload'] > 0 and row['download'] > 0 and all(n['upload'] > 0 and n['download'] > 0 for n in reported):
                    break
                time.sleep(0.2)
            else:
                raise RuntimeError('XrayR did not report traffic to panel')
            print('PASS traffic reporting for all nodes', flush=True)
            node_id, port = nodes[0]
            api(f'/nodes/{node_id}/status', 'POST', {'enabled':False})
            for _ in range(60):
                try:
                    with socket.create_connection(('127.0.0.1',port),0.2): pass
                except OSError: break
                time.sleep(0.2)
            else: raise RuntimeError('XrayR did not pause the disabled node')
            api(f'/nodes/{node_id}/status', 'POST', {'enabled':True})
            wait_port(port, server)
            print('PASS node pause and resume', flush=True)
        except Exception:
            # Never print configuration files or URL query strings with keys.
            for log in logs:
                log.flush(); log.seek(0)
                text = log.read()
                print(Path(log.name).name + ': ' + text[-5000:])
            print('Interop failed; process logs shown above; configuration files are not printed.')
            raise
        finally:
            for process in reversed(processes):
                process.terminate()
                try:
                    process.wait(10)
                except subprocess.TimeoutExpired:
                    process.kill();process.wait()
            for log in logs:
                log.close()
            if user_id is not None:
                with contextlib.suppress(Exception):
                    api(f'/users/{user_id}', 'DELETE')
            for node_id, _ in nodes:
                with contextlib.suppress(Exception):
                    api(f'/nodes/{node_id}', 'DELETE')


if __name__ == '__main__':
    main()
