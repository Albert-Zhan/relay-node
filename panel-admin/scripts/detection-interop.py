#!/usr/bin/env python3
"""Test destination rules with real XrayR/Xray traffic on an isolated panel.
Creates and deletes test rules, nodes and a user. Never use a production panel.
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
from interop import Echo, free_port, receive, wait_port


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--panel-url', required=True)
    p.add_argument('--xrayr', type=Path, required=True)
    p.add_argument('--client', type=Path, required=True)
    args = p.parse_args()
    if not os.getenv('PANEL_TEST_ADMIN_PASSWORD'):
        p.error('PANEL_TEST_ADMIN_PASSWORD is required')
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    csrf = ''

    def api(path, method='GET', data=None):
        req = urllib.request.Request(args.panel_url.rstrip('/')+'/api/admin'+path,
                                     data=None if data is None else json.dumps(data).encode(), method=method)
        req.add_header('Content-Type', 'application/json')
        if csrf:
            req.add_header('X-CSRF-Token', csrf)
        with opener.open(req, timeout=10) as response:
            return json.load(response)

    csrf = api('/login', 'POST', {'name': os.getenv('PANEL_TEST_ADMIN_NAME', 'admin'), 'password': os.environ['PANEL_TEST_ADMIN_PASSWORD']})['csrf_token']
    nodes, rules, processes = [], [], []
    uid = None
    with tempfile.TemporaryDirectory(prefix='detection-interop-') as tmp, socketserver.ThreadingTCPServer(('127.0.0.1', 0), Echo) as echo:
        work = Path(tmp)
        logs = []
        threading.Thread(target=echo.serve_forever, daemon=True).start()
        try:
            config = ['DnsConfigPath: dns.json', 'Nodes:']
            (work/'dns.json').write_text(json.dumps({'hosts': {'audit.test': '127.0.0.1'}}))
            for i in range(2):
                port = free_port()
                n = api('/nodes', 'POST', {'name': f'Audit interop {i}', 'address': '127.0.0.1', 'protocol': 'vless', 'enabled': True, 'traffic_rate': 1, 'settings': {'port': port, 'transport': 'tcp', 'security': 'none'}})
                nodes.append(n['id'])
                detail = api(f'/nodes/{n["id"]}')
                config += [f'  - ApiHost: {args.panel_url}', f'    ApiKey: {detail["api_key"]}', f'    NodeID: {n["id"]}']
            uid = api('/users', 'POST', {'name': 'Audit interop user', 'enabled': True, 'node_ids': nodes})['id']
            config += ['Backend:', '  ListenIP: 127.0.0.1', '  AllowPrivateIP: true', '  EnableDNS: true', '  DNSType: UseIP', '  DisableSniffing: true', '  UpdatePeriodic: 1']
            (work/'config.yml').write_text('\n'.join(config)+'\n')
            log = open(work/'server.log', 'w+'); logs.append(log)
            server = subprocess.Popen([str(args.xrayr.resolve()), '-c', str(work/'config.yml')], stdout=log, stderr=subprocess.STDOUT)
            processes.append(server)
            clients = api(f'/users/{uid}/connections')['items']
            socks_ports = []
            for i, item in enumerate(clients):
                port = free_port(); socks_ports.append(port)
                cfg = item['config']; cfg['inbounds'] = [{'listen': '127.0.0.1', 'port': port, 'protocol': 'socks', 'settings': {'auth': 'noauth'}}]
                cfgpath = work/f'client-{i}.json'; cfgpath.write_text(json.dumps(cfg))
                log = open(work/f'client-{i}.log', 'w+'); logs.append(log)
                client = subprocess.Popen([str(args.client.resolve()), 'run', '-c', str(cfgpath)], stdout=log, stderr=subprocess.STDOUT)
                processes.append(client); wait_port(port, client)
                detail = api(f'/nodes/{item["node_id"]}')['node']
                wait_port(detail['settings']['port'], server)
            first = next(i for i, v in enumerate(clients) if v['node_id'] == nodes[0])
            other = 1-first

            def probe(index, domain=False):
                try:
                    with socket.create_connection(('127.0.0.1', socks_ports[index]), 2) as s:
                        s.settimeout(2); s.sendall(b'\x05\x01\x00')
                        if receive(s, 2) != b'\x05\x00':
                            raise RuntimeError('SOCKS negotiation failed')
                        target = b'\x03\x0aaudit.test' if domain else b'\x01'+socket.inet_aton('127.0.0.1')
                        s.sendall(b'\x05\x01\x00'+target+struct.pack('!H', echo.server_address[1]))
                        reply = receive(s, 10)
                        if reply[1] != 0:
                            return False
                        s.sendall(b'audit-interop')
                        return receive(s, 13) == b'audit-interop'
                except (OSError, RuntimeError):
                    return False

            def await_result(fn, description):
                for _ in range(60):
                    if server.poll() is not None:
                        raise RuntimeError('XrayR exited')
                    if fn():
                        return
                    time.sleep(.2)
                raise RuntimeError(description)

            for i in range(2):
                if not probe(i) or not probe(i, True):
                    raise RuntimeError('baseline IP/domain forwarding failed')
            body = {'name': 'Audit domain test', 'match_type': 'domain_suffix', 'value': 'audit.test', 'action': 'log', 'enabled': True, 'node_id': nodes[0]}
            rule = api('/detection/rules', 'POST', body); rid = rule['id']; rules.append(rid)
            def has_log(action):
                entries = api(f'/detection/logs?rule_id={rid}&action={action}')['items']
                return bool(entries) and all(v['node_id'] == nodes[0] and v['user_id'] == uid for v in entries)
            await_result(lambda: probe(first, True) and has_log('log'), 'log-only rule did not record permitted traffic')
            body['action'] = 'block'; api(f'/detection/rules/{rid}', 'PUT', body)
            await_result(lambda: not probe(first, True) and has_log('block'), 'domain block did not take effect/report')
            if not probe(other, True):
                raise RuntimeError('rule leaked to another node')
            body['enabled'] = False; api(f'/detection/rules/{rid}', 'PUT', body)
            await_result(lambda: probe(first, True), 'disabled rule still blocked')
            cidr = api('/detection/rules', 'POST', {'name': 'Audit CIDR test', 'match_type': 'cidr', 'value': '127.0.0.0/8', 'action': 'block', 'enabled': True, 'node_id': nodes[0]})['id']; rules.append(cidr)
            await_result(lambda: not probe(first), 'CIDR rule did not block')
            if not probe(other):
                raise RuntimeError('CIDR rule leaked to another node')
            api(f'/detection/rules/{cidr}', 'DELETE'); rules.remove(cidr)
            await_result(lambda: probe(first), 'deleted rule still blocked')
            print('PASS destination audit: domain log/block, node isolation, disable/delete reload, CIDR and stored user hits', flush=True)
        except Exception:
            # Do not print config files or URL query strings containing credentials.
            for log in logs:
                log.flush(); log.seek(0); print(Path(log.name).name+': '+log.read()[-2000:])
            raise
        finally:
            for proc in reversed(processes):
                proc.terminate()
                try: proc.wait(5)
                except subprocess.TimeoutExpired: proc.kill(); proc.wait()
            for log in logs: log.close()
            for rid in rules:
                with contextlib.suppress(Exception): api(f'/detection/rules/{rid}', 'DELETE')
            if uid is not None:
                with contextlib.suppress(Exception): api(f'/users/{uid}', 'DELETE')
            for nid in nodes:
                with contextlib.suppress(Exception): api(f'/nodes/{nid}', 'DELETE')
            echo.shutdown()


if __name__ == '__main__':
    main()
