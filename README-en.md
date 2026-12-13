# RelayNode

[中文](README.md)

The licensed edition of RelayNode uses Xray-core and connects to [RelayPanel](https://github.com/Albert-Zhan/relay-panel) using its v1 node API. Configure the license code, panel URL, API key and node ID. The panel supplies the protocol, ports, users and limits.

RelayNode handles proxy traffic, user policies, accounting and online IP reporting. RelayPanel adds managed certificates, destination auditing, idempotent accounting and runtime acknowledgements.

## Supported protocols

| Protocol | Transport and security |
| --- | --- |
| VLESS | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP; TLS / REALITY, Vision, VLESS Encryption |
| VMess | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP; optional TLS |
| Trojan | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP; TLS |
| Hysteria2 | QUIC over UDP with TLS, multi-user authentication, optional Salamander |
| AnyTLS (optional build) | TCP/RAW with TLS, multi-user authentication, session reuse and UDP-over-TCP; requires `with_anytls` |
| SS2022 | AES-128 / AES-256, multi-user TCP / UDP |

REALITY supports TCP/RAW, gRPC and XHTTP. Traditional multi-port Shadowsocks, TUIC, `h2/http` transports and `security: xtls` are not supported. See [panel integration](docs/relaypanel.md) for supported combinations and panel fields, and [deployment checks](docs/deployment.md#hy2-已知限制) for the known upstream HY2 race.

## Quick start

For AnyTLS, set `BUILD_TAGS=with_anytls` alongside the two license variables below. This opt-in links GPL-3.0-or-later dependencies. See [AnyTLS integration and distribution](docs/anytls.md).

Build with Go 1.27 and the toolchain declared in [go.mod](https://github.com/Albert-Zhan/relay-node/blob/licensed/go.mod). The node runtime does not require Go. Set up the [license server](https://github.com/Albert-Zhan/license-server) and obtain its `$PUBLIC_KEY` first.

```bash
git clone https://github.com/Albert-Zhan/relay-node.git
cd relay-node
git switch licensed
RELAY_NODE_LICENSE_URL=https://license.example.com \
RELAY_NODE_LICENSE_PUBLIC_KEY="$PUBLIC_KEY" \
bash scripts/build.sh
./dist/relay-node init
```

Create a node in the panel, then edit the generated `config.yml`:

```yaml
LicenseCode: ""
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

Fill `LicenseCode` with the code issued by the license server. Use the unique access key issued by RelayPanel for `ApiKey`. Bind a [managed certificate](docs/certificates.md) for ordinary TLS. Upgrade the panel and node together to use `/api/node/v1`. Validate and start the node.

```bash
./dist/relay-node -c config.yml --check
./dist/relay-node -c config.yml
```

`--check` validates local configuration. Complete [online preflight and acceptance](docs/deployment.md#部署前检查与验收) before deployment. Normal startup requires both the license server and the panel. See [configuration](docs/configuration.md) for multiple nodes and optional backend settings.

## Documentation

For a Relay installation, see the [fleet deployment guide](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/docs/deployment.md) and [RelayForward deployment](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/docs/forward.md).

Detailed guides are currently in Chinese.

| Guide | Contents |
| --- | --- |
| [Deployment](docs/deployment.md) | systemd, Docker, directories and backups |
| [Configuration](docs/configuration.md) | Connection fields, multiple nodes, process settings, DNS and routing |
| [Panel integration](docs/relaypanel.md) | RelayPanel API, protocols and transports |
| [Usage](docs/usage.md) | Commands, synchronization, reloads and shutdown |
| [Certificates](docs/certificates.md) | Panel-managed certificates, rotation and caching |
| [Managed egress](docs/egress.md) | Website routing, publication, DNS and HTTPS probes |
| [Geo resources](docs/geodata.md) | Sources, pinned downloads and cache retention |
| [Deployment checks](docs/deployment.md#部署前检查与验收) | Capabilities, online preflight and known limitations |
| [Accounting and runtime](docs/reliability.md) | SQLite queues, retries, acknowledgements and failure behavior |
| [Troubleshooting](docs/troubleshooting.md) | Panel access, listeners, certificates and accounting |

## Development

```bash
bash scripts/test.sh
bash scripts/security.sh
```

See [contributing](https://github.com/Albert-Zhan/relay-node/blob/licensed/CONTRIBUTING.md) for code structure, validation and releases, and the [mock panel](https://github.com/Albert-Zhan/relay-node/blob/licensed/dev/README.md) for local debugging.

Licensed under [MPL-2.0](LICENSE). Thanks to the maintainers of XrayR, Xray-core, SSPanel-UIM and their dependencies.
