#!/usr/bin/env python3
"""Verify durable traffic, ambiguous delivery and runtime ACKs on an isolated panel.
Creates test resources; never target production.
"""
import argparse
import contextlib
import http.client
import http.cookiejar
import http.server
import json
import os
from pathlib import Path
import socket
import socketserver
import sqlite3
import struct
import subprocess
import tempfile
import threading
import time
import urllib.parse
import urllib.request
from interop import Echo, free_port, receive, wait_port


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--panel-url', required=True)
    p.add_argument('--xrayr', type=Path, required=True)
    p.add_argument('--client', type=Path, required=True)
    args = p.parse_args()
    if not os.getenv('PANEL_TEST_ADMIN_PASSWORD'):
        p.error('PANEL_TEST_ADMIN_PASSWORD required')
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    csrf = ''
    def api(path, method='GET', data=None):
        req = urllib.request.Request(args.panel_url.rstrip('/')+'/api/admin'+path, data=None if data is None else json.dumps(data).encode(), method=method)
        req.add_header('Content-Type', 'application/json')
        if csrf: req.add_header('X-CSRF-Token', csrf)
        with opener.open(req, timeout=10) as response: return json.load(response)
    csrf = api('/login', 'POST', {'name': os.getenv('PANEL_TEST_ADMIN_NAME', 'admin'), 'password': os.environ['PANEL_TEST_ADMIN_PASSWORD']})['csrf_token']
    upstream = urllib.parse.urlsplit(args.panel_url)
    state = {'hold': True, 'first': None, 'first_bytes': 0, 'seen': {}, 'audit_hold': True, 'first_audit': None, 'first_audit_hits': 0, 'audit_seen': {}}
    gate_lock = threading.Lock()
    class Gate(http.server.BaseHTTPRequestHandler):
        def log_message(self, *_): pass
        def do_GET(self): self.forward()
        def do_POST(self): self.forward()
        def forward(self):
            body = self.rfile.read(int(self.headers.get('Content-Length', 0)))
            traffic = self.path == '/api/node/v1/traffic'
            audit = urllib.parse.urlsplit(self.path).path == '/mod_mu/users/detectlog'
            drop = False
            if traffic:
                data = json.loads(body)
                with gate_lock:
                    bid = data['batch_id']; state['seen'][bid] = state['seen'].get(bid, 0)+1
                    if state['hold']:
                        if state['first'] is not None:
                            self.send_response(503); self.end_headers(); return
                        state['first'] = bid
                        state['first_bytes'] = sum(v['u']+v['d'] for v in data['data'])
                        drop = True
            if audit:
                data = json.loads(body)
                with gate_lock:
                    for row in data['data']:
                        eid = row['event_id']; state['audit_seen'][eid] = state['audit_seen'].get(eid, 0)+1
                    if state['audit_hold']:
                        if state['first_audit'] is not None:
                            self.send_response(503); self.end_headers(); return
                        state['first_audit'] = data['data'][0]['event_id']
                        state['first_audit_hits'] = sum(row['count'] for row in data['data'])
                        drop = True
            client = (http.client.HTTPSConnection if upstream.scheme == 'https' else http.client.HTTPConnection)(upstream.hostname, upstream.port, timeout=10)
            try:
                headers = {k: v for k, v in self.headers.items() if k.lower() not in ('host', 'connection')}
                client.request(self.command, self.path, body or None, headers)
                response = client.getresponse(); raw = response.read()
                if drop:
                    if response.status != 200: raise RuntimeError('fixture upstream traffic rejected')
                    self.close_connection = True
                    return  # The panel committed; XrayR receives no ACK.
                self.send_response(response.status)
                for k, v in response.getheaders():
                    if k.lower() not in ('content-length', 'transfer-encoding', 'connection'): self.send_header(k, v)
                self.send_header('Content-Length', str(len(raw))); self.end_headers(); self.wfile.write(raw)
            finally: client.close()
    uid = nid = rid = None
    processes, logs = [], []
    with tempfile.TemporaryDirectory(prefix='reliability-interop-') as tmp, socketserver.ThreadingTCPServer(('127.0.0.1', 0), Echo) as echo, http.server.ThreadingHTTPServer(('127.0.0.1', 0), Gate) as gate:
        work = Path(tmp)
        threading.Thread(target=echo.serve_forever, daemon=True).start(); threading.Thread(target=gate.serve_forever, daemon=True).start()
        try:
            port = free_port()
            body = {'name': 'Reliability interop', 'address': '127.0.0.1', 'protocol': 'vless', 'enabled': True, 'traffic_rate': 1, 'settings': {'port': port, 'transport': 'tcp', 'security': 'none'}}
            nid = api('/nodes', 'POST', body)['id']; key = api(f'/nodes/{nid}')['api_key']
            uid = api('/users', 'POST', {'name': 'Reliability interop user', 'enabled': True, 'node_ids': [nid]})['id']
            rid = api('/detection/rules', 'POST', {'name': 'Reliability audit', 'match_type': 'ip', 'value': '127.0.0.1', 'action': 'log', 'enabled': True, 'node_id': nid})['id']
            (work/'config.yml').write_text(f'ApiHost: http://127.0.0.1:{gate.server_address[1]}\nApiKey: {key}\nNodeID: {nid}\nBackend:\n  ListenIP: 127.0.0.1\n  AllowPrivateIP: true\n  DisableSniffing: true\n  UpdatePeriodic: 1\n')
            def start_server():
                log = open(work/f'server-{len(logs)}.log', 'w+'); logs.append(log)
                process = subprocess.Popen([str(args.xrayr.resolve()), '-c', str(work/'config.yml')], stdout=log, stderr=subprocess.STDOUT)
                processes.append(process); wait_port(port, process); return process
            server = start_server()
            socks = free_port(); cfg = api(f'/users/{uid}/connections')['items'][0]['config']
            cfg['inbounds'] = [{'listen': '127.0.0.1', 'port': socks, 'protocol': 'socks', 'settings': {'auth': 'noauth'}}]
            (work/'client.json').write_text(json.dumps(cfg)); log = open(work/'client.log', 'w+'); logs.append(log)
            client = subprocess.Popen([str(args.client.resolve()), 'run', '-c', str(work/'client.json')], stdout=log, stderr=subprocess.STDOUT)
            processes.append(client); wait_port(socks, client)
            def probe():
                with socket.create_connection(('127.0.0.1', socks), 3) as s:
                    s.settimeout(3); s.sendall(b'\x05\x01\x00')
                    if receive(s, 2) != b'\x05\x00': raise RuntimeError('SOCKS negotiation failed')
                    s.sendall(b'\x05\x01\x00\x01'+socket.inet_aton('127.0.0.1')+struct.pack('!H', echo.server_address[1]))
                    if receive(s, 10)[1] != 0: raise RuntimeError('SOCKS connect failed')
                    data = b'persisted-traffic\n'*512; s.sendall(data)
                    if receive(s, len(data)) != data: raise RuntimeError('proxy payload mismatch')
            def await_value(fn, reason):
                for _ in range(100):
                    value = fn()
                    if value: return value
                    if server.poll() is not None: raise RuntimeError('node exited')
                    time.sleep(.1)
                raise RuntimeError(reason)
            def detail(): return api(f'/nodes/{nid}')['node']
            probe()
            await_value(lambda: state['first'] and (detail().get('runtime') or {}).get('pending_batches', 0) >= 1, 'ambiguous batch not retained')
            probe()
            await_value(lambda: (detail().get('runtime') or {}).get('pending_batches', 0) >= 2, 'offline traffic not staged')
            await_value(lambda: state['first_audit'] and (detail().get('audit_runtime') or {}).get('pending_events', 0) >= 2, 'audit events were not persisted while panel failed')
            received_hits = sum(row['count'] for row in api(f'/detection/logs?node_id={nid}&rule_id={rid}')['items'])
            charged = api('/users?q=Reliability%20interop%20user')['items'][0]
            charged_bytes = charged['upload']+charged['download']
            server.kill(); server.wait(); processes.remove(server)
            with sqlite3.connect(work/'data/traffic.db') as db:
                pending = db.execute('SELECT COALESCE(SUM(traffic_bytes),0) FROM batches').fetchone()[0]
                pending_hits = db.execute('SELECT COALESCE(SUM(hits),0) FROM audit_events').fetchone()[0]
            expected = charged_bytes+pending-state['first_bytes']
            expected_hits = received_hits+pending_hits-state['first_audit_hits']
            with gate_lock: state['hold'] = False; state['audit_hold'] = False
            server = start_server()
            def drained():
                d = detail(); r = d.get('runtime')
                audit_state = d.get('audit_runtime')
                return audit_state and audit_state['pending_events'] == 0 and r and r['pending_batches'] == 0 and r['listener_ready'] and r['applied_config_revision'] == d['desired_config_revision'] and r['applied_rules_revision'] == d['desired_rules_revision']
            await_value(drained, 'restarted node did not drain recovered batches or ACK revisions')
            charged = api('/users?q=Reliability%20interop%20user')['items'][0]
            if charged['upload']+charged['download'] != expected: raise RuntimeError('recovered traffic lost or double-billed')
            if state['seen'].get(state['first'], 0) < 2: raise RuntimeError('ambiguous batch ID was not reused')
            received_hits = sum(row['count'] for row in api(f'/detection/logs?node_id={nid}&rule_id={rid}')['items'])
            if received_hits != expected_hits: raise RuntimeError('recovered audit events lost or duplicated')
            if state['audit_seen'].get(state['first_audit'], 0) < 2: raise RuntimeError('audit event identity changed after recovery')
            # A bind failure must show old applied revision and degraded service.
            original_revision = detail()['runtime']['applied_config_revision']
            body['settings']['port'] = echo.server_address[1]
            api(f'/nodes/{nid}', 'PUT', body)
            def degraded():
                d = detail(); r = d.get('runtime')
                return r and r['last_error'] and r['applied_config_revision'] == original_revision and r['applied_config_revision'] != d['desired_config_revision']
            await_value(degraded, 'failed bind was falsely acknowledged')
            body['settings']['port'] = port; api(f'/nodes/{nid}', 'PUT', body)
            await_value(lambda: drained() and detail()['runtime']['state'] == 'running', 'corrected node configuration did not recover')
            probe()
            print('PASS durability: traffic/audit lost ACK, offline staging, SIGKILL/restart, stable identities, no duplicate billing/hits and applied-version failure/recovery', flush=True)
        except Exception:
            for log in logs:
                log.flush(); log.seek(0); print(Path(log.name).name+': '+log.read()[-2500:])
            raise
        finally:
            for process in reversed(processes):
                process.terminate()
                try: process.wait(10)
                except subprocess.TimeoutExpired: process.kill(); process.wait()
            for log in logs: log.close()
            if rid is not None:
                with contextlib.suppress(Exception): api(f'/detection/rules/{rid}', 'DELETE')
            if uid is not None:
                with contextlib.suppress(Exception): api(f'/users/{uid}', 'DELETE')
            if nid is not None:
                with contextlib.suppress(Exception): api(f'/nodes/{nid}', 'DELETE')
            echo.shutdown(); gate.shutdown()

if __name__ == '__main__': main()
