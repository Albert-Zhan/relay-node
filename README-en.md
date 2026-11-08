# XrayR

[中文](README.md)

An SSPanel node backend powered by Xray-core. Configure the panel URL, API key and node ID; the panel supplies the protocol, listening port, transport, users and limits. XrayR runs the proxy listeners and reports traffic and online IPs.

The backend follows the official SSPanel master WebAPI and also works with [Panel Admin](https://github.com/Albert-Zhan/xrayR/tree/dev/panel-admin), the independent administration app in this repository.

Panel Admin can distribute destination rules for exact/suffix domains, IPs, CIDRs and regular expressions, with block or log-only actions and aggregated match reports. Empty or invalid rules are rejected. Traffic is acknowledged in bounded chunks; legacy traffic retries are not idempotent. See the [destination audit guide (Chinese)](panel-admin/docs/detection.md) for setup and limitations.

Audit events use a separate bounded SQLite quota with stable IDs, retry receipts and visible backlog/omission/error statistics. Panel Admin supports batched ingestion and configurable automatic log retention, disabled by default. See the [audit guide](panel-admin/docs/detection.md).

Configuration sync, reporting and audit persistence run independently. Panel Admin shows applied user revisions; successful synchronization revokes active links for disabled, expired, exhausted or rotated credentials. See the [reliability guide (Chinese)](docs/reliability.md) for timing and upgrade requirements.

## Protocols

| Protocol | Transport and security |
| --- | --- |
| SS2022 | AES-128 / AES-256, multi-user TCP / UDP |
| VMess | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP; optional TLS |
| Trojan | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP; TLS |
| VLESS extension | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP; TLS / REALITY, Vision and optional VLESS Encryption |

REALITY supports TCP/RAW, gRPC and XHTTP. Standard Vision requires TCP/RAW with TLS or REALITY. With VLESS Encryption enabled, Vision also works over the other supported transports. VLESS client exports support XUDP and the Vision UDP443 variant.

VLESS/REALITY, XHTTP modes and VLESS Encryption use this project's custom panel extensions. Panel, backend and client settings must match; see [SSPanel integration](docs/sspanel.md). Panel Admin includes the corresponding forms, client exports and [token-authorized subscriptions (Chinese)](panel-admin/docs/subscriptions.md), plus a [public website and user portal (Chinese)](panel-admin/docs/portal.md) with registration, separate user login and personal subscription management.

Traditional multi-port Shadowsocks and TUIC are not supported. Removed `h2/http` transports and `security: xtls` produce configuration guidance at startup.

## Build and run

Build with the Go toolchain declared in [go.mod](https://github.com/Albert-Zhan/xrayR/blob/dev/go.mod). Go is not required on the node after building.

```bash
git clone --branch dev https://github.com/Albert-Zhan/xrayR.git
cd xrayR
bash scripts/build.sh
./dist/XrayR init
```

Edit the generated `config.yml`:

```yaml
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

| Field | Description |
| --- | --- |
| `ApiHost` | Panel root HTTP(S) URL; do not use a subscription URL or an admin page |
| `ApiKey` | SSPanel WebAPI `muKey`, or the node's individual access key in Panel Admin |
| `NodeID` | Positive node ID from the panel |

Configure the protocol, listening port and transport in the panel, then run:

```bash
./dist/XrayR -c config.yml --check
./dist/XrayR -c config.yml
```

`--check` validates local configuration and base core settings without contacting the panel or opening listeners. Normal startup fetches and validates the panel configuration, users and required certificates.

Ordinary TLS listeners load `certs/<NodeID>/fullchain.pem` and `privkey.pem` beside the configuration file by default. With Panel Admin, bind a managed certificate in the panel to enable automatic download and caching; DNS issuance and renewal run inside the panel. Nodes without the certificate extension keep using local files. REALITY, SS2022 and listeners without TLS need no certificates. See [certificate management](docs/certificates.md).

Multiple nodes use a `Nodes` list. Run `XrayR init --full --output backend.yml` for the optional backend settings. Initialization never overwrites an existing configuration file; see [configuration](docs/configuration.md).

## Deployment and configuration

Docker Compose is also available from the source directory:

```bash
mkdir -p node
docker compose build
docker compose run --rm xrayr init
# Edit node/config.yml; use panel-managed or local certificates for TLS
docker compose run --rm xrayr --check
docker compose up -d --no-build
```

Compose uses Linux host networking and persists configuration and certificates in `node/`. See [deployment](docs/deployment.md) for permissions, image updates and panel deployment.

| Guide | Contents |
| --- | --- |
| [Deployment](docs/deployment.md) | Release archives, source builds, systemd, Docker, upgrades and rollback |
| [Configuration](docs/configuration.md) | Multiple nodes, Backend, certificates, DNS, routing and relative paths |
| [SSPanel integration](docs/sspanel.md) | WebAPI, node types, protocol parameters and custom extensions |
| [Usage](docs/usage.md) | Commands, reloads, pause/resume, accounting and retries |
| [Troubleshooting](docs/troubleshooting.md) | Panel API, certificates, listeners and traffic diagnostics |
| [Migration](docs/migration.md) | Upgrading an older configuration |

Detailed operator guides are currently in Chinese. The panel must be reachable on first startup. Traffic batches are persisted locally in SQLite. Panel Admin provides idempotent accounting and applied-configuration/runtime reporting; reloads and listener reconstruction interrupt existing connections. See the usage guide for the operational behavior.

## Development and maintenance

```bash
bash scripts/test.sh
go test -tags=dns_light -timeout 3m ./...
bash scripts/security.sh
```

The [maintenance guide](https://github.com/Albert-Zhan/xrayR/blob/dev/CONTRIBUTING.md) covers code structure, tests and releases. Use the [local mock panel](https://github.com/Albert-Zhan/xrayR/blob/dev/dev/README.md) for interactive debugging. The [security baseline](security/README.md) describes dependency scanning and accepted findings.

`panel-admin/` has its own Go module, frontend dependencies and deployment process. Its checks are documented in the [Panel Admin README](https://github.com/Albert-Zhan/xrayR/blob/dev/panel-admin/README.md).

Licensed under [MPL-2.0](LICENSE). Thanks to the maintainers of XrayR, Xray-core, SSPanel-UIM and their dependencies.
