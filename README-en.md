# XrayR

[中文](README.md)

A node backend powered by Xray-core. Configure the panel URL, API key and node ID; the panel supplies the protocol, listening port, transport, users and limits. XrayR runs the proxy listeners and reports traffic and online IPs.

The project is in development and has no formal release yet. We recommend [panel-admin](https://github.com/Albert-Zhan/xrayR/blob/dev/panel-admin/README.md) for managing nodes, users, plans, subscriptions, payments and certificates. XrayR also supports the **SSPanel-UIM WebAPI** with the same three connection fields; see [panel integration](docs/sspanel.md) for the differences.

With panel-admin, XrayR supports idempotent accounting, scheduled traffic rates, applied configuration and permission reporting, managed certificates and destination auditing. Configuration sync, network reporting and local persistence run independently; see the [reliability guide (Chinese)](docs/reliability.md).

## Protocols

| Protocol        | Transport and security                                                                            |
| --------------- | ------------------------------------------------------------------------------------------------- |
| SS2022          | AES-128 / AES-256, multi-user TCP / UDP                                                           |
| VMess           | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP; optional TLS                                        |
| Trojan          | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP; TLS                                                 |
| VLESS extension | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP; TLS / REALITY, Vision and optional VLESS Encryption |

REALITY supports TCP/RAW, gRPC and XHTTP. Standard Vision requires TCP/RAW with TLS or REALITY. With VLESS Encryption enabled, Vision also works over the other supported transports. VLESS client exports support XUDP and the Vision UDP443 variant.

VLESS/REALITY, XHTTP modes and VLESS Encryption use this project's custom panel extensions. Panel Admin provides configuration forms, client exports and [subscriptions (Chinese)](https://github.com/Albert-Zhan/xrayR/blob/dev/panel-admin/docs/subscriptions.md). With SSPanel-UIM, verify the panel fields and client configuration; see [panel integration](docs/sspanel.md).

Traditional multi-port Shadowsocks, TUIC, `h2/http` transports and `security: xtls` are not supported.

## Build and run

Build with the Go toolchain declared in [go.mod](https://github.com/Albert-Zhan/xrayR/blob/dev/go.mod). Go is not required on the node after building.

Default builds support local ACME DNS validation with Alibaba Cloud, Cloudflare and DNSPod. Use the `dns_full` build tag for other Lego providers; see [deployment (Chinese)](docs/deployment.md).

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

| Field     | Description                                                                |
| --------- | -------------------------------------------------------------------------- |
| `ApiHost` | Panel root HTTP(S) URL; do not use a subscription URL or an admin page     |
| `ApiKey`  | SSPanel WebAPI `muKey`, or the node's individual access key in Panel Admin |
| `NodeID`  | Positive node ID from the panel                                            |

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

Compose uses Linux host networking and persists configuration and certificates in `node/`. See [deployment](docs/deployment.md) for permissions, persistence and panel deployment.

| Guide                                      | Contents                                                               |
| ------------------------------------------ | ---------------------------------------------------------------------- |
| [Deployment](docs/deployment.md)           | Source builds, systemd, Docker, data and backups                       |
| [Configuration](docs/configuration.md)     | Multiple nodes, Backend, certificates, DNS, routing and relative paths |
| [Panel integration](docs/sspanel.md)       | panel-admin, SSPanel-UIM, WebAPI and custom extensions                 |
| [Usage](docs/usage.md)                     | Commands, reloads, pause/resume, accounting and retries                |
| [Troubleshooting](docs/troubleshooting.md) | Panel API, certificates, listeners and traffic diagnostics             |
| [Certificates](docs/certificates.md)       | Panel-managed certificates, local files and renewal                    |

Detailed operator guides are currently in Chinese. The panel must be reachable on first startup. Traffic batches are persisted locally in SQLite. Panel Admin provides idempotent accounting and applied-configuration/runtime reporting; reloads and listener reconstruction interrupt existing connections. See the usage guide for the operational behavior.

## Development and maintenance

```bash
bash scripts/test.sh
go test -tags=dns_full -timeout 3m ./...
bash scripts/security.sh
```

The [maintenance guide](https://github.com/Albert-Zhan/xrayR/blob/dev/CONTRIBUTING.md) covers code structure, tests and releases. Use the [local mock panel](https://github.com/Albert-Zhan/xrayR/blob/dev/dev/README.md) for interactive debugging. The [security baseline](security/README.md) describes dependency scanning and accepted findings.

`panel-admin/` has its own Go module, frontend dependencies and deployment process. Its checks are documented in the [Panel Admin README](https://github.com/Albert-Zhan/xrayR/blob/dev/panel-admin/README.md).

Licensed under [MPL-2.0](LICENSE). Thanks to the maintainers of XrayR, Xray-core, SSPanel-UIM and their dependencies.
