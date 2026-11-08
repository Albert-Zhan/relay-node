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
import secrets
import socketserver
import ssl
import http.client
import struct
import subprocess
import tempfile
import threading
import time
import urllib.request


used_ports = set()

def free_port():
    # Mixed listeners bind TCP and UDP on the same number. A free TCP port
    # alone may already be an active UDP source port. Keep fixture listeners
    # below the Linux ephemeral range, check both transports, and never reuse
    # a fixture port during this run (including recently closed listeners).
    for _ in range(1000):
        port = 15000 + secrets.randbelow(15000)
        if port in used_ports:
            continue
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as tcp, socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as udp:
            try:
                tcp.bind(('127.0.0.1', port))
                udp.bind(('127.0.0.1', port))
            except OSError:
                continue
        used_ports.add(port)
        return port
    raise RuntimeError('No free TCP/UDP fixture listener port available')


def wait_port(port, process):
    for _ in range(100):
        if process.poll() is not None:
            raise RuntimeError('Proxy process exited; inspect temporary test logs')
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


def wait_socks_ready(port, target, process):
    """Wait for Mihomo's tunnel to run, using only a local DIRECT echo route."""
    deadline = time.monotonic() + 10
    last_error = None
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError('Mihomo exited before its tunnel became ready')
        try:
            with socket.create_connection(('127.0.0.1', port), 0.2) as tunnel:
                tunnel.settimeout(0.2)
                tunnel.sendall(b'\x05\x01\x00')
                if receive(tunnel, 2) != b'\x05\x00':
                    raise RuntimeError('readiness SOCKS negotiation failed')
                tunnel.sendall(b'\x05\x01\x00\x01' + socket.inet_aton('127.0.0.1') + struct.pack('!H', target))
                if receive(tunnel, 4) != b'\x05\x00\x00\x01':
                    raise RuntimeError('readiness SOCKS connect failed')
                receive(tunnel, 6)
                payload = b'local-tunnel-readiness'
                tunnel.sendall(payload)
                if receive(tunnel, len(payload)) != payload:
                    raise RuntimeError('readiness echo mismatch')
            return
        except (OSError, RuntimeError) as error:
            last_error = error
            time.sleep(0.02)
    raise RuntimeError('Mihomo tunnel did not become ready') from last_error


class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        while True:
            data = self.request.recv(65536)
            if not data:
                return
            self.request.sendall(data)


class UDPEcho(socketserver.DatagramRequestHandler):
    def handle(self):
        data, sock = self.request
        sock.sendto(data, self.client_address)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--panel-url', required=True)
    parser.add_argument('--xrayr', required=True, type=Path)
    parser.add_argument('--client', required=True, type=Path)
    parser.add_argument('--mihomo', type=Path, default=os.getenv('PANEL_TEST_MIHOMO'))
    parser.add_argument('--sing-box', type=Path, default=os.getenv('PANEL_TEST_SINGBOX'))
    parser.add_argument('--v2ray', type=Path, default=os.getenv('PANEL_TEST_V2RAY'))
    parser.add_argument('--allow-unavailable-singbox-runtime', action='store_true', default=os.getenv('PANEL_TEST_ALLOW_SINGBOX_UNAVAILABLE') == '1')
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
    certificate_id = None
    managed_id = None
    user_id = None
    with tempfile.TemporaryDirectory(prefix='panel-interop-') as folder:
        work = Path(folder)
        try:
            cert = work/'test-ca'
            cert.mkdir()
            subprocess.run(['openssl','req','-x509','-newkey','rsa:2048','-nodes','-keyout',str(cert/'privkey.pem'),'-out',str(cert/'fullchain.pem'),'-days','1','-subj','/CN=localhost','-addext','subjectAltName=DNS:localhost,DNS:node.example.test','-addext','basicConstraints=critical,CA:FALSE'],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
            fixture_source = Path(__file__).resolve().parent/'testtls/main.go'
            subprocess.run(['go','build','-o',str(work/'testtls'),str(fixture_source)],check=True)
            fixture = subprocess.Popen([str(work/'testtls'),'-cert',str(cert/'fullchain.pem'),'-key',str(cert/'privkey.pem')],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True)
            processes.append(fixture)
            target = fixture.stdout.readline().strip()
            if not target: raise RuntimeError('local TLS fixture failed')
            target_port = int(target.rsplit(':',1)[1])
            managed_cert = work/'managed-ca'
            managed_cert.mkdir()
            import shutil
            shutil.copyfile(cert/'fullchain.pem', managed_cert/'fullchain.pem')
            shutil.copyfile(cert/'privkey.pem', managed_cert/'privkey.pem')
            certificate_body={'name':'Interop certificate','source':'upload','domains':['node.example.test'],'fullchain':(managed_cert/'fullchain.pem').read_text(),'private_key':(managed_cert/'privkey.pem').read_text()}
            certificate_id=api('/certificates','POST',certificate_body)['id']
            cases = []
            for kind, transport, method in [('vmess','tcp',''),('vmess','ws',''),('vmess','grpc',''),('vmess','httpupgrade',''),('vmess','xhttp',''),('trojan','tcp',''),('trojan','xhttp',''),('ss2022','tcp','2022-blake3-aes-128-gcm'),('ss2022','tcp','2022-blake3-aes-256-gcm')]:
                cases.append((f'{kind} {transport} {method}',kind,{'transport':transport,'security':'tls' if kind=='trojan' else 'none','method':method}))
            for transport in ['tcp','ws','grpc','httpupgrade']:
                cases.append((f'vmess {transport} tls','vmess',{'transport':transport,'security':'tls'}))
            for transport in ['tcp','ws','grpc','httpupgrade','xhttp']:
                for security in ['none','tls']:
                    cases.append((f'vless {transport} {security}','vless',{'transport':transport,'security':security}))
            for mode in ['packet-up','stream-up','stream-one']:
                cases.append((f'vless xhttp tls {mode}','vless',{'transport':'xhttp','security':'tls','xhttp_mode':mode}))
            cases.append(('vless tcp tls vision','vless',{'transport':'tcp','security':'tls','flow':'xtls-rprx-vision'}))
            cases.append(('vless tcp tls vision udp443','vless',{'transport':'tcp','security':'tls','flow':'xtls-rprx-vision','allow_udp443':True}))
            for transport in ['tcp','grpc','xhttp']:
                cases.append((f'vless {transport} reality','vless',{'transport':transport,'security':'reality','flow':'xtls-rprx-vision' if transport=='tcp' else '', 'reality':{'target':target,'server_names':['localhost']}}))
            for transport in ['tcp','ws','grpc','httpupgrade','xhttp']:
                cases.append((f'vless {transport} encryption vision','vless',{'transport':transport,'security':'none','flow':'xtls-rprx-vision','vless_encryption':True}))
            cases.append(('managed vmess tls','vmess',{'transport':'tcp','security':'tls'}))
            config = ['Log:', '  Level: debug', 'Nodes:']
            for name, kind, options in cases:
                port = free_port()
                managed = name == 'managed vmess tls'
                settings = {'port':port,'server_name':'node.example.test' if managed else 'localhost','path':'/ray','service_name':'panel-test',**options}
                node_id = api('/nodes', 'POST', {'name': f'Interop {name}', 'address': '127.0.0.1', 'protocol': kind, 'enabled': True, 'traffic_rate': 1, 'certificate_id':certificate_id if managed else 0, 'settings': settings})['id']
                if managed: managed_id=node_id
                nodes.append((node_id, port))
                key = api(f'/nodes/{node_id}')['api_key']
                config += [f'  - ApiHost: {args.panel_url}', f'    ApiKey: {key}', f'    NodeID: {node_id}']
                if settings['security']=='tls' and not managed:
                    node_cert=work/'certs'/str(node_id)
                    node_cert.mkdir(parents=True)
                    import shutil
                    shutil.copyfile(cert/'fullchain.pem',node_cert/'fullchain.pem')
                    shutil.copyfile(cert/'privkey.pem',node_cert/'privkey.pem')
            user_id = api('/users', 'POST', {'name': 'Interop test user', 'enabled': True, 'quota': 0, 'ip_limit': 2, 'node_ids': [i for i, _ in nodes]})['id']
            config += ['Backend:', '  ListenIP: 127.0.0.1', '  AllowPrivateIP: true', '  UpdatePeriodic: 1']
            (work/'config.yml').write_text('\n'.join(config)+'\n')
            server_log = open(work/'server.log', 'w+');logs.append(server_log)
            server = subprocess.Popen([str(args.xrayr.resolve()), '-c', str(work/'config.yml')], cwd=work, stdout=server_log, stderr=subprocess.STDOUT)
            processes.append(server)
            for _, port in nodes:
                wait_port(port, server)
            subscription = api(f'/users/{user_id}/subscription', 'POST')
            subscription_url = subscription['urls']['xray']

            def subscription_clients():
                # No administrator cookies: the token is the only credential.
                public = urllib.request.build_opener(urllib.request.ProxyHandler({}))
                with public.open(subscription_url, timeout=10) as response:
                    profiles = json.load(response)
                    if 'upload=' not in response.headers.get('Subscription-Userinfo', ''):
                        raise RuntimeError('subscription metadata missing')
                exports = api(f'/users/{user_id}/connections')['items']
                if len(profiles) != len(exports):
                    raise RuntimeError('subscription and admin export membership differ')
                for item, profile in zip(exports, profiles):
                    if profile['remarks'] != item['name'] or profile['outbounds'] != item['config']['outbounds']:
                        raise RuntimeError('subscription transport or credentials differ')
                    item['config'] = profile
                return exports

            clients = subscription_clients()
            with socketserver.ThreadingTCPServer(('127.0.0.1', 0), Echo) as echo, socketserver.ThreadingUDPServer(('127.0.0.1',0),UDPEcho) as udp_echo, contextlib.ExitStack() as held_streams:
                threading.Thread(target=echo.serve_forever, daemon=True).start()
                threading.Thread(target=udp_echo.serve_forever,daemon=True).start()
                readiness_echo = held_streams.enter_context(socketserver.ThreadingTCPServer(('127.0.0.1', 0), Echo))
                # Keep the DIRECT readiness route distinct from every TCP/UDP
                # data target so it cannot bypass a subscription transport test.
                while readiness_echo.server_address[1] == udp_echo.server_address[1]:
                    readiness_echo.server_close()
                    readiness_echo = held_streams.enter_context(socketserver.ThreadingTCPServer(('127.0.0.1', 0), Echo))
                readiness_port = readiness_echo.server_address[1]
                threading.Thread(target=readiness_echo.serve_forever, daemon=True).start()
                def exchange(item, i):
                    socks = free_port()
                    client_config = item['config']
                    # Self-signed certificate is trusted only in this test process.
                    stream = client_config['outbounds'][0]['streamSettings']
                    if stream.get('security') == 'tls':
                        stream['tlsSettings']['certificates'] = [{'certificateFile':str((managed_cert if item['node_id']==managed_id else cert)/'fullchain.pem'),'usage':'verify'}]
                    client_config['inbounds'] = [{'listen':'127.0.0.1','port':socks,'protocol':'socks','settings':{'auth':'noauth','udp':True}}]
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
                        vision = client_config['outbounds'][0].get('settings',{}).get('vnext',[{'users':[{}]}])[0]['users'][0].get('flow','').startswith('xtls-rprx-vision')
                        destination_port = target_port if vision else echo.server_address[1]
                        tunnel.sendall(b'\x05\x01\x00\x01'+socket.inet_aton('127.0.0.1')+struct.pack('!H', destination_port))
                        reply = receive(tunnel, 4)
                        if reply[1] != 0 or reply[3] != 1:
                            raise RuntimeError('SOCKS connect rejected')
                        receive(tunnel, 6)
                        if vision:
                            roots = ssl.create_default_context(cafile=str(cert/'fullchain.pem'))
                            with roots.wrap_socket(tunnel,server_hostname='localhost') as secure:
                                secure.sendall(b'GET / HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n')
                                response=http.client.HTTPResponse(secure);response.begin()
                                if response.read()!=b'panel-admin-https\n'*2048:raise RuntimeError('Vision HTTPS payload mismatch')
                        else:
                            payload = b'panel-admin-integration\n'*1024
                            tunnel.sendall(payload)
                            if receive(tunnel, len(payload)) != payload:
                                raise RuntimeError('forwarded data mismatch')
                    if item['protocol']=='vless':
                        with socket.create_connection(('127.0.0.1',socks),5) as association, socket.socket(socket.AF_INET,socket.SOCK_DGRAM) as datagram:
                            association.settimeout(10);datagram.settimeout(10)
                            association.sendall(b'\x05\x01\x00')
                            if receive(association,2)!=b'\x05\x00':raise RuntimeError('SOCKS UDP auth failed')
                            association.sendall(b'\x05\x03\x00\x01'+socket.inet_aton('127.0.0.1')+b'\x00\x00')
                            reply=receive(association,10)
                            if reply[1]!=0 or reply[3]!=1:raise RuntimeError('SOCKS UDP association failed')
                            relay_port=struct.unpack('!H',reply[8:10])[0]
                            payload=b'vless-xudp-test'
                            packet=b'\x00\x00\x00\x01'+socket.inet_aton('127.0.0.1')+struct.pack('!H',udp_echo.server_address[1])+payload
                            datagram.sendto(packet,('127.0.0.1',relay_port))
                            response,_=datagram.recvfrom(65536)
                            if response[10:]!=payload:raise RuntimeError('XUDP payload mismatch')
                    client.terminate();client.wait(10);processes.remove(client)
                    print('PASS', item['name'], flush=True)
                for i, item in enumerate(clients):
                    exchange(item, i)
                # Managed TLS uses no manually provisioned certs/<NodeID> files.
                if (work/'certs'/str(managed_id)).exists():raise RuntimeError('managed certificate relied on local fixture files')
                def await_applied(revision):
                    for _ in range(100):
                        status=api(f'/nodes/{managed_id}')['node']['certificate_status']
                        if status['status']=='applied' and status['applied_revision']==revision:return
                        time.sleep(.1)
                    raise RuntimeError('managed certificate version was not acknowledged')
                await_applied(1)
                subprocess.run(['openssl','req','-x509','-newkey','ec','-pkeyopt','ec_paramgen_curve:P-256','-nodes','-keyout',str(managed_cert/'privkey.pem'),'-out',str(managed_cert/'fullchain.pem'),'-days','1','-subj','/CN=node.example.test','-addext','subjectAltName=DNS:node.example.test','-addext','basicConstraints=critical,CA:FALSE'],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
                certificate_body.update(fullchain=(managed_cert/'fullchain.pem').read_text(),private_key=(managed_cert/'privkey.pem').read_text())
                api(f'/certificates/{certificate_id}','PUT',certificate_body)
                await_applied(2)
                managed_client=next(item for item in clients if item['node_id']==managed_id)
                exchange(managed_client,len(clients)+1)
                print('PASS managed TLS download, rotation and applied-version acknowledgement',flush=True)
                def socks_exchange(socks, vision=False, udp=True):
                    with socket.create_connection(('127.0.0.1', socks), 5) as tunnel:
                        tunnel.settimeout(6)
                        tunnel.sendall(b'\x05\x01\x00')
                        if receive(tunnel,2) != b'\x05\x00': raise RuntimeError('SOCKS negotiation failed')
                        port = target_port if vision else echo.server_address[1]
                        tunnel.sendall(b'\x05\x01\x00\x01'+socket.inet_aton('127.0.0.1')+struct.pack('!H',port))
                        reply=receive(tunnel,4)
                        if reply[1]!=0 or reply[3]!=1: raise RuntimeError('SOCKS connect rejected')
                        receive(tunnel,6)
                        if vision:
                            roots=ssl.create_default_context(cafile=str(cert/'fullchain.pem'))
                            with roots.wrap_socket(tunnel,server_hostname='localhost') as secure:
                                secure.sendall(b'GET / HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n')
                                response=http.client.HTTPResponse(secure);response.begin()
                                if response.read()!=b'panel-admin-https\n'*2048: raise RuntimeError('native Vision payload mismatch')
                        else:
                            payload=b'native-subscription-client\n'*128
                            tunnel.sendall(payload)
                            if receive(tunnel,len(payload))!=payload: raise RuntimeError('native TCP payload mismatch')
                    if udp:
                        with socket.create_connection(('127.0.0.1',socks),5) as association, socket.socket(socket.AF_INET,socket.SOCK_DGRAM) as datagram:
                            association.settimeout(6);datagram.settimeout(6)
                            association.sendall(b'\x05\x01\x00');receive(association,2)
                            association.sendall(b'\x05\x03\x00\x01'+socket.inet_aton('127.0.0.1')+b'\x00\x00')
                            reply=receive(association,10)
                            relay_host=socket.inet_ntoa(reply[4:8]);relay_port=struct.unpack('!H',reply[8:10])[0]
                            if relay_host=='0.0.0.0': relay_host='127.0.0.1'
                            payload=b'native-subscription-udp'
                            packet=b'\x00\x00\x00\x01'+socket.inet_aton('127.0.0.1')+struct.pack('!H',udp_echo.server_address[1])+payload
                            datagram.sendto(packet,(relay_host,relay_port))
                            result,_=datagram.recvfrom(65536)
                            if result[10:]!=payload:raise RuntimeError('native UDP payload mismatch')

                # Exercise the exact native proxy objects downloaded by an
                # unauthenticated subscriber, with isolated fixture trust only.
                for format,binary in [('mihomo',args.mihomo),('singbox',args.sing_box),('v2rayjson',args.v2ray)]:
                    if binary is None: continue
                    public=urllib.request.build_opener(urllib.request.ProxyHandler({}))
                    native_url=subscription['urls'][format]+'?info=0'
                    with public.open(native_url,timeout=10) as response:
                        content=response.read()
                        if format=='mihomo':
                            import yaml
                            native=yaml.safe_load(content)
                            entries=native['proxies']
                        else:
                            native=json.loads(content);entries=native['outbounds']
                    entries=[item for item in entries if item.get('type') not in ['selector','urltest']]
                    expected_count={'mihomo':35,'singbox':21,'v2rayjson':12}[format]
                    if len(entries)!=expected_count:raise RuntimeError(f'{format} compatibility coverage changed: {len(entries)} != {expected_count}')
                    # XHTTP uses several concurrent HTTP streams. Require repeated
                    # fresh client processes so timing failures cannot hide behind
                    # a single successful connection or a retry-on-failure.
                    probes=[]
                    for entry in entries:
                        probes.extend([entry] * (5 if format=='mihomo' and entry.get('network')=='xhttp' else 1))
                    for index,entry in enumerate(probes):
                        cfg=json.loads(json.dumps(native));item=json.loads(json.dumps(entry));socks=free_port()
                        name=item.get('name',item.get('tag',''))
                        vision=item.get('flow','').startswith('xtls-rprx-vision')
                        if format=='mihomo':
                            item['skip-cert-verify']=True # self-signed local test certificates only
                            cfg.update({'log-level':'debug','mixed-port':socks,'proxies':[item],'proxy-groups':[{'name':'test-select','type':'select','proxies':[name]}],'rules':[f'DST-PORT,{readiness_port},DIRECT','MATCH,test-select']})
                            command=[str(binary.resolve()),'-f',str(work/'native.json'),'-d',str(work)]
                        elif format=='singbox':
                            if item.get('tls',{}).get('enabled'): item['tls']['insecure']=True
                            cfg['log']={'level':'debug'}
                            cfg['inbounds'][0]['listen_port']=socks
                            cfg['outbounds']=[item];cfg['route']={'final':name,'default_domain_resolver':'local'}
                            command=[str(binary.resolve()),'run','-c',str(work/'native.json')]
                        else:
                            if item.get('streamSettings',{}).get('security')=='tls':
                                import base64, hashlib
                                fixture_cert=(managed_cert if name=='Interop managed vmess tls' else cert)/'fullchain.pem'
                                der=ssl.PEM_cert_to_DER_cert(fixture_cert.read_text())
                                tls=item['streamSettings']['securitySettings']
                                tls['pinned_peer_certificate_chain_sha256']=[base64.b64encode(hashlib.sha256(der).digest()).decode()]
                                tls['allow_insecure_if_pinned_peer_certificate']=True
                            cfg['inbounds'][0]['port']=socks;cfg['outbounds']=[item]
                            command=[str(binary.resolve()),'run','-format','jsonv5','-c',str(work/'native.json')]
                        (work/'native.json').write_text(json.dumps(cfg))
                        log=open(work/f'native-{format}-{index}.log','w+');logs.append(log)
                        process=subprocess.Popen(command,cwd=work,stdout=log,stderr=subprocess.STDOUT);processes.append(process)
                        try:
                            try:
                                wait_port(socks,process)
                            except RuntimeError:
                                log.flush();log.seek(0)
                                if format=='singbox' and args.allow_unavailable_singbox_runtime and 'create netlink socket: operation not permitted' in log.read():
                                    print('SKIP sing-box live runtime: executor denies netlink sockets; native config checks run separately',flush=True)
                                    break
                                raise
                            if format == 'mihomo':
                                # v1.19.33 opens listeners before OnRunning and
                                # rejects SOCKS traffic during provider loading:
                                # github.com/MetaCubeX/mihomo/blob/v1.19.33/hub/executor/executor.go
                                wait_socks_ready(socks, readiness_port, process)
                            try:
                                socks_exchange(socks,vision)
                            except Exception as error:
                                raise RuntimeError(f'native {format} {name} probe {index} failed') from error
                            print('PASS native subscription TCP/UDP',format,name,flush=True)
                        finally:
                            process.terminate();process.wait(timeout=5);processes.remove(process)

                # URL rotation must revoke already-downloaded UUID/passwords,
                # independently of any server transport-key change.
                old_clients=json.loads(json.dumps(clients))
                # Keep one established TCP stream for each credential family.
                # Rotation must terminate these, not just reject future handshakes.
                held=[]
                for kind in ['vmess','trojan','ss2022','vless']:
                    original=next(item for item in old_clients if item['protocol']==kind)
                    cfg=json.loads(json.dumps(original['config']));socks=free_port()
                    cfg['inbounds']=[{'listen':'127.0.0.1','port':socks,'protocol':'socks','settings':{'auth':'noauth'}}]
                    cfgfile=work/f'held-{kind}.json';cfgfile.write_text(json.dumps(cfg))
                    log=open(work/f'held-{kind}.log','w+');logs.append(log)
                    process=subprocess.Popen([str(args.client.resolve()),'run','-c',str(cfgfile)],stdout=log,stderr=subprocess.STDOUT);processes.append(process)
                    wait_port(socks,process)
                    tunnel=socket.create_connection(('127.0.0.1',socks),5);tunnel.settimeout(5);held_streams.callback(tunnel.close)
                    tunnel.sendall(b'\x05\x01\x00');receive(tunnel,2)
                    tunnel.sendall(b'\x05\x01\x00\x01'+socket.inet_aton('127.0.0.1')+struct.pack('!H',echo.server_address[1]));receive(tunnel,10)
                    tunnel.sendall(b'before-reset');assert receive(tunnel,12)==b'before-reset'
                    held.append((kind,tunnel,process))
                old_subscription_url=subscription_url
                subscription=api(f'/users/{user_id}/subscription/rotate','POST')
                subscription_url=subscription['urls']['xray']
                for _ in range(60):
                    states=[api(f'/nodes/{node_id}')['node'] for node_id,_ in nodes]
                    if all((n.get('runtime') or {}).get('applied_users_revision')==n['desired_users_revision'] for n in states):break
                    time.sleep(.2)
                else:raise RuntimeError('nodes did not confirm user credential application')
                for kind,tunnel,process in held:
                    try:
                        tunnel.sendall(b'after-reset');receive(tunnel,11)
                    except (OSError,RuntimeError):pass
                    else:raise RuntimeError(f'established {kind} session survived credential reset')
                    finally:
                        tunnel.close();process.terminate();process.wait(timeout=5);processes.remove(process)
                print('PASS established VMess/Trojan/SS2022/VLESS streams disconnected after credential reset',flush=True)
                try:
                    urllib.request.urlopen(old_subscription_url,timeout=5)
                except urllib.error.HTTPError as error:
                    if error.code!=404:raise RuntimeError('old subscription URL returned wrong status')
                else:raise RuntimeError('old subscription URL remained valid')
                refreshed=subscription_clients()
                for kind in ['vmess','trojan','ss2022','vless']:
                    old=next(item for item in old_clients if item['protocol']==kind)
                    old_cfg=old['config'];socks=free_port()
                    old_cfg['inbounds']=[{'listen':'127.0.0.1','port':socks,'protocol':'socks','settings':{'auth':'noauth','udp':True}}]
                    (work/'old-client.json').write_text(json.dumps(old_cfg))
                    log=open(work/f'old-{kind}.log','w+');logs.append(log)
                    process=subprocess.Popen([str(args.client.resolve()),'run','-c',str(work/'old-client.json')],stdout=log,stderr=subprocess.STDOUT);processes.append(process)
                    try:
                        wait_port(socks,process)
                        try:socks_exchange(socks,udp=False)
                        except (OSError,RuntimeError,ssl.SSLError):pass
                        else:raise RuntimeError('downloaded old credentials still accepted')
                    finally:
                        process.terminate();process.wait(timeout=5);processes.remove(process)
                    fresh=next(item for item in refreshed if item['node_id']==old['node_id'])
                    exchange(fresh,len(clients)+10+['vmess','trojan','ss2022','vless'].index(kind))
                clients=refreshed
                print('PASS atomic subscription reset: old URL and all protocol credentials rejected; fresh configurations connect',flush=True)

                # Rotate the server REALITY key, then use the refreshed subscription.
                selected=next(item for item in clients if item['name']=='Interop vless tcp reality')
                node_id=selected['node_id']
                detail=api(f'/nodes/{node_id}')['node']
                old_public=detail['settings']['reality']['public_key']
                detail['settings']['reality']['private_key']=''
                body={key:detail[key] for key in ['name','address','protocol','enabled','speed_limit','traffic_limit','traffic_rate','allowed_ips','settings']}
                api(f'/nodes/{node_id}','PUT',body)
                fresh=next(item for item in subscription_clients() if item['node_id']==node_id)
                if fresh['config']['outbounds'][0]['streamSettings']['realitySettings']['publicKey']==old_public:raise RuntimeError('REALITY key did not rotate')
                time.sleep(3) # Wait for the one-second node/user polling interval.
                exchange(fresh,len(clients))
                print('PASS subscription refresh after REALITY and user credential hot reload',flush=True)
                udp_echo.shutdown()
                echo.shutdown()
                readiness_echo.shutdown()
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
            diagnostic_logs=(([logs[0]] if logs else [])+logs[-3:])
            for log in dict.fromkeys(diagnostic_logs):
                log.flush(); log.seek(0)
                text = log.read()
                print(Path(log.name).name + ': ' + text[-12000:])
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
            if certificate_id is not None:
                with contextlib.suppress(Exception):api(f'/certificates/{certificate_id}','DELETE')


if __name__ == '__main__':
    main()
